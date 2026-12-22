-- DEPRECATED: psql reference only. For Archery use archery/README.md; do not submit this file to Archery.
\set ON_ERROR_STOP on
\if :{?batch_id}
\else
\echo 'ERROR: pass -v batch_id=<unique batch UUID>'
\quit 3
\endif
BEGIN;
SET LOCAL lock_timeout='5s';
SET LOCAL statement_timeout='120s';
SELECT pg_advisory_xact_lock(20261030,1);
-- Block concurrent edits of views, ACLs, settings, businesses and folders for a consistent batch.
LOCK TABLE public.query_views,public.query_view_settings,public.query_view_members,public.view_spaces,
 public.query_view_quick_filters,public.query_view_folders,public.business,public.space_business,
 public.users,public.spaces IN SHARE ROW EXCLUSIVE MODE;
\ir plan.sql
CREATE TEMP TABLE reviewed_plan (LIKE legacy_plan);
\copy reviewed_plan FROM 'reviewed-plan.csv' WITH (FORMAT csv,HEADER true)
CREATE TEMP TABLE run_parameters AS SELECT :'batch_id'::uuid AS batch_id;
DO $$ BEGIN
 IF NOT EXISTS(SELECT 1 FROM reviewed_plan WHERE approved) THEN RAISE EXCEPTION 'no approved views'; END IF;
 IF EXISTS(SELECT view_id FROM reviewed_plan GROUP BY view_id HAVING count(*)>1) THEN RAISE EXCEPTION 'duplicate view in reviewed plan'; END IF;
 IF EXISTS(SELECT 1 FROM reviewed_plan r LEFT JOIN legacy_plan p USING(view_id)
 WHERE r.approved AND (p.view_id IS NULL OR r.plan_hash IS DISTINCT FROM p.plan_hash OR (to_jsonb(r)-'approved'-'approve_public') IS DISTINCT FROM (to_jsonb(p)-'approved'-'approve_public'))) THEN
 RAISE EXCEPTION 'reviewed snapshot/target changed; rerun precheck and review'; END IF;
 IF EXISTS(SELECT 1 FROM reviewed_plan WHERE approved AND action='skip') THEN RAISE EXCEPTION 'skip rows cannot be approved'; END IF;
 IF EXISTS(SELECT 1 FROM reviewed_plan WHERE approved AND scope='space' AND old_visibility IS DISTINCT FROM 'all' AND NOT approve_public) THEN RAISE EXCEPTION 'public visibility expansion requires approve_public=true'; END IF;
END $$;
CREATE SCHEMA IF NOT EXISTS query_view_migration;
REVOKE ALL ON SCHEMA query_view_migration FROM PUBLIC;
CREATE TABLE IF NOT EXISTS query_view_migration.batches (
 batch_id uuid PRIMARY KEY, cutoff timestamptz NOT NULL, created_at timestamptz NOT NULL DEFAULT now(), rolled_back_at timestamptz
);
CREATE TABLE IF NOT EXISTS query_view_migration.views (
 batch_id uuid REFERENCES query_view_migration.batches, view_id uuid NOT NULL,
 before_snapshot jsonb NOT NULL, after_snapshot jsonb, PRIMARY KEY(batch_id,view_id)
);
CREATE TABLE IF NOT EXISTS query_view_migration.folders (
 batch_id uuid REFERENCES query_view_migration.batches, folder_id uuid NOT NULL,
 after_snapshot jsonb NOT NULL, PRIMARY KEY(batch_id,folder_id)
);
REVOKE ALL ON ALL TABLES IN SCHEMA query_view_migration FROM PUBLIC;
-- Reusing a batch UUID is rejected before any business writes. Re-precheck is required after a batch.
INSERT INTO query_view_migration.batches(batch_id,cutoff) SELECT batch_id, :'cutoff'::timestamptz FROM run_parameters;
INSERT INTO query_view_migration.views(batch_id,view_id,before_snapshot)
 SELECT x.batch_id,r.view_id,r.snapshot FROM reviewed_plan r CROSS JOIN run_parameters x WHERE r.approved;
WITH needed AS (
 SELECT DISTINCT space_id,business_id,folder_name FROM reviewed_plan WHERE approved AND action='auto_folder' AND existing_folder_id IS NULL
), inserted AS (
 INSERT INTO public.query_view_folders(space_id,business_id,name,scope)
 SELECT space_id,business_id,folder_name,'space' FROM needed RETURNING *
)
INSERT INTO query_view_migration.folders SELECT x.batch_id,f.id,to_jsonb(f) FROM inserted f CROSS JOIN run_parameters x;
UPDATE public.query_views v SET visibility=r.target_visibility,updated_at=now()
 FROM reviewed_plan r WHERE r.approved AND v.id=r.view_id;
-- Preserve settings JSON, source fields, readBusinessIds, members, teams, quick filters and queries.
-- Existing empty settings rows also get a revision increment to invalidate stale clients.
INSERT INTO public.query_view_settings(view_id,folder_id,settings,revision)
 SELECT r.view_id,f.id,jsonb_build_object('folderId',COALESCE(f.id::text,'')),1
 FROM reviewed_plan r LEFT JOIN public.query_view_folders f ON r.action='auto_folder' AND f.space_id=r.space_id
 AND f.business_id=r.business_id AND f.scope='space' AND f.parent_id IS NULL AND f.deleted_at IS NULL
 WHERE r.approved
 ON CONFLICT(view_id) DO UPDATE SET folder_id=EXCLUDED.folder_id,
 settings=public.query_view_settings.settings || EXCLUDED.settings,
 revision=public.query_view_settings.revision+1;
UPDATE query_view_migration.views a SET after_snapshot=s.snapshot
 FROM legacy_view_snapshot s,run_parameters x WHERE a.batch_id=x.batch_id AND a.view_id=s.id;
SELECT r.view_id,r.view_name,r.owner_id,r.action,r.reason,s.folder_id,v.visibility
 FROM reviewed_plan r JOIN public.query_views v ON v.id=r.view_id JOIN public.query_view_settings s ON s.view_id=v.id WHERE r.approved ORDER BY r.view_id;
COMMIT;
