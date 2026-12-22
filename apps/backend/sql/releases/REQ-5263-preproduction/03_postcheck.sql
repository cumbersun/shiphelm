-- READ ONLY. Missing tables: expect zero rows.
SELECT name AS missing_table FROM unnest(ARRAY[
 'product_acceptance_runs',
 'product_acceptance_run_candidates',
 'product_acceptance_claims',
 'product_acceptance_snapshots',
 'product_acceptance_selections',
 'mission_acceptance_records',
 'product_acceptance_action_receipts'
]) AS name WHERE to_regclass('public.'||name) IS NULL;
-- No custom review triggers: expect zero rows (internal foreign-key triggers excluded).
SELECT c.relname,t.tgname FROM pg_trigger t JOIN pg_class c ON c.oid=t.tgrelid
 JOIN pg_namespace n ON n.oid=c.relnamespace WHERE NOT t.tgisinternal AND n.nspname='public'
 AND (c.relname LIKE 'product_acceptance_%' OR c.relname LIKE 'mission_acceptance_%') ORDER BY c.relname,t.tgname;
-- No custom review trigger functions: expect zero rows.
SELECT p.proname FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace
 WHERE n.nspname='public' AND p.proname LIKE 'product_acceptance_%' AND p.prorettype='trigger'::regtype;
SELECT table_name,column_name,data_type,column_default FROM information_schema.columns
 WHERE table_schema='public' AND ((table_name='missions' AND column_name IN ('task_type')))
 ORDER BY table_name,column_name;
SELECT count(*) AS invalid_missions FROM public.missions WHERE task_type NOT IN ('normal','acceptance');
-- Required Agent MCP metadata: expect three active catalog entries and two enabled audit rules.
SELECT item_key,api_path,http_method,deleted_at FROM public.permission_items
 WHERE item_key IN ('AGENT_MISSION_RESULT','AGENT_MISSION_ACTION','AGENT_MISSION_GET') ORDER BY item_key;
SELECT action_type,method,path_pattern,enabled FROM public.audit_rules
 WHERE action_type IN ('AGENT_MISSION_RESULT','AGENT_MISSION_ACTION') ORDER BY action_type,method,path_pattern;

-- Stop the release check if the backend or MCP would report not ready.
DO $$
BEGIN
 IF EXISTS (
   SELECT 1 FROM (VALUES
     ('AGENT_MISSION_RESULT','/api/agent/missions/*/acceptance/result','POST'),
     ('AGENT_MISSION_ACTION','/api/agent/missions/*/acceptance/actions','POST'),
     ('AGENT_MISSION_GET','/api/agent/missions/*','GET')
   ) AS expected(item_key,api_path,http_method)
   WHERE (SELECT count(*) FROM public.permission_items p
          WHERE p.deleted_at IS NULL AND p.item_key=expected.item_key
            AND p.api_path=expected.api_path AND p.http_method=expected.http_method) <> 1
 ) OR EXISTS (
   SELECT 1 FROM (VALUES
     ('AGENT_MISSION_RESULT','/api/agent/missions/:id/acceptance/result'),
     ('AGENT_MISSION_ACTION','/api/agent/missions/:id/acceptance/actions')
   ) AS expected(action_type,path_pattern)
   WHERE NOT (SELECT count(*) = 1
                  AND count(*) FILTER (WHERE a.method='POST' AND a.path_pattern=expected.path_pattern) = 1
              FROM public.audit_rules a WHERE a.enabled AND a.action_type=expected.action_type)
 ) OR EXISTS (
   SELECT 1 FROM public.permission_group_items g
   JOIN public.permission_items p ON p.id=g.permission_item_id
   WHERE g.deleted_at IS NULL AND p.deleted_at IS NULL
     AND p.item_key IN ('AGENT_MISSION_RESULT','AGENT_MISSION_ACTION','AGENT_MISSION_GET')
 ) THEN
   RAISE EXCEPTION 'REQ-5263 Agent MCP metadata is incomplete or has independent grants. Apply 02_agent_permissions_and_audit.sql, check for extra enabled audit rules with the same action type, and verify readiness.';
 END IF;
END $$;

-- Retired tables: expect zero rows after seven-table upgrade.
SELECT name AS retired_table FROM unnest(ARRAY['product_acceptance_rejected_objects','product_acceptance_management_receipts','product_acceptance_assignment_overrides','mission_acceptance_result_history','product_acceptance_alert_deliveries','product_acceptance_alert_states','product_acceptance_deliveries']) name WHERE to_regclass('public.'||name) IS NOT NULL;
SELECT receipt_scope,count(*) FROM public.product_acceptance_action_receipts GROUP BY receipt_scope ORDER BY receipt_scope;
SELECT response->>'kind' AS kind,response->>'state' AS state,count(*) FROM public.product_acceptance_action_receipts WHERE receipt_scope='notification' GROUP BY 1,2 ORDER BY 1,2;

-- Retired review-only columns. Current code does not need these columns.
-- Fresh installation / completed optional cleanup: expect zero rows.
SELECT column_name FROM information_schema.columns
 WHERE table_schema='public' AND table_name='work_item_acceptance_reports'
 AND column_name IN ('last_submitted_version','last_submitted_bug_ids') ORDER BY column_name;

-- Optional legacy task-version cleanup: absent on fresh installations.
SELECT table_name,column_name FROM information_schema.columns
 WHERE table_schema='public' AND table_name='missions' AND column_name='mission_version';
