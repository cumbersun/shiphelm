#!/usr/bin/env python3
"""Reconcile Backend Go declared/referenced tables against a migrated PG16 database.

Scans non-test Go code under apps/backend/internal/ for table declarations and
references, filters out explicitly excluded modules (Group-A removed enterprise
integrations, optional apps/console tables other than the 4 retained v0.1
main-site announcement tables, and disabled-by-default Group-B enterprise
integrations), and asserts against PostgreSQL information_schema.tables that:
  1. 100% of retained Backend tables (including the 4 mandatory v0.1
     announcement tables from migration 018) exist in schema `public`.
  2. Zero Group-A, excluded optional console_*, or excluded Group-B tables
     exist in `public`.

Note on scope:
  This script checks tables statically discovered from non-test Go code under
  apps/backend/internal/ (GORM TableName(), goctl sqlx `table:`, GORM `.Table()`,
  and raw SQL referencing known repo SQL tables) plus RETAINED_ANNOUNCEMENT_TABLES.
  Tables referenced only outside that static discovery scope are tracked
  separately.

Usage:
  # Standalone (spins up an isolated postgres:16-alpine container, runs migrate.py, reconciles):
  python3 scripts/sql/shiphelm/check-schema-reconciliation.py

  # Against an already-running Docker container (used by test-migrate.sh):
  python3 scripts/sql/shiphelm/check-schema-reconciliation.py --docker-container <id> [--database postgres]

  # Against a live PostgreSQL via standard PG* env vars (PGHOST/PGPORT/PGUSER/PGPASSWORD/PGDATABASE):
  python3 scripts/sql/shiphelm/check-schema-reconciliation.py --use-pg-env
"""

from __future__ import annotations

import argparse
from pathlib import Path
import re
import subprocess
import sys
import time

DIRECTORY = Path(__file__).resolve().parent
ROOT = DIRECTORY.parents[2]
BACKEND_INTERNAL = ROOT / "apps/backend/internal"

# Retained v0.1 main-site announcement tables created by public migration 018.
# They carry the legacy `console_` prefix for schema compatibility, but are
# actively consumed by main-site notifications & top announcement banner and
# are mandatory in ShipHelm v0.1.
RETAINED_ANNOUNCEMENT_TABLES = frozenset({
    "console_announcements",
    "console_announcement_recipients",
    "console_announcement_publish_previews",
    "console_announcement_operations",
})

# Explicitly excluded table prefixes & exact names (ShipHelm v0.1 OSS boundary):
# - Group A (physically removed): competitor_monitor*, cosignal*
# - Optional app (apps/console, not enabled in v0.1): console_*
#   (except RETAINED_ANNOUNCEMENT_TABLES above)
# - Group B (disabled by default in OSS profile, zero outbound):
#     Lark/ABee (lark_*, *_abee_*), TransFlow, Nimbus, Nexus, ProductAcceptance
EXCLUDED_PREFIXES = (
    "competitor_monitor",
    "cosignal",
    "console_",
    "lark_",
    "product_acceptance_",
)

EXCLUDED_EXACT = frozenset({
    "bug_progress_abee_outbox",
    "task_progress_abee_outbox",
    "requirement_translation_orders",  # Group B: TransFlow
    "nimbus_release_orders",           # Group B: Nimbus
    "knowledge_source_mappings",       # Group B: Nexus internal Wiki
})


def is_excluded(table_name: str) -> bool:
    name = table_name.lower()
    if name in RETAINED_ANNOUNCEMENT_TABLES:
        return False
    if name in EXCLUDED_EXACT:
        return True
    return any(name.startswith(prefix) for prefix in EXCLUDED_PREFIXES)


def collect_known_repo_sql_tables() -> set[str]:
    """Collect all table names ever defined in repo SQL files to filter raw SQL false positives."""
    known: set[str] = set()
    for base in (ROOT / "scripts/sql", ROOT / "apps/backend/sql"):
        if not base.exists():
            continue
        for sql_file in base.rglob("*.sql"):
            text = sql_file.read_text(encoding="utf-8", errors="ignore")
            for match in re.finditer(
                r'(?i)CREATE\s+TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?(?:public\.)?"?([a-zA-Z_][a-zA-Z0-9_]*)"?',
                text,
            ):
                known.add(match.group(1).lower())
    return known


def discover_backend_tables() -> tuple[set[str], set[str]]:
    """Return (retained_tables, excluded_tables) discovered from apps/backend/internal non-test Go."""
    known_sql_tables = collect_known_repo_sql_tables()
    declared: set[str] = set()

    for go_file in sorted(BACKEND_INTERNAL.rglob("*.go")):
        if go_file.name.endswith("_test.go"):
            continue
        text = go_file.read_text(encoding="utf-8", errors="ignore")

        # 1. GORM TableName() string { return "..." }
        for match in re.finditer(
            r'func\s*\([^)]*\)\s*TableName\s*\(\)\s*string\s*\{\s*return\s+"([^"]+)"',
            text,
        ):
            name = match.group(1).split(".")[-1].strip('"').lower()
            if re.fullmatch(r"[a-z][a-z0-9_]*", name) and name != "public":
                declared.add(name)

        # 2. goctl sqlx `table: "..."` or `table: \`...\``
        for match in re.finditer(r'table:\s*[`"]([^`"]+)[`"]', text):
            raw = match.group(1).replace("`", "").replace('"', "")
            name = raw.split(".")[-1].lower()
            if re.fullmatch(r"[a-z][a-z0-9_]*", name) and name != "public":
                declared.add(name)

        # 3. GORM `.Table("...")`
        for match in re.finditer(r'\.Table\(\s*"([a-zA-Z_][a-zA-Z0-9_]*)', text):
            name = match.group(1).lower()
            if name != "public":
                declared.add(name)

        # 4. Raw SQL FROM/JOIN/INTO/UPDATE referencing known repo SQL tables
        for match in re.finditer(
            r'(?i)\b(?:FROM|JOIN|INTO|UPDATE)\s+(?:public\.)?"?([a-z][a-z0-9_]*)"?',
            text,
        ):
            name = match.group(1).lower()
            if name in known_sql_tables:
                declared.add(name)

    retained = {t for t in declared if not is_excluded(t)} | set(RETAINED_ANNOUNCEMENT_TABLES)
    excluded = {t for t in declared if is_excluded(t)}
    return retained, excluded


def reconcile_tables(retained: set[str], actual: set[str]) -> tuple[list[str], list[str]]:
    """Return (missing_retained_tables, forbidden_present_tables)."""
    normalized_retained = {t.lower() for t in retained} | set(RETAINED_ANNOUNCEMENT_TABLES)
    normalized_actual = {t.lower() for t in actual}
    missing = sorted(normalized_retained - normalized_actual)
    forbidden_present = sorted(t for t in normalized_actual if is_excluded(t))
    return missing, forbidden_present


def query_pg_tables(
    docker_container: str | None,
    database: str,
    use_pg_env: bool,
) -> set[str]:
    sql = (
        "SELECT table_name FROM information_schema.tables "
        "WHERE table_schema = 'public' AND table_type = 'BASE TABLE' "
        "ORDER BY table_name;"
    )
    if docker_container:
        cmd = [
            "docker", "exec", "-i", docker_container,
            "psql", "-X", "-v", "ON_ERROR_STOP=1", "-U", "postgres",
            "-d", database, "-Atc", sql,
        ]
    elif use_pg_env:
        cmd = ["psql", "-X", "-v", "ON_ERROR_STOP=1", "-Atc", sql]
    else:
        raise ValueError("Either docker_container or use_pg_env must be set")

    res = subprocess.run(cmd, check=True, capture_output=True, text=True)
    return {line.strip().lower() for line in res.stdout.splitlines() if line.strip()}


def run_standalone_container() -> int:
    container = subprocess.run(
        [
            "docker", "run", "--detach", "--rm", "--network", "none",
            "-e", "POSTGRES_HOST_AUTH_METHOD=trust",
            "postgres:16-alpine",
        ],
        check=True,
        capture_output=True,
        text=True,
    ).stdout.strip()

    try:
        for _ in range(30):
            ready = subprocess.run(
                ["docker", "exec", container, "pg_isready", "-h", "localhost", "-U", "postgres"],
                capture_output=True,
            )
            if ready.returncode == 0:
                break
            time.sleep(1)
        else:
            print("FAIL: PostgreSQL container did not become ready in time", file=sys.stderr)
            return 1

        stream = subprocess.run(
            [sys.executable, str(DIRECTORY / "migrate.py")],
            check=True,
            capture_output=True,
            text=True,
        ).stdout
        subprocess.run(
            ["docker", "exec", "-i", container, "psql", "-X", "-v", "ON_ERROR_STOP=1", "-U", "postgres", "-q"],
            input=stream,
            check=True,
            text=True,
            capture_output=True,
        )
        return reconcile(docker_container=container, database="postgres", use_pg_env=False)
    finally:
        subprocess.run(["docker", "stop", container], capture_output=True)


def reconcile(docker_container: str | None, database: str, use_pg_env: bool) -> int:
    retained, excluded = discover_backend_tables()
    actual = query_pg_tables(docker_container=docker_container, database=database, use_pg_env=use_pg_env)

    missing, forbidden_present = reconcile_tables(retained, actual)

    if missing:
        print(f"FAIL: {len(missing)} retained Backend table(s) missing in PG16:", file=sys.stderr)
        for tbl in missing:
            print(f"  - {tbl}", file=sys.stderr)
    if forbidden_present:
        print(f"FAIL: {len(forbidden_present)} forbidden Group-A/B/console table(s) present in PG16:", file=sys.stderr)
        for tbl in forbidden_present:
            print(f"  - {tbl}", file=sys.stderr)

    if missing or forbidden_present:
        return 1

    print(
        f"PASS: Schema reconciliation ({len(retained)}/{len(retained)} retained Backend tables "
        f"present in PG16 public schema; {len(actual)} total base tables; "
        f"0 missing; 0 forbidden; {len(excluded)} excluded by Group-A/B/optional policy)"
    )
    return 0


def main() -> int:
    parser = argparse.ArgumentParser(description="Reconcile Backend Go tables against PG16 schema.")
    parser.add_argument("--docker-container", help="Existing postgres:16-alpine container ID/name")
    parser.add_argument("--database", default="postgres", help="Database name when using --docker-container")
    parser.add_argument("--use-pg-env", action="store_true", help="Connect using PG* environment variables via psql")
    args = parser.parse_args()

    if args.docker_container or args.use_pg_env:
        return reconcile(
            docker_container=args.docker_container,
            database=args.database,
            use_pg_env=args.use_pg_env,
        )
    return run_standalone_container()


if __name__ == "__main__":
    sys.exit(main())
