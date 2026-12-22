-- Existing installations: qualification is now stored in the frozen run pool.
-- Keep retired qualification tables/history; no source or participation backfill.
BEGIN;
SET LOCAL lock_timeout = '5s';
CREATE INDEX IF NOT EXISTS idx_product_acceptance_run_candidate_requirement
 ON public.product_acceptance_run_candidates(requirement_id,run_id);
COMMIT;
