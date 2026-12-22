-- REQ-5263: retire rejected-upload cleanup metadata; no object-store deletion.
-- Stop ALL old acceptance cleanup workers before running; deploy matching code.
-- Back up old queue rows if needed. Pending/processing rows are intentionally
-- discarded: existing objects remain untouched and are not automatically retried.
BEGIN;
SET LOCAL lock_timeout = '5s';
SELECT pg_advisory_xact_lock(hashtextextended('product_acceptance/compact-storage',0));
DROP TABLE IF EXISTS public.product_acceptance_rejected_objects;
COMMIT;
