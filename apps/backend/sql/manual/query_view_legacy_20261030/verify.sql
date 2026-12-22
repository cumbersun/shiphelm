-- DEPRECATED: psql reference only. For Archery use archery/README.md; do not submit this file to Archery.
\set ON_ERROR_STOP on
\if :{?batch_id}
\else
\echo 'ERROR: pass -v batch_id=<batch UUID>'
\quit 3
\endif
BEGIN READ ONLY;
-- After migration, counts should match; ACLs, queries and source settings must be unchanged.
SELECT b.batch_id,b.cutoff,b.created_at,b.rolled_back_at,count(a.view_id) AS migrated_views
FROM query_view_migration.batches b LEFT JOIN query_view_migration.views a USING(batch_id)
WHERE b.batch_id=:'batch_id'::uuid GROUP BY b.batch_id;
SELECT a.view_id, v.name, v.created_by AS owner_id, v.scope,v.visibility,s.folder_id,
 a.before_snapshot->'view'->>'visibility' AS old_visibility,
 a.before_snapshot->'members'=a.after_snapshot->'members' AS member_grants_preserved,
 a.before_snapshot->'spaces'=a.after_snapshot->'spaces' AS visible_spaces_preserved,
 a.before_snapshot->'quickFilters'=a.after_snapshot->'quickFilters' AS quick_filters_preserved,
 ((a.before_snapshot->'view')-'visibility'-'updated_at')=((a.after_snapshot->'view')-'visibility'-'updated_at') AS query_and_owner_preserved,
 COALESCE(a.before_snapshot->'settings'->'settings','{}'::jsonb)-'folderId' = COALESCE(a.after_snapshot->'settings'->'settings','{}'::jsonb)-'folderId' AS settings_and_sources_preserved
FROM query_view_migration.views a JOIN public.query_views v ON v.id=a.view_id
LEFT JOIN public.query_view_settings s ON s.view_id=v.id WHERE a.batch_id=:'batch_id'::uuid ORDER BY a.view_id;
COMMIT;
