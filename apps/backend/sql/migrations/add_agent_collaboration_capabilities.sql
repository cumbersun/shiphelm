-- REQ-6943 collaboration: route/audit catalog only; no grants or business DDL.
BEGIN;
WITH desired(item_key,name,api_path,http_method,resource_type,operation_type,description) AS (VALUES
('AGENT_TOPIC_ROOMS_LIST','Agent AGENT_TOPIC_ROOMS_LIST','/api/agent/topic/rooms','GET','TOPIC','READ','复用正式服务、权限和事务'),
('AGENT_TOPIC_TOPICS_LIST','Agent AGENT_TOPIC_TOPICS_LIST','/api/agent/topic/rooms/*/topics','GET','TOPIC','READ','复用正式服务、权限和事务'),
('AGENT_TOPIC_MESSAGES_LIST','Agent AGENT_TOPIC_MESSAGES_LIST','/api/agent/topic/topics/*/messages','GET','TOPIC','READ','复用正式服务、权限和事务'),
('AGENT_TOPIC_DOCUMENTS_LIST','Agent AGENT_TOPIC_DOCUMENTS_LIST','/api/agent/topic/topics/*/documents','GET','TOPIC','READ','复用正式服务、权限和事务'),
('AGENT_TOPIC_ARTIFACTS_LIST','Agent AGENT_TOPIC_ARTIFACTS_LIST','/api/agent/topic/topics/*/artifacts','GET','TOPIC','READ','复用正式服务、权限和事务'),
('AGENT_TOPIC_TOPICS_GET','Agent AGENT_TOPIC_TOPICS_GET','/api/agent/topic/topics/*','GET','TOPIC','READ','复用正式服务、权限和事务'),
('AGENT_TOPIC_DOCUMENTS_GET','Agent AGENT_TOPIC_DOCUMENTS_GET','/api/agent/topic/documents/*','GET','TOPIC','READ','复用正式服务、权限和事务'),
('AGENT_TOPIC_ARTIFACTS_GET','Agent AGENT_TOPIC_ARTIFACTS_GET','/api/agent/topic/artifacts/*','GET','TOPIC','READ','复用正式服务、权限和事务'),
('AGENT_TOPIC_CREATE','Agent AGENT_TOPIC_CREATE','/api/agent/topic/rooms/*/topics','POST','TOPIC','WRITE','复用正式服务、权限和事务'),
('AGENT_TOPIC_UPDATE','Agent AGENT_TOPIC_UPDATE','/api/agent/topic/topics/*','PATCH','TOPIC','WRITE','复用正式服务、权限和事务'),
('AGENT_TOPIC_DOCUMENT_CREATE','Agent AGENT_TOPIC_DOCUMENT_CREATE','/api/agent/topic/topics/*/documents','POST','TOPIC','WRITE','复用正式服务、权限和事务'),
('AGENT_TOPIC_DOCUMENT_UPDATE','Agent AGENT_TOPIC_DOCUMENT_UPDATE','/api/agent/topic/documents/*','PATCH','TOPIC','WRITE','复用正式服务、权限和事务'),
('AGENT_TOPIC_DISCUSSION','Agent AGENT_TOPIC_DISCUSSION','/api/agent/topic/topics/*/discussions','POST','TOPIC','WRITE','复用正式服务、权限和事务'),
('AGENT_KNOWLEDGE_MATERIAL_PREVIEW','Agent AGENT_KNOWLEDGE_MATERIAL_PREVIEW','/api/agent/knowledge/materials:preview','POST','KNOWLEDGE','READ','复用正式服务、权限和事务'),
('AGENT_KNOWLEDGE_MATERIAL_SAVE','Agent AGENT_KNOWLEDGE_MATERIAL_SAVE','/api/agent/knowledge/wikis/*/materials','POST','KNOWLEDGE','WRITE','复用正式服务、权限和事务')
),updated AS (
 UPDATE public.permission_items p SET name=d.name,api_path=d.api_path,http_method=d.http_method,resource_type=d.resource_type,operation_type=d.operation_type,description=d.description,deleted_at=NULL,updated_at=now()
 FROM desired d WHERE p.item_key=d.item_key RETURNING p.item_key
)
INSERT INTO public.permission_items(item_key,name,api_path,http_method,resource_type,operation_type,description)
SELECT d.* FROM desired d WHERE NOT EXISTS(SELECT 1 FROM updated u WHERE u.item_key=d.item_key);
INSERT INTO public.audit_rules(method,path_pattern,enabled,resource_type,action_type,description,priority,field_extractors,display_fields,prev_state_config) VALUES
('POST','/api/agent/topic/rooms/:roomId/topics',true,'TOPIC','AGENT_TOPIC_CREATE','Agent AGENT_TOPIC_CREATE',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('PATCH','/api/agent/topic/topics/:topicId',true,'TOPIC','AGENT_TOPIC_UPDATE','Agent AGENT_TOPIC_UPDATE',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/topic/topics/:topicId/documents',true,'TOPIC','AGENT_TOPIC_DOCUMENT_CREATE','Agent AGENT_TOPIC_DOCUMENT_CREATE',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('PATCH','/api/agent/topic/documents/:id',true,'TOPIC','AGENT_TOPIC_DOCUMENT_UPDATE','Agent AGENT_TOPIC_DOCUMENT_UPDATE',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/topic/topics/:topicId/discussions',true,'TOPIC','AGENT_DISCUSSION_SAVE','Agent AGENT_DISCUSSION_SAVE',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/knowledge/wikis/:wikiId/materials',true,'KNOWLEDGE','AGENT_KNOWLEDGE_MATERIAL_SAVE','Agent AGENT_KNOWLEDGE_MATERIAL_SAVE',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb)
ON CONFLICT(method,path_pattern) DO UPDATE SET enabled=true,resource_type=EXCLUDED.resource_type,action_type=EXCLUDED.action_type,description=EXCLUDED.description,updated_at=now();
COMMIT;
