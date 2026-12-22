-- Required before the new Agent MCP readiness check can pass. No Web permission grants are added.
-- Narrowed from configure_agent_mcp_permissions_and_audit.sql at 203cdc4ede.
BEGIN;
SET LOCAL lock_timeout = '5s';

WITH desired_permissions
    (item_key, name, api_path, http_method, resource_type, operation_type, description) AS (
VALUES
    ('AGENT_MISSION_RESULT', 'Agent 保存验收结果', '/api/agent/missions/*/acceptance/result', 'POST', 'MISSION', 'WRITE', '复用验收结果权限及领域版本幂等规则'),
    ('AGENT_MISSION_ACTION', 'Agent 执行验收任务动作', '/api/agent/missions/*/acceptance/actions', 'POST', 'MISSION', 'WRITE', '复用 Mission 动作权限及原因和当前人员校验'),
    ('AGENT_MISSION_GET', 'Agent 读取任务管理详情', '/api/agent/missions/*', 'GET', 'MISSION', 'READ', '复用 Mission 当前权限及验收版本能力，不读取候选或抽选诊断')
), restored_permissions AS (
    UPDATE public.permission_items pi
    SET item_key = desired.item_key,
        name = desired.name,
        api_path = desired.api_path,
        http_method = desired.http_method,
        resource_type = desired.resource_type,
        operation_type = desired.operation_type,
        description = desired.description,
        deleted_at = NULL,
        updated_at = now()
    FROM desired_permissions desired
    WHERE pi.item_key = desired.item_key
       OR (pi.api_path = desired.api_path AND pi.http_method = desired.http_method)
    RETURNING pi.id
)
INSERT INTO public.permission_items
    (item_key, name, api_path, http_method, resource_type, operation_type, description)
SELECT desired.item_key, desired.name, desired.api_path, desired.http_method,
       desired.resource_type, desired.operation_type, desired.description
FROM desired_permissions desired
WHERE NOT EXISTS (
    SELECT 1 FROM public.permission_items pi
    WHERE pi.item_key = desired.item_key
       OR (pi.api_path = desired.api_path AND pi.http_method = desired.http_method)
);

-- Agent routes reuse Web permissions; remove only these three independent grants.
UPDATE public.permission_group_items pgi SET deleted_at=now(),updated_at=now()
WHERE pgi.deleted_at IS NULL AND pgi.permission_item_id IN (
 SELECT id FROM public.permission_items WHERE item_key IN ('AGENT_MISSION_RESULT','AGENT_MISSION_ACTION','AGENT_MISSION_GET')
);

INSERT INTO public.audit_rules
 (method,path_pattern,enabled,resource_type,action_type,description,priority,field_extractors,display_fields,prev_state_config)
VALUES
 ('POST', '/api/agent/missions/:id/acceptance/result', true, 'MISSION', 'AGENT_MISSION_RESULT', 'Agent 保存产品验收结果', 120, '[]'::jsonb, '[]'::jsonb, '{}'::jsonb),
 ('POST', '/api/agent/missions/:id/acceptance/actions', true, 'MISSION', 'AGENT_MISSION_ACTION', 'Agent 执行产品验收任务动作', 120, '[]'::jsonb, '[]'::jsonb, '{}'::jsonb)
ON CONFLICT (method, path_pattern) DO UPDATE SET
    enabled = EXCLUDED.enabled,
    resource_type = EXCLUDED.resource_type,
    action_type = EXCLUDED.action_type,
    description = EXCLUDED.description,
    priority = EXCLUDED.priority,
    field_extractors = EXCLUDED.field_extractors,
    display_fields = EXCLUDED.display_fields,
    prev_state_config = EXCLUDED.prev_state_config,
    updated_at = now();


COMMIT;
