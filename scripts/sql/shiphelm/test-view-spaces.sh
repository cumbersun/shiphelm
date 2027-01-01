#!/usr/bin/env bash
set -euo pipefail

directory=$(cd "$(dirname "$0")" && pwd)
container=$(docker run --detach --rm --network none -e POSTGRES_HOST_AUTH_METHOD=trust postgres:16-alpine)
trap 'docker stop "$container" >/dev/null' EXIT
for attempt in {1..30}; do
    if docker exec "$container" pg_isready -h localhost -U postgres >/dev/null; then
        break
    fi
    sleep 1
done

psql_db() {
    docker exec -i "$container" psql -X -q -v ON_ERROR_STOP=1 -U postgres -d "$@"
}

psql_db postgres <<'SQL'
CREATE DATABASE fresh;
CREATE DATABASE upgrade_020;
CREATE DATABASE upgrade_021;
CREATE DATABASE existing;
CREATE DATABASE incompatible;
SQL

render_prefix() {
    local count=$1
    python3 - "$directory/migrate.py" "$count" <<'PY'
import runpy
import sys

runner = runpy.run_path(sys.argv[1])
count = int(sys.argv[2])
print(runner["render"](runner["load_migrations"](runner["DIRECTORY"] / "manifest.txt")[:count]))
PY
}

for db in upgrade_020 existing incompatible; do
    render_prefix 20 | psql_db "$db" >/dev/null
done
render_prefix 21 | psql_db upgrade_021 >/dev/null

psql_db existing <<'SQL'
CREATE TABLE public.view_spaces (
    view_id uuid NOT NULL REFERENCES public.query_views (id) ON DELETE CASCADE,
    space_id uuid NOT NULL REFERENCES public.spaces (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT historical_view_spaces_key UNIQUE (view_id, space_id)
);
INSERT INTO public.users (id, user_key, username, status)
VALUES ('00000000-0000-0000-0000-000000000010', 'sh70-user', 'sh70-user', 'ACTIVE');
INSERT INTO public.spaces (id, name)
VALUES ('00000000-0000-0000-0000-000000000011', 'SH-70 space A'),
       ('00000000-0000-0000-0000-000000000012', 'SH-70 space B'),
       ('00000000-0000-0000-0000-000000000015', 'SH-70 space C');
INSERT INTO public.query_views (id, name, entity, scope, visibility, space_id, created_by)
VALUES ('00000000-0000-0000-0000-000000000013', 'SH-70 existing view', 'requirement', 'space', 'custom',
        '00000000-0000-0000-0000-000000000011', '00000000-0000-0000-0000-000000000010'),
       ('00000000-0000-0000-0000-000000000014', 'SH-70 space B view', 'requirement', 'space', 'custom',
        '00000000-0000-0000-0000-000000000012', '00000000-0000-0000-0000-000000000010');
INSERT INTO public.view_spaces (view_id, space_id, created_at)
VALUES ('00000000-0000-0000-0000-000000000013', '00000000-0000-0000-0000-000000000011', '2026-10-01T00:00:00Z');
SQL
psql_db incompatible -c 'CREATE TABLE public.view_spaces (view_id text, space_id uuid, created_at timestamptz)' >/dev/null

for db in fresh upgrade_020 upgrade_021 existing; do
    for run in first repeat; do
        python3 "$directory/migrate.py" | psql_db "$db" >/dev/null
    done
    psql_db "$db" <<'SQL'
-- Recheck the catalog contract even when the runner skipped 022 on repeat.
DO $assert$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM public.shiphelm_schema_migrations WHERE version = 22)
       OR NOT EXISTS (
           SELECT 1 FROM pg_indexes WHERE schemaname = 'public' AND tablename = 'view_spaces'
           AND indexdef LIKE '% USING btree (space_id)'
       ) THEN
        RAISE EXCEPTION 'expected applied migration 022 and a reverse space_id index';
    END IF;
END
$assert$;
SQL
    echo "PASS: $db migration and repeat"
done

psql_db existing <<'SQL'
DO $assert$
DECLARE
    user_id uuid := '00000000-0000-0000-0000-000000000010';
    space_a uuid := '00000000-0000-0000-0000-000000000011';
    space_b uuid := '00000000-0000-0000-0000-000000000012';
    space_c uuid := '00000000-0000-0000-0000-000000000015';
    view_a uuid := '00000000-0000-0000-0000-000000000013';
    view_b uuid := '00000000-0000-0000-0000-000000000014';
    found_spaces uuid[];
BEGIN
    -- Existing valid association is preserved with original timestamp.
    IF NOT EXISTS (
        SELECT 1 FROM public.view_spaces
        WHERE view_id = view_a AND space_id = space_a AND created_at = '2026-10-01T00:00:00Z'::timestamptz
    ) THEN
        RAISE EXCEPTION 'lost existing view_spaces row';
    END IF;

    -- Default created_at works and does not leak into other spaces/views.
    INSERT INTO public.view_spaces (view_id, space_id) VALUES (view_b, space_b), (view_a, space_c);
    SELECT array_agg(space_id ORDER BY space_id) INTO found_spaces
    FROM public.view_spaces WHERE view_id = view_a;
    IF found_spaces <> ARRAY[space_a, space_c] THEN
        RAISE EXCEPTION 'unexpected spaces for view A: %', found_spaces;
    END IF;

    SELECT array_agg(space_id ORDER BY space_id) INTO found_spaces
    FROM public.view_spaces WHERE view_id = view_b;
    IF found_spaces <> ARRAY[space_b] THEN
        RAISE EXCEPTION 'expected space B association on view B, got: %', found_spaces;
    END IF;

    -- Duplicate (view_id, space_id) is rejected.
    BEGIN
        INSERT INTO public.view_spaces (view_id, space_id, created_at) VALUES (view_a, space_a, now());
        RAISE EXCEPTION 'accepted duplicate view_spaces association';
    EXCEPTION WHEN unique_violation THEN NULL;
    END;

    -- Orphan space_id and orphan view_id are rejected.
    BEGIN
        INSERT INTO public.view_spaces (view_id, space_id, created_at) VALUES (view_a, gen_random_uuid(), now());
        RAISE EXCEPTION 'accepted orphan space_id';
    EXCEPTION WHEN foreign_key_violation THEN NULL;
    END;
    BEGIN
        INSERT INTO public.view_spaces (view_id, space_id, created_at) VALUES (gen_random_uuid(), space_a, now());
        RAISE EXCEPTION 'accepted orphan view_id';
    EXCEPTION WHEN foreign_key_violation THEN NULL;
    END;

    -- Hard delete on space or query_view cascades cleanly without affecting other spaces.
    DELETE FROM public.spaces WHERE id = space_c;
    IF EXISTS (SELECT 1 FROM public.view_spaces WHERE space_id = space_c) THEN
        RAISE EXCEPTION 'view_spaces survived space deletion';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM public.view_spaces WHERE view_id = view_a AND space_id = space_a)
       OR NOT EXISTS (SELECT 1 FROM public.view_spaces WHERE view_id = view_b AND space_id = space_b) THEN
        RAISE EXCEPTION 'deleting space C affected other space associations';
    END IF;

    DELETE FROM public.query_views WHERE id = view_a;
    IF EXISTS (SELECT 1 FROM public.view_spaces WHERE view_id = view_a) THEN
        RAISE EXCEPTION 'view_spaces survived query_view deletion';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM public.view_spaces WHERE view_id = view_b AND space_id = space_b) THEN
        RAISE EXCEPTION 'deleting view A affected view B association';
    END IF;
END
$assert$;
SQL
echo 'PASS: existing association preserved, space isolation verified, duplicate and orphans rejected, deletes cascade'

if result=$(python3 "$directory/migrate.py" | psql_db incompatible 2>&1); then
    echo 'Expected migration to reject incompatible history' >&2
    exit 1
fi
if [[ "$result" != *'must be a table with non-null UUID'* ]] ||
   [[ $(psql_db incompatible -Atc 'SELECT max(version) FROM public.shiphelm_schema_migrations') != 21 ]]; then
    printf '%s\n' "$result" >&2
    exit 1
fi
echo 'PASS: incompatible schema rejected without recording 022'
