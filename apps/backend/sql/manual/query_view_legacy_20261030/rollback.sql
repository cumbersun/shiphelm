-- DEPRECATED: psql reference only. For Archery use archery/README.md; do not submit this file to Archery.
\set ON_ERROR_STOP on
\if :{?batch_id}
\else
\echo 'ERROR: pass -v batch_id=<batch UUID>'
\quit 3
\endif
BEGIN;
SET LOCAL lock_timeout='5s';
SET LOCAL statement_timeout='120s';
SELECT pg_advisory_xact_lock(20261030,1);
LOCK TABLE public.query_views,public.query_view_settings,public.query_view_members,public.view_spaces,
 public.query_view_quick_filters,public.query_view_folders IN SHARE ROW EXCLUSIVE MODE;
CREATE TEMP TABLE run_parameters AS SELECT :'batch_id'::uuid AS batch_id;
-- Snapshot view only, no need to rebuild classification or depend on current business hierarchy.
CREATE TEMP VIEW legacy_view_snapshot AS
SELECT v.id, jsonb_build_object(
 'view', to_jsonb(v),
 'settings', (SELECT to_jsonb(s) FROM public.query_view_settings s WHERE s.view_id=v.id),
 'members', COALESCE((SELECT jsonb_agg(to_jsonb(m) ORDER BY m.id) FROM public.query_view_members m WHERE m.view_id=v.id),'[]'::jsonb),
 'spaces', COALESCE((SELECT jsonb_agg(to_jsonb(s) ORDER BY s.space_id) FROM public.view_spaces s WHERE s.view_id=v.id),'[]'::jsonb),
 'quickFilters', COALESCE((SELECT jsonb_agg(to_jsonb(q) ORDER BY q.id) FROM public.query_view_quick_filters q WHERE q.view_id=v.id),'[]'::jsonb)
) AS snapshot FROM public.query_views v;

DO $$ BEGIN
 IF NOT EXISTS(SELECT 1 FROM query_view_migration.batches b JOIN run_parameters x USING(batch_id) WHERE b.rolled_back_at IS NULL) THEN RAISE EXCEPTION 'batch missing or already rolled back'; END IF;
 IF EXISTS(SELECT 1 FROM query_view_migration.views a JOIN run_parameters x USING(batch_id)
 LEFT JOIN legacy_view_snapshot s ON s.id=a.view_id WHERE s.snapshot IS DISTINCT FROM a.after_snapshot) THEN
 RAISE EXCEPTION 'view changed after migration; refusing to overwrite changes'; END IF;
 IF EXISTS(SELECT 1 FROM query_view_migration.folders a JOIN run_parameters x USING(batch_id)
 LEFT JOIN public.query_view_folders f ON f.id=a.folder_id WHERE to_jsonb(f) IS DISTINCT FROM a.after_snapshot) THEN
 RAISE EXCEPTION 'created folder changed after migration'; END IF;
 IF EXISTS(SELECT 1 FROM query_view_migration.folders a JOIN run_parameters x USING(batch_id)
 JOIN public.query_view_folders f ON f.parent_id=a.folder_id) THEN RAISE EXCEPTION 'created folder has children'; END IF;
 IF EXISTS(SELECT 1 FROM query_view_migration.folders a JOIN run_parameters x USING(batch_id)
 JOIN public.query_view_settings s ON s.folder_id=a.folder_id
 WHERE NOT EXISTS(SELECT 1 FROM query_view_migration.views v WHERE v.batch_id=a.batch_id AND v.view_id=s.view_id)) THEN RAISE EXCEPTION 'created folder has unrelated views'; END IF;
 IF EXISTS(SELECT 1 FROM query_view_migration.folders a JOIN run_parameters x USING(batch_id)
 JOIN public.query_view_favorites f ON f.kind='folder' AND f.target_id=a.folder_id) THEN RAISE EXCEPTION 'created folder acquired favorites'; END IF;
END $$;
-- Restore only fields this migration changed. All other fields were checked above.
UPDATE public.query_views v SET visibility=a.before_snapshot->'view'->>'visibility',
 updated_at=(a.before_snapshot->'view'->>'updated_at')::timestamptz
 FROM query_view_migration.views a,run_parameters x WHERE a.batch_id=x.batch_id AND v.id=a.view_id;
DELETE FROM public.query_view_settings s USING query_view_migration.views a,run_parameters x
 WHERE a.batch_id=x.batch_id AND s.view_id=a.view_id AND a.before_snapshot->'settings'='null'::jsonb;
UPDATE public.query_view_settings s SET folder_id=(a.before_snapshot->'settings'->>'folder_id')::uuid,
 settings=a.before_snapshot->'settings'->'settings', revision=(a.before_snapshot->'settings'->>'revision')::bigint
 FROM query_view_migration.views a,run_parameters x WHERE a.batch_id=x.batch_id AND s.view_id=a.view_id AND a.before_snapshot->'settings'!='null'::jsonb;
DELETE FROM public.query_view_folders f USING query_view_migration.folders a,run_parameters x WHERE a.batch_id=x.batch_id AND f.id=a.folder_id;
UPDATE query_view_migration.batches b SET rolled_back_at=now() FROM run_parameters x WHERE b.batch_id=x.batch_id;
COMMIT;
