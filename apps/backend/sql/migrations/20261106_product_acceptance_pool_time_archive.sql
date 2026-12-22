-- REQ-5263: archive pool-time report facts without extending the original report table.
-- Deploy matching new code first, stop/drain all old report writers and acceptance
-- workers, then run this optional cleanup. Existing snapshots remain unchanged.
-- No CASCADE: unexpected external dependencies abort the transaction.
BEGIN;
SET LOCAL lock_timeout = '5s';
SELECT pg_advisory_xact_lock(hashtextextended('product_acceptance/compact-storage',0));
ALTER TABLE IF EXISTS public.work_item_acceptance_reports
 DROP COLUMN IF EXISTS last_submitted_version,
 DROP COLUMN IF EXISTS last_submitted_bug_ids;
COMMIT;
