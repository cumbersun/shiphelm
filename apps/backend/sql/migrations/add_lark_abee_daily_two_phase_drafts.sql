-- Apply before deploying the two-phase TODO-status daily worker. Additive;
-- never rewrite an existing send intent or an uncertain delivery.
ALTER TABLE lark_abee_daily_summary_jobs
    ADD COLUMN IF NOT EXISTS delivery_draft jsonb,
    ADD COLUMN IF NOT EXISTS delivery_lease_id uuid,
    ADD COLUMN IF NOT EXISTS delivery_attempt_count integer NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS draft_ready_at timestamptz,
    ADD COLUMN IF NOT EXISTS task_checked_at timestamptz,
    ADD COLUMN IF NOT EXISTS delivery_frozen_at timestamptz;
ALTER TABLE lark_abee_daily_summary_jobs
    DROP CONSTRAINT IF EXISTS ck_lark_abee_daily_delivery_draft;
ALTER TABLE lark_abee_daily_summary_jobs
    ADD CONSTRAINT ck_lark_abee_daily_delivery_draft CHECK
    ((delivery_draft IS NULL OR jsonb_typeof(delivery_draft) = 'object')
     AND delivery_attempt_count >= 0);
ALTER TABLE lark_abee_daily_summary_jobs
    DROP CONSTRAINT IF EXISTS ck_lark_abee_daily_summary_claim;
ALTER TABLE lark_abee_daily_summary_jobs
    ADD CONSTRAINT ck_lark_abee_daily_summary_claim CHECK
    ((status = 'CLAIMED' OR
      (status = 'READY_TO_SEND' AND delivery_lease_id IS NOT NULL))
      = (locked_until IS NOT NULL));
