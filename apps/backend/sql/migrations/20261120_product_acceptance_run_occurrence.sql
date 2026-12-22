-- REQ-12387: allow multiple scheduled occurrences in one week.
-- Apply before deploying matching code; preserve all batches and participation claims.
BEGIN;
SET LOCAL lock_timeout = '5s';
SET LOCAL statement_timeout = '60s';

ALTER TABLE public.product_acceptance_runs
    DROP CONSTRAINT IF EXISTS product_acceptance_runs_environment_policy_key_week_start_key,
    DROP CONSTRAINT IF EXISTS uq_acceptance_run_occurrence,
    ADD CONSTRAINT uq_acceptance_run_occurrence
        UNIQUE (environment, policy_key, scheduled_at);

COMMIT;
