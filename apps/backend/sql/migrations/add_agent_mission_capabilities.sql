-- REQ-6943: Agent route/audit catalog only. Reuse platform permissions; never grant AGENT_* independently.
BEGIN;
WITH desired(item_key,name,api_path,http_method,resource_type,operation_type,description) AS (
 VALUES
 ('AGENT_MISSION_LIST','Agent 查询独立任务及统计','/api/agent/missions:search','POST','MISSION','READ','复用统一任务查询权限，统计不扩大可见范围'),
 ('AGENT_MISSION_GET','Agent 读取独立任务','/api/agent/missions/*','GET','MISSION','READ','复用任务详情权限'),
 ('AGENT_MISSION_CREATE','Agent 创建独立任务','/api/agent/missions','POST','MISSION','WRITE','复用人工任务创建权限'),
 ('AGENT_MISSION_UPDATE','Agent 更新独立任务','/api/agent/missions/*','PATCH','MISSION','WRITE','复用人工任务编辑权限'),
 ('AGENT_MISSION_DELETE','Agent 删除独立任务','/api/agent/missions/*','DELETE','MISSION','WRITE','复用人工任务删除权限')
), updated AS (
 UPDATE public.permission_items p SET name=d.name,api_path=d.api_path,http_method=d.http_method,resource_type=d.resource_type,operation_type=d.operation_type,description=d.description,deleted_at=NULL,updated_at=now()
 FROM desired d WHERE p.item_key=d.item_key RETURNING p.item_key
)
INSERT INTO public.permission_items(item_key,name,api_path,http_method,resource_type,operation_type,description)
SELECT d.* FROM desired d WHERE NOT EXISTS(SELECT 1 FROM updated u WHERE u.item_key=d.item_key);
INSERT INTO public.audit_rules(method,path_pattern,enabled,resource_type,action_type,description,priority,field_extractors,display_fields,prev_state_config)
VALUES
 ('POST','/api/agent/missions',true,'MISSION','AGENT_MISSION_CREATE','Agent 创建独立任务',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
 ('PATCH','/api/agent/missions/:id',true,'MISSION','AGENT_MISSION_UPDATE','Agent 修改独立任务',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
 ('DELETE','/api/agent/missions/:id',true,'MISSION','AGENT_MISSION_DELETE','Agent 删除独立任务',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb)
ON CONFLICT(method,path_pattern) DO UPDATE SET enabled=true,resource_type=EXCLUDED.resource_type,action_type=EXCLUDED.action_type,description=EXCLUDED.description,updated_at=now();
COMMIT;
