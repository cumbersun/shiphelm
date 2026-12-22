-- Formal daily cards can be generated before the configured delivery time.
-- Apply before enabling LarkAbee.DailySummarySendTime.
ALTER TABLE lark_abee_daily_summary_jobs
    DROP CONSTRAINT IF EXISTS ck_lark_abee_daily_summary_status;
ALTER TABLE lark_abee_daily_summary_jobs
    ADD CONSTRAINT ck_lark_abee_daily_summary_status
    CHECK (status IN ('PENDING', 'CLAIMED', 'RETRYABLE', 'INCOMPLETE', 'READY_TO_SEND',
                     'NO_CHANGE', 'SENT', 'SEND_UNKNOWN', 'FAILED_FINAL', 'CANCELLED'));
CREATE INDEX IF NOT EXISTS idx_lark_abee_daily_summary_ready_to_send
    ON lark_abee_daily_summary_jobs (available_at, created_at)
    WHERE status = 'READY_TO_SEND';
