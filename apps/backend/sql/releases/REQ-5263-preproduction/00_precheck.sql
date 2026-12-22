-- READ ONLY. Confirm target database before applying any mutation.
SELECT current_database() AS database_name,current_user AS database_user,version();
SELECT name,to_regclass('public.'||name) AS existing_table FROM unnest(ARRAY[
 'missions','mission_members','mission_business','work_items','requirement_nodes',
 'work_item_acceptance_reports','requirements','projects','spaces','business',
 'space_business','requirement_participants','users','roles',
 'resource_pool_profiles','resource_pool_businesses','resource_pool_business_owners','user_roles',
 'permission_items','permission_group_items','audit_rules'
]) AS name;
-- Main migration accepts only these task statuses; unexpected statuses must be reviewed first.
SELECT status,count(*) FROM public.missions GROUP BY status ORDER BY status;
SELECT table_name,column_name,data_type,column_default FROM information_schema.columns
 WHERE table_schema='public' AND ((table_name='missions' AND column_name IN ('task_type')))
 ORDER BY table_name,column_name;
-- Fresh installation: expect no existing review tables; if present, review upgrade scope first.
SELECT tablename FROM pg_tables WHERE schemaname='public'
 AND (tablename LIKE 'product_acceptance_%' OR tablename LIKE 'mission_acceptance_%') ORDER BY tablename;

-- Retired review-only columns. Current code does not need these columns.
-- Fresh installation / completed optional cleanup: expect zero rows.
SELECT column_name FROM information_schema.columns
 WHERE table_schema='public' AND table_name='work_item_acceptance_reports'
 AND column_name IN ('last_submitted_version','last_submitted_bug_ids') ORDER BY column_name;

-- Optional legacy task-version cleanup: absent on fresh installations.
SELECT table_name,column_name FROM information_schema.columns
 WHERE table_schema='public' AND table_name='missions' AND column_name='mission_version';
