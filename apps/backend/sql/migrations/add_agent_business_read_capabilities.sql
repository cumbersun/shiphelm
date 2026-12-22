-- REQ-6943 V2 batch 2 read adapters; no grants, no business DDL.
BEGIN;
WITH desired(item_key,name,api_path,http_method,resource_type,operation_type,description) AS (VALUES
 ('AGENT_FEEDBACK_GET','Agent 读取反馈单','/api/agent/feedbacks/*','GET','FEEDBACK','READ','复用反馈单详情权限和动态规则'),
 ('AGENT_FEEDBACK_LIST','Agent 查询反馈单','/api/agent/feedbacks:search','POST','FEEDBACK','READ','复用正式反馈查询空间和业务线权限'),
 ('AGENT_RELEASE_QUERY','Agent 查询发布看板','/api/agent/releases:query','POST','RELEASE','READ','复用发布看板授权范围与日历口径')
), updated AS (
 UPDATE public.permission_items p SET name=d.name,api_path=d.api_path,http_method=d.http_method,resource_type=d.resource_type,operation_type=d.operation_type,description=d.description,deleted_at=NULL,updated_at=now()
 FROM desired d WHERE p.item_key=d.item_key RETURNING p.item_key
)
INSERT INTO public.permission_items(item_key,name,api_path,http_method,resource_type,operation_type,description)
SELECT d.* FROM desired d WHERE NOT EXISTS(SELECT 1 FROM updated u WHERE u.item_key=d.item_key);
COMMIT;
