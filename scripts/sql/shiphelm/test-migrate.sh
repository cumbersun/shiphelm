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

migrate() {
  psql_test -q < "$streams/manifest.sql"
}

python3 "$directory/migrate.py" > "$streams/manifest.sql"
migrate &
first=$!
migrate
wait "$first"
migrate
test "$(psql_test -Atc 'SELECT count(*) FROM shiphelm_schema_migrations')" = 10
test "$(psql_test -Atc "SELECT to_regclass('public.activity_outbox')")" = activity_outbox

expect_sql_error() {
  local expected=$1 stream=$2 status=0
  psql_test -q < "$stream" > "$streams/result.log" 2>&1 || status=$?
  if [[ "$status" != 3 ]] || ! grep -Fq "$expected" "$streams/result.log"; then
    cat "$streams/result.log" >&2
    echo "Expected psql script failure: $expected" >&2
    exit 1
  fi
}

python3 - "$directory/migrate.py" > "$streams/failure.sql" <<'PY'
import runpy
import sys

runner = runpy.run_path(sys.argv[1])
migrations = runner["load_migrations"](runner["DIRECTORY"] / "manifest.txt")
migrations.append((11, "injected", "CREATE TABLE public.must_rollback (id integer); SELECT 1/0;"))
print(runner["render"](migrations))
PY
expect_sql_error "division by zero" "$streams/failure.sql"
test -z "$(psql_test -Atc "SELECT to_regclass('public.must_rollback')")"
test "$(psql_test -Atc 'SELECT count(*) FROM shiphelm_schema_migrations')" = 10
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
psql_test -q < "$directory/demo-seed.sql"
psql_test -qc "UPDATE projects SET name = 'Edited demo' WHERE project_key = 'shiphelm-demo-observatory'"
psql_test -q < "$directory/demo-seed.sql"

test "$(psql_test -Atc "
  SELECT p.name || ':' || t.status
  FROM users AS u
  JOIN projects AS p ON p.owner_user_id = u.id
  JOIN requirements AS r ON r.project_id = p.id
  JOIN requirement_phases AS phase ON phase.requirement_id = r.id
  JOIN requirement_nodes AS node ON node.requirement_phase_id = phase.id AND node.requirement_id = r.id
  JOIN requirement_tasks AS t ON t.requirement_node_id = node.id AND t.requirement_id = r.id
  WHERE u.user_key = 'shiphelm-demo-inactive-owner'
    AND u.status = 'INACTIVE' AND u.username = ''
    AND t.task_no = 'DEMO-OBS-TASK-1'
")" = "Edited demo:success"
