"""Render a transactional migration stream for psql in one session."""

from hashlib import sha256
from pathlib import Path
import re
import sys

DIRECTORY = Path(__file__).resolve().parent
ROOT = DIRECTORY.parents[2]


def load_migrations(manifest):
    migrations = []
    seen_paths = set()
    for line in manifest.read_text(encoding="utf-8").splitlines():
        line = line.strip()
        if not line or line.startswith("#"):
            continue
        version, filename = line.split()
        if version != f"{len(migrations) + 1:03d}":
            raise ValueError(f"migration ID out of sequence: {version}")
        if not re.fullmatch(r"[A-Za-z0-9_/-]+\.sql", filename) or filename in seen_paths:
            raise ValueError(f"invalid or repeated migration path: {filename}")
        seen_paths.add(filename)
        payload = (ROOT / filename).read_bytes()
        sql = payload.decode("utf-8")
        if re.search(
            r"(?im)^[ \t]*(?:\\|(?:BEGIN|START\s+TRANSACTION|COMMIT|END|ROLLBACK|ABORT|PREPARE\s+TRANSACTION)"
            r"(?:\s+(?:WORK|TRANSACTION|AND\s+(?:NO\s+)?CHAIN|ISOLATION|READ|DEFERRABLE|NOT\s+DEFERRABLE)\b|\s*;))",
            sql,
        ):
            raise ValueError(f"migration must use the runner transaction: {filename}")
        if not sql.strip().endswith(";"):
            raise ValueError(f"migration must end with a terminated statement: {filename}")
        migrations.append((int(version), sha256(payload).hexdigest(), sql))
    if not migrations:
        raise ValueError("migration manifest is empty")
    return migrations


def render(migrations):
    expected = ",\n".join(f"({version}, '{digest}')" for version, digest, _ in migrations)
    commands = [f"""
\\set ON_ERROR_STOP on
SET search_path TO public;
SELECT pg_advisory_lock(1879047200, 1);
CREATE TABLE IF NOT EXISTS public.shiphelm_schema_migrations (
    version integer PRIMARY KEY,
    checksum text NOT NULL
);
CREATE TEMP TABLE shiphelm_expected_migrations (
    version integer PRIMARY KEY,
    checksum text NOT NULL
);
INSERT INTO shiphelm_expected_migrations VALUES
{expected};
DO $check$
BEGIN
    IF EXISTS (
        SELECT 1
        FROM public.shiphelm_schema_migrations AS applied
        LEFT JOIN shiphelm_expected_migrations AS expected USING (version)
        WHERE applied.version > (SELECT count(*) FROM public.shiphelm_schema_migrations)
           OR applied.version < 1
           OR applied.checksum IS DISTINCT FROM expected.checksum
    ) THEN
        RAISE EXCEPTION 'ShipHelm migration history does not match the manifest';
    END IF;
END
$check$;
"""]
    for version, digest, sql in migrations:
        commands.append(f"""
SELECT NOT EXISTS (
    SELECT 1 FROM public.shiphelm_schema_migrations WHERE version = {version}
) AS apply_migration \\gset
\\if :apply_migration
BEGIN;
{sql}
INSERT INTO public.shiphelm_schema_migrations VALUES ({version}, '{digest}');
COMMIT;
\\endif
""")
    commands.append("SELECT pg_advisory_unlock(1879047200, 1);\n")
    return "".join(commands)


if __name__ == "__main__":
    try:
        sys.stdout.write(render(load_migrations(DIRECTORY / "manifest.txt")))
    except (OSError, ValueError) as error:
        sys.exit(str(error))
