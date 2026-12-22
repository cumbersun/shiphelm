-- REQ-7266: Graceful worker shutdown must not consume the processing failure budget.
-- Apply before the matching Backend code. Claim generations remain monotonic.
-- No existing job status, attempt, receipt, draft or content is reset.
-- Execute in one transaction (for psql: --single-transaction --file).
SET LOCAL lock_timeout = '2s';
SET LOCAL statement_timeout = '20s';
ALTER TABLE lark_abee_daily_summary_jobs
    ADD COLUMN IF NOT EXISTS interruption_count integer NOT NULL DEFAULT 0;
ALTER TABLE lark_abee_daily_summary_jobs DROP CONSTRAINT IF EXISTS ck_lark_abee_daily_summary_attempt;
ALTER TABLE lark_abee_daily_summary_jobs ADD CONSTRAINT ck_lark_abee_daily_summary_attempt CHECK (attempt_count >= 0);
ALTER TABLE lark_abee_daily_summary_jobs DROP CONSTRAINT IF EXISTS ck_lark_abee_daily_summary_interruption;
ALTER TABLE lark_abee_daily_summary_jobs ADD CONSTRAINT ck_lark_abee_daily_summary_interruption
    CHECK (interruption_count >= 0 AND interruption_count <= attempt_count);
CREATE INDEX IF NOT EXISTS idx_lark_abee_daily_summary_failure_budget_due
    ON lark_abee_daily_summary_jobs (available_at, created_at)
    WHERE status IN ('PENDING', 'RETRYABLE', 'INCOMPLETE') AND attempt_count - interruption_count < 4;
COMMENT ON COLUMN lark_abee_daily_summary_jobs.attempt_count IS 'Monotonic claim generation; retained for stale-worker fencing';
COMMENT ON COLUMN lark_abee_daily_summary_jobs.interruption_count IS 'Owned pre-send graceful releases; excludes interruption from four processing attempts';
