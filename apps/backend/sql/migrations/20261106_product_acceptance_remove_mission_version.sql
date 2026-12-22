-- Only for databases that installed an older review schema.
-- Deploy the compatible backend and adapters, and drain old writers first.
-- Fresh installations use the current 01_schema.sql and skip this migration.
BEGIN;
SET LOCAL lock_timeout = '5s';
SELECT pg_advisory_xact_lock(hashtext('product_acceptance_compact_storage'));
ALTER TABLE IF EXISTS public.missions DROP CONSTRAINT IF EXISTS chk_missions_version;
ALTER TABLE IF EXISTS public.missions DROP COLUMN IF EXISTS mission_version;
COMMIT;
