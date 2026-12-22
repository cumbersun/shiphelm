-- REQ-20008 page object actions: route/audit catalog only; no grants or business DDL.
BEGIN;
WITH desired(item_key,name,api_path,http_method,resource_type,operation_type,description) AS (VALUES
('AGENT_REQUIREMENT_DELETE','Agent 删除需求','/api/agent/requirements/*','DELETE','REQUIREMENT','DELETE','复用原生需求权限及对象检查'),
('AGENT_REQUIREMENT_SWITCH_TYPE','Agent 切换需求类型','/api/agent/requirements/*/type-switch','POST','REQUIREMENT','UPDATE','复用原生需求权限及对象检查'),
('AGENT_REQUIREMENT_SWITCH_PREVIEW','Agent 预览需求类型切换','/api/agent/requirements/*/type-switch/preview','GET','REQUIREMENT','READ','复用原生需求权限及对象检查'),
('AGENT_BUG_DELETE','Agent Bug删除','/api/agent/bugs/*','DELETE','BUG','DELETE','复用原生删除权限与版本检查'),
('AGENT_BUG_DELETE_PREVIEW','Agent Bug删除预览','/api/agent/bugs/*/delete-preview','GET','BUG','READ','复用原生删除权限与版本检查'),
('AGENT_PROJECT_DELETE','Agent 项目删除','/api/agent/projects/*','DELETE','PROJECT','DELETE','复用原生删除权限与版本检查'),
('AGENT_REQUIREMENT_DOCUMENT_REMOVE','Agent 需求文档移除','/api/agent/requirements/*/documents/*/remove','POST','DOCUMENT','DELETE','复用原生删除权限并校验归属和版本'),
('AGENT_REQUIREMENT_DOCUMENT_REMOVE_PREVIEW','Agent 需求文档移除预览','/api/agent/requirements/*/documents/*/remove-preview','GET','DOCUMENT','READ','复用原生删除权限并校验归属和版本'),
('AGENT_REQUIREMENT_ARTIFACT_REMOVE','Agent 需求产物移除','/api/agent/requirements/*/artifacts/*/remove','POST','ARTIFACT','DELETE','复用原生删除权限并校验归属和版本'),
('AGENT_REQUIREMENT_ARTIFACT_REMOVE_PREVIEW','Agent 需求产物移除预览','/api/agent/requirements/*/artifacts/*/remove-preview','GET','ARTIFACT','READ','复用原生删除权限并校验归属和版本'),
('AGENT_MISSION_ARTIFACT_REMOVE','Agent 独立任务产物移除','/api/agent/missions/*/artifacts/*/remove','POST','ARTIFACT','DELETE','复用原生删除权限并校验归属和版本'),
('AGENT_MISSION_ARTIFACT_REMOVE_PREVIEW','Agent 独立任务产物移除预览','/api/agent/missions/*/artifacts/*/remove-preview','GET','ARTIFACT','READ','复用原生删除权限并校验归属和版本'),
('AGENT_BUG_DOCUMENT_REMOVE','Agent 缺陷文档移除','/api/agent/bugs/*/documents/*/remove','POST','DOCUMENT','DELETE','复用原生删除权限并校验归属和版本'),
('AGENT_BUG_DOCUMENT_REMOVE_PREVIEW','Agent 缺陷文档移除预览','/api/agent/bugs/*/documents/*/remove-preview','GET','DOCUMENT','READ','复用原生删除权限并校验归属和版本'),
('AGENT_REQUIREMENT_ATTACHMENT_REMOVE','Agent 需求附件移除','/api/agent/requirements/*/attachments/*/remove','POST','ATTACHMENT','DELETE','复用原生删除权限并校验归属和版本'),
('AGENT_REQUIREMENT_ATTACHMENT_REMOVE_PREVIEW','Agent 需求附件移除预览','/api/agent/requirements/*/attachments/*/remove-preview','GET','ATTACHMENT','READ','复用原生删除权限并校验归属和版本'),
('AGENT_PROJECT_ATTACHMENT_REMOVE','Agent 项目附件移除','/api/agent/projects/*/attachments/*/remove','POST','ATTACHMENT','DELETE','复用原生删除权限并校验归属和版本'),
('AGENT_PROJECT_ATTACHMENT_REMOVE_PREVIEW','Agent 项目附件移除预览','/api/agent/projects/*/attachments/*/remove-preview','GET','ATTACHMENT','READ','复用原生删除权限并校验归属和版本'),
('AGENT_BUG_ATTACHMENT_REMOVE','Agent 缺陷附件移除','/api/agent/bugs/*/attachments/*/remove','POST','ATTACHMENT','DELETE','复用原生删除权限并校验归属和版本'),
('AGENT_BUG_ATTACHMENT_REMOVE_PREVIEW','Agent 缺陷附件移除预览','/api/agent/bugs/*/attachments/*/remove-preview','GET','ATTACHMENT','READ','复用原生删除权限并校验归属和版本'),
('AGENT_PROJECT_DELETE_PREVIEW','Agent 项目删除预览','/api/agent/projects/*/delete-preview','GET','PROJECT','READ','复用原生删除权限与版本检查'),
('AGENT_FEEDBACK_DELETE','Agent AGENT_FEEDBACK_DELETE','/api/agent/feedbacks/*/delete','POST','FEEDBACK','WRITE','复用正式服务、权限和事务'),
('AGENT_CASE_SET_MOVE','Agent case_set.move','/api/agent/case-sets/*/move','POST','CASE','WRITE','codrive.case_set.act (move) → CASE_EDIT'),
('AGENT_CASE_SET_DELETE','Agent case_set.delete','/api/agent/case-sets/*/delete','POST','CASE','WRITE','codrive.case_set.act (delete) → 原生删除权限')
),updated AS (
 UPDATE public.permission_items p SET name=d.name,api_path=d.api_path,http_method=d.http_method,resource_type=d.resource_type,operation_type=d.operation_type,description=d.description,deleted_at=NULL,updated_at=now()
 FROM desired d WHERE p.item_key=d.item_key RETURNING p.item_key
)
INSERT INTO public.permission_items(item_key,name,api_path,http_method,resource_type,operation_type,description)
SELECT d.* FROM desired d WHERE NOT EXISTS(SELECT 1 FROM updated u WHERE u.item_key=d.item_key);
INSERT INTO public.audit_rules(method,path_pattern,enabled,resource_type,action_type,description,priority,field_extractors,display_fields,prev_state_config) VALUES
('DELETE','/api/agent/requirements/:id',true,'REQUIREMENT','AGENT_REQUIREMENT_DELETE','Agent 删除需求',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/requirements/:id/type-switch',true,'REQUIREMENT','AGENT_REQUIREMENT_SWITCH_TYPE','Agent 切换需求类型',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('DELETE','/api/agent/bugs/:id',true,'BUG','AGENT_BUG_DELETE','Agent Bug删除',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/requirements/:ownerId/documents/:childId/remove',true,'DOCUMENT','AGENT_REQUIREMENT_DOCUMENT_REMOVE','Agent 需求文档移除',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/requirements/:ownerId/artifacts/:childId/remove',true,'ARTIFACT','AGENT_REQUIREMENT_ARTIFACT_REMOVE','Agent 需求产物移除',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/missions/:ownerId/artifacts/:childId/remove',true,'ARTIFACT','AGENT_MISSION_ARTIFACT_REMOVE','Agent 独立任务产物移除',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/bugs/:ownerId/documents/:childId/remove',true,'DOCUMENT','AGENT_BUG_DOCUMENT_REMOVE','Agent 缺陷文档移除',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/requirements/:ownerId/attachments/:childId/remove',true,'ATTACHMENT','AGENT_REQUIREMENT_ATTACHMENT_REMOVE','Agent 需求附件移除',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/projects/:ownerId/attachments/:childId/remove',true,'ATTACHMENT','AGENT_PROJECT_ATTACHMENT_REMOVE','Agent 项目附件移除',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/bugs/:ownerId/attachments/:childId/remove',true,'ATTACHMENT','AGENT_BUG_ATTACHMENT_REMOVE','Agent 缺陷附件移除',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('DELETE','/api/agent/projects/:id',true,'PROJECT','AGENT_PROJECT_DELETE','Agent 项目删除',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/feedbacks/:id/delete',true,'FEEDBACK','AGENT_FEEDBACK_DELETE','Agent AGENT_FEEDBACK_DELETE',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb)
ON CONFLICT(method,path_pattern) DO UPDATE SET enabled=true,resource_type=EXCLUDED.resource_type,action_type=EXCLUDED.action_type,description=EXCLUDED.description,updated_at=now();
COMMIT;
