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
CREATE DATABASE upgrade;
CREATE DATABASE existing;
CREATE DATABASE incompatible;
SQL

render_through_020() {
    python3 - "$directory/migrate.py" <<'PY'
import runpy
import sys

runner = runpy.run_path(sys.argv[1])
print(runner["render"](runner["load_migrations"](runner["DIRECTORY"] / "manifest.txt")[:20]))
PY
}

for db in upgrade existing incompatible; do
    render_through_020 | psql_db "$db" >/dev/null
done

psql_db existing <<'SQL'
CREATE TABLE public.bug_business (
    bug_id uuid NOT NULL REFERENCES public.bugs (id) ON DELETE CASCADE,
    business_id uuid NOT NULL REFERENCES public.business (id) ON DELETE CASCADE,
    CONSTRAINT historical_bug_business_key UNIQUE (bug_id, business_id)
);
INSERT INTO public.business (id, name)
VALUES ('00000000-0000-0000-0000-000000000001', 'SH-59 primary'),
       ('00000000-0000-0000-0000-000000000002', 'SH-59 collaborator');
INSERT INTO public.bugs (id, bug_no, title, primary_business_id)
VALUES ('00000000-0000-0000-0000-000000000003', 'SH59-1', 'SH-59 existing bug',
        '00000000-0000-0000-0000-000000000001');
INSERT INTO public.bug_business VALUES
    ('00000000-0000-0000-0000-000000000003', '00000000-0000-0000-0000-000000000002');
SQL
psql_db incompatible -c 'CREATE TABLE public.bug_business (bug_id text, business_id uuid)' >/dev/null

for db in fresh upgrade existing; do
    for run in first repeat; do
        python3 "$directory/migrate.py" | psql_db "$db" >/dev/null
    done
    psql_db "$db" <<'SQL'
-- Recheck the catalog contract even when the runner skipped 021 on repeat.
DO $assert$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM public.shiphelm_schema_migrations WHERE version = 21)
       OR NOT EXISTS (
           SELECT 1 FROM pg_indexes WHERE schemaname = 'public' AND tablename = 'bug_business'
           AND indexdef LIKE '% USING btree (business_id)'
       ) THEN
        RAISE EXCEPTION 'expected applied migration 021 and a reverse index';
    END IF;
END
$assert$;
SQL
    echo "PASS: $db migration and repeat"
done

psql_db existing <<'SQL'
DO $assert$
DECLARE
    bug uuid := '00000000-0000-0000-0000-000000000003';
    collaborator uuid := '00000000-0000-0000-0000-000000000002';
BEGIN
    IF NOT EXISTS (SELECT 1 FROM public.bug_business WHERE bug_id = bug AND business_id = collaborator) THEN
        RAISE EXCEPTION 'lost existing collaboration';
    END IF;
    BEGIN
        INSERT INTO public.bug_business VALUES (bug, collaborator);
        RAISE EXCEPTION 'accepted duplicate collaboration';
    EXCEPTION WHEN unique_violation THEN NULL;
    END;
    BEGIN
        INSERT INTO public.bug_business VALUES (bug, gen_random_uuid());
        RAISE EXCEPTION 'accepted orphan business';
    EXCEPTION WHEN foreign_key_violation THEN NULL;
    END;
    BEGIN
        INSERT INTO public.bug_business VALUES (gen_random_uuid(), collaborator);
        RAISE EXCEPTION 'accepted orphan bug';
    EXCEPTION WHEN foreign_key_violation THEN NULL;
    END;
    DELETE FROM public.business WHERE id = collaborator;
    IF EXISTS (SELECT 1 FROM public.bug_business) THEN
        RAISE EXCEPTION 'collaboration survived business deletion';
    END IF;
    INSERT INTO public.bug_business VALUES (bug, '00000000-0000-0000-0000-000000000001');
    DELETE FROM public.bugs WHERE id = bug;
    IF EXISTS (SELECT 1 FROM public.bug_business) THEN
        RAISE EXCEPTION 'collaboration survived bug deletion';
    END IF;
END
$assert$;
SQL
echo 'PASS: existing relationship preserved, duplicate and orphans rejected, deletes cascade'

if result=$(python3 "$directory/migrate.py" | psql_db incompatible 2>&1); then
    echo 'Expected migration to reject incompatible history' >&2
    exit 1
fi
if [[ "$result" != *'must be a table with non-null UUID'* ]] ||
   [[ $(psql_db incompatible -Atc 'SELECT max(version) FROM public.shiphelm_schema_migrations') != 20 ]]; then
    printf '%s\n' "$result" >&2
    exit 1
fi
echo 'PASS: incompatible schema rejected without recording 021'
