-- REQ-6943 V2: typed upload routes and atomic completion audit catalog. No grants or business DDL.
BEGIN;
WITH desired(item_key,name,api_path,http_method,resource_type,operation_type,description) AS (VALUES
('AGENT_MISSION_UPLOAD_PREPARE','Agent mission 文档prepare','/api/agent/missions/*/artifact-uploads:prepare','POST','MISSION','WRITE','复用原生文档上传权限与固化归属'),
('AGENT_MISSION_UPLOAD_COMPLETE','Agent mission 文档complete','/api/agent/missions/*/artifact-uploads/*:complete','POST','MISSION','WRITE','复用原生文档上传权限与固化归属'),
('AGENT_BUG_UPLOAD_PREPARE','Agent bug 文档prepare','/api/agent/bugs/*/artifact-uploads:prepare','POST','BUG','WRITE','复用原生文档上传权限与固化归属'),
('AGENT_BUG_UPLOAD_COMPLETE','Agent bug 文档complete','/api/agent/bugs/*/artifact-uploads/*:complete','POST','BUG','WRITE','复用原生文档上传权限与固化归属'),
('AGENT_PROJECT_UPLOAD_PREPARE','Agent project 文档prepare','/api/agent/projects/*/artifact-uploads:prepare','POST','PROJECT','WRITE','复用原生文档上传权限与固化归属'),
('AGENT_PROJECT_UPLOAD_COMPLETE','Agent project 文档complete','/api/agent/projects/*/artifact-uploads/*:complete','POST','PROJECT','WRITE','复用原生文档上传权限与固化归属')
),updated AS (
 UPDATE public.permission_items p SET name=d.name,api_path=d.api_path,http_method=d.http_method,resource_type=d.resource_type,operation_type=d.operation_type,description=d.description,deleted_at=NULL,updated_at=now()
 FROM desired d WHERE p.item_key=d.item_key RETURNING p.item_key
)
INSERT INTO public.permission_items(item_key,name,api_path,http_method,resource_type,operation_type,description)
SELECT d.* FROM desired d WHERE NOT EXISTS(SELECT 1 FROM updated u WHERE u.item_key=d.item_key);
INSERT INTO public.audit_rules(method,path_pattern,enabled,resource_type,action_type,description,priority,field_extractors,display_fields,prev_state_config) VALUES
('POST','/api/agent/missions/:ownerId/artifact-uploads/:uploadId:complete',true,'MISSION','AGENT_MISSION_DOCUMENT_UPLOAD','Agent mission 上传登记',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/bugs/:ownerId/artifact-uploads/:uploadId:complete',true,'BUG','AGENT_BUG_DOCUMENT_UPLOAD','Agent bug 上传登记',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/projects/:ownerId/artifact-uploads/:uploadId:complete',true,'PROJECT','AGENT_PROJECT_MATERIAL_UPLOAD','Agent project 上传登记',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb)
ON CONFLICT(method,path_pattern) DO UPDATE SET enabled=true,resource_type=EXCLUDED.resource_type,action_type=EXCLUDED.action_type,description=EXCLUDED.description,updated_at=now();
COMMIT;
