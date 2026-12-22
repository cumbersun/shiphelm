-- DEPRECATED: psql reference only. For Archery use archery/README.md; do not submit this file to Archery.
\set ON_ERROR_STOP on
BEGIN ISOLATION LEVEL REPEATABLE READ;
\ir plan.sql
SELECT action,reason,count(*) FROM legacy_plan GROUP BY action,reason ORDER BY action,reason;
SELECT view_id,view_name,owner_id,old_visibility,target_visibility,action,reason,folder_name
FROM legacy_plan ORDER BY space_id,view_name,view_id;
-- Local CSV, contains ACL snapshots. Keep private. Edit ONLY approved/approve_public.
\copy (SELECT * FROM legacy_plan ORDER BY view_id) TO 'reviewed-plan.csv' WITH (FORMAT csv,HEADER true)
ROLLBACK;
