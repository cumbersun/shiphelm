-- Repair catalog drift against existing runtime routes only.
-- These AGENT_* rows are route metadata, never independent permission grants.
BEGIN;
WITH desired(item_key, name, api_path, http_method, resource_type, operation_type, description) AS (
    VALUES
    ('AGENT_ARTIFACT_UPLOAD_COMPLETE', 'Agent 完成产物上传', '/api/agent/artifact-uploads/*:complete', 'POST', 'ARTIFACT', 'WRITE', '确认直传完成并登记产物，复用既有产物上传权限'),
    ('AGENT_IMAGE_UPLOAD', 'Agent 上传图片', '/api/agent/images:upload', 'POST', 'IMAGE', 'WRITE', '上传富文本图片，复用既有项目物料上传权限，不独立授权')
), updated AS (
    UPDATE public.permission_items pi
    SET name = d.name, api_path = d.api_path, http_method = d.http_method,
        resource_type = d.resource_type, operation_type = d.operation_type,
        description = d.description, deleted_at = NULL, updated_at = now()
    FROM desired d WHERE pi.item_key = d.item_key
    RETURNING pi.item_key
)
INSERT INTO public.permission_items
    (item_key, name, api_path, http_method, resource_type, operation_type, description)
SELECT d.* FROM desired d
WHERE NOT EXISTS (SELECT 1 FROM updated u WHERE u.item_key = d.item_key);
-- Complete audit metadata expected by readiness for existing project/chat APIs.
INSERT INTO public.audit_rules
    (method, path_pattern, enabled, resource_type, action_type, description, priority, field_extractors, display_fields, prev_state_config)
VALUES
    ('GET', '/api/agent/projects/:id', true, 'PROJECT', 'AGENT_PROJECT_GET',
     'Agent MCP 读取项目详情', 120, '[]'::jsonb,
     '[{"key":"mcpTool","label":"Agent 工具","type":"text"},{"key":"executionStatus","label":"执行状态","type":"text"},{"key":"resultSummary","label":"结果摘要","type":"text"},{"key":"changeRecords","label":"变更字段","type":"list"}]'::jsonb, '{}'::jsonb),
    ('GET', '/api/agent/lark-chats', true, 'LARK_CHAT', 'AGENT_LARK_CHAT_GET',
     'Agent MCP 读取协作群绑定', 120, '[]'::jsonb,
     '[{"key":"mcpTool","label":"Agent 工具","type":"text"},{"key":"executionStatus","label":"执行状态","type":"text"},{"key":"resultSummary","label":"结果摘要","type":"text"},{"key":"changeRecords","label":"变更字段","type":"list"}]'::jsonb, '{}'::jsonb),
    ('POST', '/api/agent/lark-chats', true, 'LARK_CHAT', 'AGENT_LARK_CHAT_SAVE',
     'Agent MCP 维护协作群绑定', 120, '[]'::jsonb,
     '[{"key":"mcpTool","label":"Agent 工具","type":"text"},{"key":"executionStatus","label":"执行状态","type":"text"},{"key":"resultSummary","label":"结果摘要","type":"text"},{"key":"changeRecords","label":"变更字段","type":"list"}]'::jsonb, '{}'::jsonb)
ON CONFLICT (method, path_pattern) DO UPDATE SET
    enabled = EXCLUDED.enabled, resource_type = EXCLUDED.resource_type,
    action_type = EXCLUDED.action_type, description = EXCLUDED.description,
    priority = EXCLUDED.priority, field_extractors = EXCLUDED.field_extractors,
    display_fields = EXCLUDED.display_fields, prev_state_config = EXCLUDED.prev_state_config,
    updated_at = now();
COMMIT;
