#!/usr/bin/env bash
set -euo pipefail

directory=$(cd "$(dirname "$0")" && pwd)
streams=$(mktemp -d)
container=
cleanup() {
  if [[ -n "$container" ]]; then
    docker stop "$container" >/dev/null
  fi
  rm -rf "$streams"
}
trap cleanup EXIT

manifest_count=$(python3 - "$directory/migrate.py" <<'PY'
import runpy
import sys

runner = runpy.run_path(sys.argv[1])
migrations = runner["load_migrations"](runner["DIRECTORY"] / "manifest.txt")
print(len(migrations))
PY
)

if (( manifest_count < 15 )); then
  echo "Expected at least 15 manifest migrations, got $manifest_count" >&2
  exit 1
fi

container=$(docker run --detach --rm --network none -e POSTGRES_HOST_AUTH_METHOD=trust postgres:16-alpine)

for attempt in {1..30}; do
  if docker exec "$container" pg_isready -h localhost -U postgres >/dev/null; then
    break
  fi
  sleep 1
done

psql_test() {
  docker exec -i "$container" psql -X -v ON_ERROR_STOP=1 -U postgres "$@"
}

psql_db() {
  local dbname=$1
  shift
  docker exec -i "$container" psql -X -v ON_ERROR_STOP=1 -U postgres -d "$dbname" "$@"
}

migrate() {
  psql_test -q < "$streams/manifest.sql"
}

expect_sql_error() {
  local expected=$1 stream=$2 status=0
  psql_test -q < "$stream" > "$streams/result.log" 2>&1 || status=$?
  if [[ "$status" != 3 ]] || ! grep -Fq "$expected" "$streams/result.log"; then
    cat "$streams/result.log" >&2
    echo "Expected psql script failure: $expected" >&2
    exit 1
  fi
}

expect_reconcile_fail() {
  local dbname=$1 expected=$2 status=0
  python3 "$directory/check-schema-reconciliation.py" --docker-container "$container" --database "$dbname" \
    > "$streams/reconcile_neg.log" 2>&1 || status=$?
  if [[ "$status" == 0 ]] || ! grep -Fq "$expected" "$streams/reconcile_neg.log"; then
    cat "$streams/reconcile_neg.log" >&2
    echo "Expected schema reconciliation failure containing: $expected (exit=$status)" >&2
    exit 1
  fi
}

mapfile -t retained_announcement_tables < <(python3 - "$directory/check-schema-reconciliation.py" <<'PY'
import runpy
import sys

mod = runpy.run_path(sys.argv[1])
for tbl in sorted(mod["RETAINED_ANNOUNCEMENT_TABLES"]):
    print(tbl)
PY
)

if (( ${#retained_announcement_tables[@]} != 4 )); then
  echo "Expected 4 retained announcement tables, got ${#retained_announcement_tables[@]}" >&2
  exit 1
fi

# 1. Full migration on empty PG16 + concurrent startup + idempotent rerun
python3 "$directory/migrate.py" > "$streams/manifest.sql"
migrate &
first=$!
migrate
wait "$first"
migrate
test "$(psql_test -Atc 'SELECT count(*) FROM shiphelm_schema_migrations')" = "$manifest_count"
test "$(psql_test -Atc 'SELECT count(*) FROM spaces')" = 0

# 2. Assert v0.1 core & auth tables exist and excluded A-group/console tables are absent
core_tables=(
  users roles user_roles user_identities user_local_credentials
  spaces business space_business parent_business_info business_repositories business_modules
  permission_groups permission_items permission_group_items
  user_groups user_group_members role_assignments business_user_group_permissions
  audit_rules audit_logs
  projects project_members project_role_instances project_business
  project_collaboration_businesses project_relations project_risks
  tags tag_business_mapping project_tags
  requirements requirement_business requirement_business_line
  requirement_comments requirement_relations requirement_tags
  requirement_participants requirement_phases requirement_nodes
  requirement_tasks requirement_assets
  requirement_templates requirement_template_phases requirement_template_nodes requirement_template_node_skills
  work_items storage_objects task_artifacts task_owner_bindings artifacts_owner_bindings
  attachments activity_attachments activity_outbox
  skills skill_grants project_knowledge_sources project_knowledge_documents project_knowledge_traces
  gateway_configs local_gateway_devices local_conversations local_conversation_messages
  local_conversation_runs local_conversation_run_events local_conversation_artifacts
  agent_api_credentials mcp_server_configs
  webhook_subscriptions webhook_events webhook_deliveries webhook_delivery_attempts webhook_fanout_offsets
)

for tbl in "${core_tables[@]}" "${retained_announcement_tables[@]}"; do
  found=$(psql_test -Atc "SELECT to_regclass('public.${tbl}')")
  if [[ "$found" != "$tbl" ]]; then
    echo "Missing expected core/announcement table: public.${tbl}" >&2
    exit 1
  fi
done

# 2b. Full Backend Go schema reconciliation against fresh PG16
# (Single source of truth for retained v0.1 tables and excluded Group-A/B/console_* policy)
python3 "$directory/check-schema-reconciliation.py" --docker-container "$container" --database postgres

# 2c. Negative schema reconciliation checks on a disposable copy of the migrated DB
psql_test -qc "CREATE DATABASE shiphelm_reconcile_neg_test TEMPLATE postgres;"

# Missing required announcement table must fail reconciliation
psql_db shiphelm_reconcile_neg_test -qc "DROP TABLE public.console_announcement_operations;"
expect_reconcile_fail shiphelm_reconcile_neg_test "console_announcement_operations"

# Restoring migration 018 brings the disposable DB back to a valid state
psql_db shiphelm_reconcile_neg_test -q < "$directory/migrations/018_console_announcements.sql"
python3 "$directory/check-schema-reconciliation.py" --docker-container "$container" --database shiphelm_reconcile_neg_test

# Non-announcement console_* table must still be rejected as forbidden
psql_db shiphelm_reconcile_neg_test -qc "CREATE TABLE public.console_members (id integer);"
expect_reconcile_fail shiphelm_reconcile_neg_test "console_members"
psql_db shiphelm_reconcile_neg_test -qc "DROP TABLE public.console_members;"

# Other excluded Group-A/B prefix & exact tables must still be rejected as forbidden
psql_db shiphelm_reconcile_neg_test -qc "CREATE TABLE public.lark_forbidden_probe (id integer); CREATE TABLE public.nimbus_release_orders (id integer);"
expect_reconcile_fail shiphelm_reconcile_neg_test "lark_forbidden_probe"
expect_reconcile_fail shiphelm_reconcile_neg_test "nimbus_release_orders"
psql_test -qc "DROP DATABASE shiphelm_reconcile_neg_test;"

# 3. Incremental upgrade tests: 001~010 -> latest and 001~012 -> latest
psql_test -qc "CREATE DATABASE shiphelm_upgrade_test;"
python3 - "$directory/migrate.py" > "$streams/legacy_010.sql" <<'PY'
import runpy
import sys

runner = runpy.run_path(sys.argv[1])
migrations = runner["load_migrations"](runner["DIRECTORY"] / "manifest.txt")[:10]
print(runner["render"](migrations))
PY

psql_db shiphelm_upgrade_test -q < "$streams/legacy_010.sql"
test "$(psql_db shiphelm_upgrade_test -Atc 'SELECT count(*) FROM shiphelm_schema_migrations')" = 10
test -z "$(psql_db shiphelm_upgrade_test -Atc "SELECT to_regclass('public.spaces')")"

psql_db shiphelm_upgrade_test -q < "$streams/manifest.sql"
psql_db shiphelm_upgrade_test -q < "$streams/manifest.sql"
test "$(psql_db shiphelm_upgrade_test -Atc 'SELECT count(*) FROM shiphelm_schema_migrations')" = "$manifest_count"
for tbl in spaces work_items user_identities user_local_credentials local_gateway_devices agent_api_credentials webhook_subscriptions requirement_business requirement_business_line bugs missions cases workflows query_views; do
  test "$(psql_db shiphelm_upgrade_test -Atc "SELECT to_regclass('public.${tbl}')")" = "$tbl"
done
python3 "$directory/check-schema-reconciliation.py" --docker-container "$container" --database shiphelm_upgrade_test

psql_test -qc "CREATE DATABASE shiphelm_upgrade_012_test;"
python3 - "$directory/migrate.py" > "$streams/legacy_012.sql" <<'PY'
import runpy
import sys

runner = runpy.run_path(sys.argv[1])
migrations = runner["load_migrations"](runner["DIRECTORY"] / "manifest.txt")[:12]
print(runner["render"](migrations))
PY

psql_db shiphelm_upgrade_012_test -q < "$streams/legacy_012.sql"
test "$(psql_db shiphelm_upgrade_012_test -Atc 'SELECT count(*) FROM shiphelm_schema_migrations')" = 12
test -z "$(psql_db shiphelm_upgrade_012_test -Atc "SELECT to_regclass('public.bugs')")"

psql_db shiphelm_upgrade_012_test -q < "$streams/manifest.sql"
psql_db shiphelm_upgrade_012_test -q < "$streams/manifest.sql"
test "$(psql_db shiphelm_upgrade_012_test -Atc 'SELECT count(*) FROM shiphelm_schema_migrations')" = "$manifest_count"
python3 "$directory/check-schema-reconciliation.py" --docker-container "$container" --database shiphelm_upgrade_012_test

# 3b. Incremental upgrade test: 001~017 (pre-018) -> latest verifying all 4 announcement tables
psql_test -qc "CREATE DATABASE shiphelm_upgrade_017_test;"
python3 - "$directory/migrate.py" > "$streams/legacy_017.sql" <<'PY'
import runpy
import sys

runner = runpy.run_path(sys.argv[1])
migrations = runner["load_migrations"](runner["DIRECTORY"] / "manifest.txt")[:17]
print(runner["render"](migrations))
PY

psql_db shiphelm_upgrade_017_test -q < "$streams/legacy_017.sql"
test "$(psql_db shiphelm_upgrade_017_test -Atc 'SELECT count(*) FROM shiphelm_schema_migrations')" = 17
for tbl in "${retained_announcement_tables[@]}"; do
  test -z "$(psql_db shiphelm_upgrade_017_test -Atc "SELECT to_regclass('public.${tbl}')")"
done

psql_db shiphelm_upgrade_017_test -q < "$streams/manifest.sql"
psql_db shiphelm_upgrade_017_test -q < "$streams/manifest.sql"
test "$(psql_db shiphelm_upgrade_017_test -Atc 'SELECT count(*) FROM shiphelm_schema_migrations')" = "$manifest_count"
for tbl in "${retained_announcement_tables[@]}"; do
  test "$(psql_db shiphelm_upgrade_017_test -Atc "SELECT to_regclass('public.${tbl}')")" = "$tbl"
done
python3 "$directory/check-schema-reconciliation.py" --docker-container "$container" --database shiphelm_upgrade_017_test

# 4. Transaction rollback, ledger gap detection, and checksum tamper rejection
python3 - "$directory/migrate.py" > "$streams/failure.sql" <<'PY'
import runpy
import sys

runner = runpy.run_path(sys.argv[1])
migrations = runner["load_migrations"](runner["DIRECTORY"] / "manifest.txt")
migrations.append((len(migrations) + 1, "injected", "CREATE TABLE public.must_rollback (id integer); SELECT 1/0;"))
print(runner["render"](migrations))
PY
expect_sql_error "division by zero" "$streams/failure.sql"
test -z "$(psql_test -Atc "SELECT to_regclass('public.must_rollback')")"
test "$(psql_test -Atc 'SELECT count(*) FROM shiphelm_schema_migrations')" = "$manifest_count"
migrate

checksum=$(psql_test -Atc "SELECT checksum FROM shiphelm_schema_migrations WHERE version = 2")
psql_test -qc "DELETE FROM shiphelm_schema_migrations WHERE version = 2"
expect_sql_error "ShipHelm migration history does not match the manifest" "$streams/manifest.sql"
psql_test -q -v checksum="$checksum" <<'SQL'
INSERT INTO shiphelm_schema_migrations VALUES (2, :'checksum');
SQL

checksum=$(psql_test -Atc "SELECT checksum FROM shiphelm_schema_migrations WHERE version = 1")
psql_test -qc "UPDATE shiphelm_schema_migrations SET checksum = 'modified' WHERE version = 1"
expect_sql_error "ShipHelm migration history does not match the manifest" "$streams/manifest.sql"
psql_test -q -v checksum="$checksum" <<'SQL'
UPDATE shiphelm_schema_migrations SET checksum = :'checksum' WHERE version = 1;
SQL

# 5. Functional smoke: auth, MCP credential, gateway device, and auto-sequence inserts (rolled back)
psql_test -q <<'SQL'
BEGIN;
INSERT INTO public.users (id, user_key, username, status)
VALUES ('34907265-da6d-48c2-9b54-100000000001', 'smoke-user', 'smoke-user', 'ACTIVE');
INSERT INTO public.user_identities (user_id, provider, provider_user_id, provider_login)
VALUES ('34907265-da6d-48c2-9b54-100000000001', 'github', '999999', 'smoke-gh');
INSERT INTO public.user_local_credentials (user_id, username, password_hash)
VALUES ('34907265-da6d-48c2-9b54-100000000001', 'smoke-user', '$argon2id$dummy');
INSERT INTO public.agent_api_credentials (user_id, name, secret_hash, secret_prefix)
VALUES ('34907265-da6d-48c2-9b54-100000000001', 'smoke-mcp-key', 'sha256-dummy', 'sh_smoke');
INSERT INTO public.local_gateway_devices (id, user_id, device_name, platform, arch, device_token_hash)
VALUES ('34907265-da6d-48c2-9b54-100000000002', '34907265-da6d-48c2-9b54-100000000001', 'Smoke Linux', 'linux', 'amd64', E'\\xdeadbeef');
INSERT INTO public.console_announcements (
  id, title, type, summary, body, audience_mode, recipient_ids,
  banner_enabled, banner_text, banner_expires_at, status, version,
  source_version, content_revision, recipient_count,
  created_by, updated_by, created_at, updated_at, published_at
) VALUES (
  '34907265-da6d-48c2-9b54-100000000003', 'Smoke Release', 'release',
  'Smoke summary', 'Smoke body', 'all', '[]'::jsonb,
  true, 'Smoke banner text', now() + interval '1 hour', 'published', 2,
  1, 1, 1,
  '34907265-da6d-48c2-9b54-100000000001', '34907265-da6d-48c2-9b54-100000000001',
  now(), now(), now()
);
INSERT INTO public.console_announcement_recipients (announcement_id, user_id, published_at)
VALUES ('34907265-da6d-48c2-9b54-100000000003', '34907265-da6d-48c2-9b54-100000000001', now());
SELECT a.id, a.title, a.banner_text
FROM public.console_announcements a
JOIN public.console_announcement_recipients r
  ON r.announcement_id = a.id AND r.user_id = '34907265-da6d-48c2-9b54-100000000001'
JOIN public.users u ON u.id = r.user_id
WHERE u.deleted_at IS NULL AND (u.status = 'ACTIVE' OR u.status = '')
  AND a.deleted_at IS NULL AND a.status = 'published'
  AND a.banner_enabled AND a.banner_stopped_at IS NULL
  AND a.banner_expires_at > now() AND r.banner_dismissed_at IS NULL;
SELECT nextval('public.bug_seq'), nextval('public.mission_no_seq');
ROLLBACK;
SQL

# 6. Optional demo-seed idempotency and retention of user edits
psql_test -q < "$directory/demo-seed.sql"
psql_test -qc "UPDATE projects SET name = 'Edited demo' WHERE project_key = 'shiphelm-demo-observatory'"
psql_test -q < "$directory/demo-seed.sql"

test "$(psql_test -Atc "
  SELECT s.name || '|' || b.name || '|' || p.name || '|' || w.status || '|' || t.status
  FROM users AS u
  JOIN spaces AS s ON s.id = '34907265-da6d-48c2-9b54-000000000010'
  JOIN space_business AS sb ON sb.space_id = s.id AND sb.deleted_at IS NULL
  JOIN business AS b ON b.id = sb.business_id AND b.deleted_at IS NULL
  JOIN projects AS p ON p.owner_user_id = u.id AND p.space_id = s.id AND p.business_id = b.id
  JOIN project_business AS pb ON pb.project_id = p.id AND pb.business_id = b.id
  JOIN requirements AS r ON r.project_id = p.id AND r.business_id = b.id
  JOIN requirement_business AS rb ON rb.requirement_id = r.id AND rb.business_id = b.id
  JOIN requirement_business_line AS rbl ON rbl.requirement_id = r.id AND rbl.business_id = b.id AND rbl.business_type = 'LEAD'
  JOIN requirement_phases AS phase ON phase.requirement_id = r.id
  JOIN requirement_nodes AS node ON node.requirement_phase_id = phase.id AND node.requirement_id = r.id
  JOIN work_items AS w ON w.requirement_node_id = node.id AND w.requirement_id = r.id
  JOIN requirement_tasks AS t ON t.requirement_node_id = node.id AND t.requirement_id = r.id AND t.work_item_id = w.id
  WHERE u.user_key = 'shiphelm-demo-inactive-owner'
    AND u.status = 'INACTIVE' AND u.username = ''
    AND t.task_no = 'DEMO-OBS-TASK-1'
    AND w.work_item_no LIKE 'WI-%'
    AND p.project_no IS NOT NULL
")" = "Demo Observatory Space|Stargazing Operations|Edited demo|completed|success"

echo "PASS: ShipHelm PG16 migration suite (${manifest_count} migrations, fresh + 001~010/001~012/001~017 upgrade + rollback/checksum + positive/negative schema reconciliation + demo-seed)"
