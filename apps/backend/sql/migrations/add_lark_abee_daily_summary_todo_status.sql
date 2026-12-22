-- REQ-6493: keep verified TODO status state separate from LLM summary items.
-- NULL means this job did not collect a complete TODO status snapshot; an
-- empty array means it checked the exact group and found no candidates.
ALTER TABLE lark_abee_daily_summary_jobs
    ADD COLUMN IF NOT EXISTS todo_status_snapshot jsonb;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'ck_lark_abee_daily_todo_status_array'
          AND conrelid = 'lark_abee_daily_summary_jobs'::regclass
    ) THEN
        ALTER TABLE lark_abee_daily_summary_jobs
            ADD CONSTRAINT ck_lark_abee_daily_todo_status_array
            CHECK (todo_status_snapshot IS NULL OR jsonb_typeof(todo_status_snapshot) = 'array');
    END IF;
END $$;

COMMENT ON COLUMN lark_abee_daily_summary_jobs.todo_status_snapshot IS
    'REQ-6493 exact-group TODO item ID and verified status; eligible as baseline only when job SENT or NO_CHANGE';
