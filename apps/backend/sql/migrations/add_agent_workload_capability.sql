-- REQ-6943 V2 batch 1: route catalog only; no independent AGENT_* grants or business DDL.
BEGIN;
WITH updated AS (
 UPDATE public.permission_items SET name='Agent 统一工作量查询',api_path='/api/agent/workload:query',http_method='POST',resource_type='WORKLOAD',operation_type='READ',description='WI/MIS权限内聚合与下钻，复用查询权限',deleted_at=NULL,updated_at=now()
 WHERE item_key='AGENT_WORKLOAD_QUERY' RETURNING item_key
)
INSERT INTO public.permission_items(item_key,name,api_path,http_method,resource_type,operation_type,description)
SELECT 'AGENT_WORKLOAD_QUERY','Agent 统一工作量查询','/api/agent/workload:query','POST','WORKLOAD','READ','WI/MIS权限内聚合与下钻，复用查询权限'
WHERE NOT EXISTS(SELECT 1 FROM updated);
COMMIT;
