-- Keep the compact active item state only after a quiet day is confirmed or a
-- card is confirmed delivered. Raw group messages and credentials never enter it.
ALTER TABLE lark_abee_daily_summary_jobs
    ADD COLUMN IF NOT EXISTS state_snapshot jsonb NOT NULL DEFAULT '[]'::jsonb;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'ck_lark_abee_daily_summary_state_array'
          AND conrelid = 'lark_abee_daily_summary_jobs'::regclass
    ) THEN
        ALTER TABLE lark_abee_daily_summary_jobs
            ADD CONSTRAINT ck_lark_abee_daily_summary_state_array
            CHECK (jsonb_typeof(state_snapshot) = 'array');
    END IF;
END $$;
