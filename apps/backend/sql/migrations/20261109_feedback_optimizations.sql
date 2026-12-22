-- REQ-10237: additive fields; historical suggestions remain nullable.
BEGIN;
ALTER TABLE feedback_tickets ADD COLUMN IF NOT EXISTS feedback_source TEXT NULL;
ALTER TABLE feedback_tickets
    ADD COLUMN IF NOT EXISTS terminated_at TIMESTAMPTZ NULL,
    ADD COLUMN IF NOT EXISTS terminated_duration_ms BIGINT NOT NULL DEFAULT 0 CHECK (terminated_duration_ms >= 0),
    ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ NULL,
    ADD COLUMN IF NOT EXISTS deleted_by UUID NULL;
DO $$ BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid='feedback_tickets'::regclass AND conname='ck_feedback_source') THEN
        ALTER TABLE feedback_tickets ADD CONSTRAINT ck_feedback_source CHECK (feedback_source IS NULL OR feedback_source IN ('客户','问题转建议','咨询转建议'));
    END IF;
END $$;

-- Keep old suspended TS records readable/resumable; new suspends are authorized at PD/QC only.
ALTER TABLE feedback_tickets DROP CONSTRAINT IF EXISTS feedback_suspend_stage;
ALTER TABLE feedback_tickets ADD CONSTRAINT feedback_suspend_stage CHECK (NOT is_suspended OR
    (feedback_type='suggestion' AND stage='processing') OR
    (feedback_type='issue' AND stage IN ('processing','pending_confirmation')));

CREATE TABLE IF NOT EXISTS feedback_chat_bindings (
    feedback_id UUID NOT NULL REFERENCES feedback_tickets(id),
    chat_id VARCHAR(128) NOT NULL CHECK (btrim(chat_id) <> ''),
    chat_name VARCHAR(255) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (feedback_id, chat_id)
);
COMMIT;
