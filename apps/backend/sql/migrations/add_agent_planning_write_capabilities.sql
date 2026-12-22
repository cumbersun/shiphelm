-- REQ-6943 planning_write: route/audit catalog only; no grants or business DDL.
BEGIN;
WITH desired(item_key,name,api_path,http_method,resource_type,operation_type,description) AS (VALUES
('AGENT_ITERATION_PREVIEW','Agent AGENT_ITERATION_PREVIEW','/api/agent/iteration-calendars:preview','POST','ITERATION','READ','复用正式服务、权限和事务'),
('AGENT_ITERATION_CREATE','Agent AGENT_ITERATION_CREATE','/api/agent/iterations','POST','ITERATION','WRITE','复用正式服务、权限和事务'),
('AGENT_ITERATION_UPDATE','Agent AGENT_ITERATION_UPDATE','/api/agent/iterations/*','PATCH','ITERATION','WRITE','复用正式服务、权限和事务'),
('AGENT_ITERATION_BATCH','Agent AGENT_ITERATION_BATCH','/api/agent/iteration-calendars:batch','POST','ITERATION','WRITE','复用正式服务、权限和事务'),
('AGENT_NODE_ROLLBACK','Agent AGENT_NODE_ROLLBACK','/api/agent/requirements/*/nodes/*/rollback','POST','NODE','WRITE','复用正式服务、权限和事务'),
('AGENT_NODE_COMPLETE_OWN_PART','Agent AGENT_NODE_COMPLETE_OWN_PART','/api/agent/requirements/*/nodes/*/own-part','POST','NODE','WRITE','复用正式服务、权限和事务')
),updated AS (
 UPDATE public.permission_items p SET name=d.name,api_path=d.api_path,http_method=d.http_method,resource_type=d.resource_type,operation_type=d.operation_type,description=d.description,deleted_at=NULL,updated_at=now()
 FROM desired d WHERE p.item_key=d.item_key RETURNING p.item_key
)
INSERT INTO public.permission_items(item_key,name,api_path,http_method,resource_type,operation_type,description)
SELECT d.* FROM desired d WHERE NOT EXISTS(SELECT 1 FROM updated u WHERE u.item_key=d.item_key);
INSERT INTO public.audit_rules(method,path_pattern,enabled,resource_type,action_type,description,priority,field_extractors,display_fields,prev_state_config) VALUES
('POST','/api/agent/iterations',true,'ITERATION','AGENT_ITERATION_CREATE','Agent AGENT_ITERATION_CREATE',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('PATCH','/api/agent/iterations/:id',true,'ITERATION','AGENT_ITERATION_UPDATE','Agent AGENT_ITERATION_UPDATE',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/iteration-calendars:batch',true,'ITERATION','AGENT_ITERATION_BATCH','Agent AGENT_ITERATION_BATCH',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/requirements/:id/nodes/:nodeId/rollback',true,'NODE','AGENT_NODE_ROLLBACK','Agent AGENT_NODE_ROLLBACK',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/requirements/:id/nodes/:nodeId/own-part',true,'NODE','AGENT_NODE_COMPLETE_OWN_PART','Agent AGENT_NODE_COMPLETE_OWN_PART',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb)
ON CONFLICT(method,path_pattern) DO UPDATE SET enabled=true,resource_type=EXCLUDED.resource_type,action_type=EXCLUDED.action_type,description=EXCLUDED.description,updated_at=now();
COMMIT;
