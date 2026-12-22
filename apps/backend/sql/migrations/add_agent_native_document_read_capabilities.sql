-- REQ-6943 typed native document read catalog; no grants or schema changes.
BEGIN;
WITH desired(item_key,name,api_path,http_method,resource_type,operation_type,description) AS (VALUES
('AGENT_BUG_DOCUMENT_GET','Agent Bug document read','/api/agent/bugs/*/documents/*','GET','BUG','READ','复用归属权限读取原生文档'),
('AGENT_PROJECT_DOCUMENT_GET','Agent project material read','/api/agent/projects/*/materials/*','GET','PROJECT','READ','复用归属权限读取原生文件')
),updated AS (
 UPDATE public.permission_items p SET name=d.name,api_path=d.api_path,http_method=d.http_method,resource_type=d.resource_type,operation_type=d.operation_type,description=d.description,deleted_at=NULL,updated_at=now()
 FROM desired d WHERE p.item_key=d.item_key RETURNING p.item_key
)
INSERT INTO public.permission_items(item_key,name,api_path,http_method,resource_type,operation_type,description)
SELECT d.* FROM desired d WHERE NOT EXISTS(SELECT 1 FROM updated u WHERE u.item_key=d.item_key);
COMMIT;
