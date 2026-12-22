-- REQ-6943 iteration_calendar_write: route/audit catalog only; no grants or business DDL.
BEGIN;
WITH desired(item_key,name,api_path,http_method,resource_type,operation_type,description) AS (VALUES
('AGENT_ITERATION_CALENDAR_UPDATE','Agent AGENT_ITERATION_CALENDAR_UPDATE','/api/agent/iteration-calendars/*','PATCH','ITERATION','WRITE','复用正式服务、权限和事务')
),updated AS (
 UPDATE public.permission_items p SET name=d.name,api_path=d.api_path,http_method=d.http_method,resource_type=d.resource_type,operation_type=d.operation_type,description=d.description,deleted_at=NULL,updated_at=now()
 FROM desired d WHERE p.item_key=d.item_key RETURNING p.item_key
)
INSERT INTO public.permission_items(item_key,name,api_path,http_method,resource_type,operation_type,description)
SELECT d.* FROM desired d WHERE NOT EXISTS(SELECT 1 FROM updated u WHERE u.item_key=d.item_key);
INSERT INTO public.audit_rules(method,path_pattern,enabled,resource_type,action_type,description,priority,field_extractors,display_fields,prev_state_config) VALUES
('PATCH','/api/agent/iteration-calendars/:id',true,'ITERATION','AGENT_ITERATION_CALENDAR_UPDATE','Agent AGENT_ITERATION_CALENDAR_UPDATE',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb)
ON CONFLICT(method,path_pattern) DO UPDATE SET enabled=true,resource_type=EXCLUDED.resource_type,action_type=EXCLUDED.action_type,description=EXCLUDED.description,updated_at=now();
COMMIT;
