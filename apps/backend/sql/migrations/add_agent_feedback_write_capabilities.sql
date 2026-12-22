-- REQ-6943 feedback_write: route/audit catalog only; no grants or business DDL.
BEGIN;
WITH desired(item_key,name,api_path,http_method,resource_type,operation_type,description) AS (VALUES
('AGENT_FEEDBACK_CREATE','Agent AGENT_FEEDBACK_CREATE','/api/agent/feedbacks','POST','FEEDBACK','WRITE','复用正式服务、权限和事务'),
('AGENT_FEEDBACK_SAVE','Agent AGENT_FEEDBACK_SAVE','/api/agent/feedbacks/*/draft','PATCH','FEEDBACK','WRITE','复用正式服务、权限和事务'),
('AGENT_FEEDBACK_ACT','Agent AGENT_FEEDBACK_ACT','/api/agent/feedbacks/*/actions','POST','FEEDBACK','WRITE','复用正式服务、权限和事务'),
('AGENT_FEEDBACK_LINK','Agent AGENT_FEEDBACK_LINK','/api/agent/feedbacks/*/links','POST','FEEDBACK','WRITE','复用正式服务、权限和事务'),
('AGENT_FEEDBACK_UNLINK','Agent AGENT_FEEDBACK_UNLINK','/api/agent/feedbacks/*/links/*','DELETE','FEEDBACK','WRITE','复用正式服务、权限和事务'),
('AGENT_FEEDBACK_CREATE_BUG','Agent AGENT_FEEDBACK_CREATE_BUG','/api/agent/feedbacks/*/bugs','POST','FEEDBACK','WRITE','复用正式服务、权限和事务'),
('AGENT_FEEDBACK_CREATE_REQUIREMENT','Agent AGENT_FEEDBACK_CREATE_REQUIREMENT','/api/agent/feedbacks/*/requirements','POST','FEEDBACK','WRITE','复用正式服务、权限和事务')
),updated AS (
 UPDATE public.permission_items p SET name=d.name,api_path=d.api_path,http_method=d.http_method,resource_type=d.resource_type,operation_type=d.operation_type,description=d.description,deleted_at=NULL,updated_at=now()
 FROM desired d WHERE p.item_key=d.item_key RETURNING p.item_key
)
INSERT INTO public.permission_items(item_key,name,api_path,http_method,resource_type,operation_type,description)
SELECT d.* FROM desired d WHERE NOT EXISTS(SELECT 1 FROM updated u WHERE u.item_key=d.item_key);
INSERT INTO public.audit_rules(method,path_pattern,enabled,resource_type,action_type,description,priority,field_extractors,display_fields,prev_state_config) VALUES
('POST','/api/agent/feedbacks',true,'FEEDBACK','AGENT_FEEDBACK_CREATE','Agent AGENT_FEEDBACK_CREATE',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('PATCH','/api/agent/feedbacks/:id/draft',true,'FEEDBACK','AGENT_FEEDBACK_SAVE','Agent AGENT_FEEDBACK_SAVE',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/feedbacks/:id/actions',true,'FEEDBACK','AGENT_FEEDBACK_ACT','Agent AGENT_FEEDBACK_ACT',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/feedbacks/:id/links',true,'FEEDBACK','AGENT_FEEDBACK_LINK','Agent AGENT_FEEDBACK_LINK',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('DELETE','/api/agent/feedbacks/:id/links/:linkId',true,'FEEDBACK','AGENT_FEEDBACK_UNLINK','Agent AGENT_FEEDBACK_UNLINK',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/feedbacks/:id/bugs',true,'FEEDBACK','AGENT_FEEDBACK_CREATE_BUG','Agent AGENT_FEEDBACK_CREATE_BUG',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/feedbacks/:id/requirements',true,'FEEDBACK','AGENT_FEEDBACK_CREATE_REQUIREMENT','Agent AGENT_FEEDBACK_CREATE_REQUIREMENT',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb)
ON CONFLICT(method,path_pattern) DO UPDATE SET enabled=true,resource_type=EXCLUDED.resource_type,action_type=EXCLUDED.action_type,description=EXCLUDED.description,updated_at=now();
COMMIT;
