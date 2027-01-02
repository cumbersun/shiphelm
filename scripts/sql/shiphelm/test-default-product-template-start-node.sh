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

render_through() {
    local count=$1
    python3 - "$directory/migrate.py" "$count" <<'PY'
import runpy
import sys

runner = runpy.run_path(sys.argv[1])
count = int(sys.argv[2])
print(runner["render"](runner["load_migrations"](runner["DIRECTORY"] / "manifest.txt")[:count]))
PY
}

psql_db postgres <<'SQL'
CREATE DATABASE fresh;
CREATE DATABASE upgrade_020;
CREATE DATABASE upgrade_022;
CREATE DATABASE existing_start;
CREATE DATABASE custom_default;
SQL

for db in upgrade_020 existing_start custom_default; do
    render_through 20 | psql_db "$db" >/dev/null
done
render_through 22 | psql_db upgrade_022 >/dev/null

# Case A: Existing DB already has a valid custom start_1 on prd-rnd + an instantiated requirement.
psql_db existing_start <<'SQL'
UPDATE public.requirement_template_nodes
SET sort_order = sort_order + 100
WHERE template_phase_id = '71000000-0000-0000-0000-000000000001'::uuid;
UPDATE public.requirement_template_nodes
SET sort_order = sort_order - 99
WHERE template_phase_id = '71000000-0000-0000-0000-000000000001'::uuid;

INSERT INTO public.requirement_template_nodes (
    id, template_phase_id, role_id, category, node_code, title, series, node_type,
    sort_order, can_skip, skip_task_generation, status_text, extra
)
SELECT
    '72000000-0000-0000-0000-000000000099'::uuid,
    '71000000-0000-0000-0000-000000000001'::uuid,
    r.id, 'PD', 'start_1', '已有自定义新建', 'P', 'WORKFLOW_CARD',
    1, false, true, '已有自定义新建', '{"custom":true}'::jsonb
FROM public.roles r
WHERE r.role_key = 'PD' AND r.deleted_at IS NULL
LIMIT 1;

INSERT INTO public.projects (id, project_key, name, status)
VALUES ('80000000-0000-0000-0000-000000000001'::uuid, 'proj-existing', 'Existing Project', 'in_progress');

INSERT INTO public.requirements (
    id, requirement_no, project_id, template_id, title, description, priority, status, current_phase_code
) VALUES (
    '81000000-0000-0000-0000-000000000001'::uuid,
    'REQ-EXISTING-1',
    '80000000-0000-0000-0000-000000000001'::uuid,
    '70000000-0000-0000-0000-000000000001'::uuid,
    '既有已实例化需求', 'existing requirement', 'P2', 'ACTIVE', 'START'
);

INSERT INTO public.requirement_phases (
    id, requirement_id, phase_code, phase_name, phase_order, status
) VALUES (
    '82000000-0000-0000-0000-000000000001'::uuid,
    '81000000-0000-0000-0000-000000000001'::uuid,
    'START', '阶段一：需求启动', 1, 'ACTIVE'
);

INSERT INTO public.requirement_nodes (
    id, requirement_id, requirement_phase_id, role_id, node_code, title, node_type, status, sort_order
)
SELECT
    '83000000-0000-0000-0000-000000000001'::uuid,
    '81000000-0000-0000-0000-000000000001'::uuid,
    '82000000-0000-0000-0000-000000000001'::uuid,
    r.id, 'P1', '需求调研', 'WORKFLOW_CARD', 'pending', 1
FROM public.roles r
WHERE r.role_key = 'PD' AND r.deleted_at IS NULL
LIMIT 1;
SQL

# Case B: User replaced default template with a custom template (is_default = true) without start_1.
psql_db custom_default <<'SQL'
UPDATE public.requirement_templates
SET is_default = false
WHERE id = '70000000-0000-0000-0000-000000000001'::uuid;

INSERT INTO public.requirement_templates (
    id, template_key, name, description, version, status, is_default, extra
) VALUES (
    '70000000-0000-0000-0000-000000000901'::uuid,
    'custom-product', '自定义产品流程', '用户自定义默认模板', 1, 'PUBLISHED', true, '{}'::jsonb
);

INSERT INTO public.requirement_template_phases (
    id, template_id, owner_role_id, phase_code, phase_name, phase_order, extra
)
SELECT
    '71000000-0000-0000-0000-000000000901'::uuid,
    '70000000-0000-0000-0000-000000000901'::uuid,
    r.id, 'START', '自定义启动', 1, '{}'::jsonb
FROM public.roles r
WHERE r.role_key = 'PD' AND r.deleted_at IS NULL
LIMIT 1;

INSERT INTO public.requirement_template_nodes (
    id, template_phase_id, role_id, node_code, title, series, node_type, sort_order, can_skip, extra
)
SELECT
    '72000000-0000-0000-0000-000000000901'::uuid,
    '71000000-0000-0000-0000-000000000901'::uuid,
    r.id, 'C1', '自定义节点', 'P', 'WORKFLOW_CARD', 1, true, '{}'::jsonb
FROM public.roles r
WHERE r.role_key = 'PD' AND r.deleted_at IS NULL
LIMIT 1;
SQL

# Apply full migration twice (first + idempotent repeat) across all scenarios.
for db in fresh upgrade_020 upgrade_022 existing_start custom_default; do
    for run in first repeat; do
        python3 "$directory/migrate.py" | psql_db "$db" >/dev/null
    done
done

# Verify fresh, upgrade_020, upgrade_022 have start_1 + preserved P1/P2/P3 without duplicates.
for db in fresh upgrade_020 upgrade_022; do
    psql_db "$db" <<'SQL'
DO $assert$
DECLARE
    start_nodes text;
    start_attrs text;
    quick_start_count integer;
BEGIN
    IF NOT EXISTS (SELECT 1 FROM public.shiphelm_schema_migrations WHERE version = 23) THEN
        RAISE EXCEPTION 'expected migration 023 in ledger';
    END IF;

    SELECT string_agg(n.node_code || ':' || n.sort_order::text, ',' ORDER BY n.sort_order)
    INTO start_nodes
    FROM public.requirement_template_nodes n
    WHERE n.template_phase_id = '71000000-0000-0000-0000-000000000001'::uuid
      AND n.deleted_at IS NULL;

    IF start_nodes IS DISTINCT FROM 'start_1:1,P1:2,P2:3,P3:4' THEN
        RAISE EXCEPTION 'unexpected prd-rnd START nodes: %', COALESCE(start_nodes, '<null>');
    END IF;

    SELECT n.title || '|' || r.role_key || '|' || COALESCE(n.category, '') || '|' ||
           n.series || '|' || n.can_skip::text || '|' || n.skip_task_generation::text || '|' ||
           COALESCE(n.status_text, '')
    INTO start_attrs
    FROM public.requirement_template_nodes n
    JOIN public.roles r ON r.id = n.role_id
    WHERE n.template_phase_id = '71000000-0000-0000-0000-000000000001'::uuid
      AND n.node_code = 'start_1'
      AND n.deleted_at IS NULL;

    IF start_attrs IS DISTINCT FROM '新建|PD|PD|P|false|true|新建' THEN
        RAISE EXCEPTION 'unexpected start_1 attributes: %', COALESCE(start_attrs, '<null>');
    END IF;

    SELECT count(*)
    INTO quick_start_count
    FROM public.requirement_template_nodes n
    JOIN public.requirement_template_phases p ON p.id = n.template_phase_id
    WHERE p.template_id = '70000000-0000-0000-0000-000000000002'::uuid
      AND n.node_code = 'start_1';

    IF quick_start_count <> 0 THEN
        RAISE EXCEPTION 'quick-demand template must remain untouched, got % start_1 nodes', quick_start_count;
    END IF;
END
$assert$;
SQL
    echo "PASS: $db has valid start_1, preserved P1/P2/P3, and idempotent repeat"
done

# Verify existing_start kept its custom start_1 and existing instantiated requirement intact.
psql_db existing_start <<'SQL'
DO $assert$
DECLARE
    start_count integer;
    custom_title text;
    req_nodes text;
BEGIN
    SELECT count(*), min(n.title)
    INTO start_count, custom_title
    FROM public.requirement_template_nodes n
    WHERE n.template_phase_id = '71000000-0000-0000-0000-000000000001'::uuid
      AND n.node_code = 'start_1'
      AND n.deleted_at IS NULL;

    IF start_count <> 1 OR custom_title IS DISTINCT FROM '已有自定义新建' THEN
        RAISE EXCEPTION 'existing start_1 was altered or duplicated: count=%, title=%', start_count, custom_title;
    END IF;

    SELECT string_agg(node_code || ':' || status, ',' ORDER BY sort_order)
    INTO req_nodes
    FROM public.requirement_nodes
    WHERE requirement_id = '81000000-0000-0000-0000-000000000001'::uuid
      AND deleted_at IS NULL;

    IF req_nodes IS DISTINCT FROM 'P1:pending' THEN
        RAISE EXCEPTION 'existing instantiated requirement nodes were mutated: %', COALESCE(req_nodes, '<null>');
    END IF;
END
$assert$;
SQL
echo "PASS: existing_start preserved pre-existing start_1 and instantiated requirement"

# Verify custom_default was not touched (neither custom default template nor non-default prd-rnd).
psql_db custom_default <<'SQL'
DO $assert$
DECLARE
    custom_nodes text;
    prd_start_count integer;
BEGIN
    SELECT string_agg(node_code || ':' || sort_order::text, ',' ORDER BY sort_order)
    INTO custom_nodes
    FROM public.requirement_template_nodes
    WHERE template_phase_id = '71000000-0000-0000-0000-000000000901'::uuid
      AND deleted_at IS NULL;

    IF custom_nodes IS DISTINCT FROM 'C1:1' THEN
        RAISE EXCEPTION 'custom default template was mutated: %', COALESCE(custom_nodes, '<null>');
    END IF;

    SELECT count(*)
    INTO prd_start_count
    FROM public.requirement_template_nodes
    WHERE template_phase_id = '71000000-0000-0000-0000-000000000001'::uuid
      AND node_code = 'start_1';

    IF prd_start_count <> 0 THEN
        RAISE EXCEPTION 'non-default prd-rnd should remain untouched when user switched default template';
    END IF;
END
$assert$;
SQL
echo "PASS: custom_default kept user custom default template untouched"
