-- REQ-6943 V2 document save: catalog only, no business DDL or grants.
BEGIN;
WITH desired(item_key,name,api_path,http_method,resource_type,operation_type,description) AS (VALUES
('AGENT_WORK_ITEM_ARTIFACT_CREATE_TEXT','Agent work_item document create_text','/api/agent/work-items/*/artifacts','POST','WORK_ITEM','WRITE','复用原生归属权限、版本控制与事务审计'),
('AGENT_WORK_ITEM_ARTIFACT_CREATE_LINK','Agent work_item document create_link','/api/agent/work-items/*/artifacts/links','POST','WORK_ITEM','WRITE','复用原生归属权限、版本控制与事务审计'),
('AGENT_WORK_ITEM_ARTIFACT_UPDATE','Agent work_item document update','/api/agent/work-items/*/artifacts/*','PATCH','WORK_ITEM','WRITE','复用原生归属权限、版本控制与事务审计'),
('AGENT_WORK_ITEM_ARTIFACT_FINALIZE','Agent work_item document finalize','/api/agent/work-items/*/artifacts/*/finalization','POST','WORK_ITEM','WRITE','复用原生归属权限、版本控制与事务审计'),
('AGENT_MISSION_ARTIFACT_CREATE_TEXT','Agent mission document create_text','/api/agent/missions/*/artifacts','POST','MISSION','WRITE','复用原生归属权限、版本控制与事务审计'),
('AGENT_MISSION_ARTIFACT_CREATE_LINK','Agent mission document create_link','/api/agent/missions/*/artifacts/links','POST','MISSION','WRITE','复用原生归属权限、版本控制与事务审计'),
('AGENT_MISSION_ARTIFACT_UPDATE','Agent mission document update','/api/agent/missions/*/artifacts/*','PATCH','MISSION','WRITE','复用原生归属权限、版本控制与事务审计'),
('AGENT_MISSION_ARTIFACT_FINALIZE','Agent mission document finalize','/api/agent/missions/*/artifacts/*/finalization','POST','MISSION','WRITE','复用原生归属权限、版本控制与事务审计'),
('AGENT_BUG_ARTIFACT_CREATE_LINK','Agent bug document create_link','/api/agent/bugs/*/documents/links','POST','BUG','WRITE','复用原生归属权限、版本控制与事务审计')
),updated AS (
 UPDATE public.permission_items p SET name=d.name,api_path=d.api_path,http_method=d.http_method,resource_type=d.resource_type,operation_type=d.operation_type,description=d.description,deleted_at=NULL,updated_at=now()
 FROM desired d WHERE p.item_key=d.item_key RETURNING p.item_key
)
INSERT INTO public.permission_items(item_key,name,api_path,http_method,resource_type,operation_type,description)
SELECT d.* FROM desired d WHERE NOT EXISTS(SELECT 1 FROM updated u WHERE u.item_key=d.item_key);
INSERT INTO public.audit_rules(method,path_pattern,enabled,resource_type,action_type,description,priority,field_extractors,display_fields,prev_state_config) VALUES
('POST','/api/agent/work-items/:ownerId/artifacts',true,'WORK_ITEM','AGENT_WORK_ITEM_ARTIFACT_CREATE_TEXT','Agent document create_text',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/work-items/:ownerId/artifacts/links',true,'WORK_ITEM','AGENT_WORK_ITEM_ARTIFACT_CREATE_LINK','Agent document create_link',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('PATCH','/api/agent/work-items/:ownerId/artifacts/:artifactId',true,'WORK_ITEM','AGENT_WORK_ITEM_ARTIFACT_UPDATE','Agent document update',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/work-items/:ownerId/artifacts/:artifactId/finalization',true,'WORK_ITEM','AGENT_WORK_ITEM_ARTIFACT_FINALIZE','Agent document finalize',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/missions/:ownerId/artifacts',true,'MISSION','AGENT_MISSION_ARTIFACT_CREATE_TEXT','Agent document create_text',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/missions/:ownerId/artifacts/links',true,'MISSION','AGENT_MISSION_ARTIFACT_CREATE_LINK','Agent document create_link',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('PATCH','/api/agent/missions/:ownerId/artifacts/:artifactId',true,'MISSION','AGENT_MISSION_ARTIFACT_UPDATE','Agent document update',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/missions/:ownerId/artifacts/:artifactId/finalization',true,'MISSION','AGENT_MISSION_ARTIFACT_FINALIZE','Agent document finalize',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb),
('POST','/api/agent/bugs/:ownerId/documents/links',true,'BUG','AGENT_BUG_ARTIFACT_CREATE_LINK','Agent document create_link',120,'[]'::jsonb,'[]'::jsonb,'{}'::jsonb)
ON CONFLICT(method,path_pattern) DO UPDATE SET enabled=true,resource_type=EXCLUDED.resource_type,action_type=EXCLUDED.action_type,description=EXCLUDED.description,updated_at=now();
COMMIT;
