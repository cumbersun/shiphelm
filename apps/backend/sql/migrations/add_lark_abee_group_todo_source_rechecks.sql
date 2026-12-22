-- REQ-6493: recover missed source recall events without scanning chat history.
ALTER TABLE lark_abee_group_todo_sources
    ADD COLUMN IF NOT EXISTS source_check_started_at timestamptz,
    ADD COLUMN IF NOT EXISTS source_check_revision bigint NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS source_check_error varchar(64) NOT NULL DEFAULT '';
DO $$ BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid='lark_abee_group_todo_sources'::regclass AND conname='ck_abee_todo_source_check') THEN
        ALTER TABLE lark_abee_group_todo_sources ADD CONSTRAINT ck_abee_todo_source_check
            CHECK (source_check_revision >= 0 AND source_check_error ~ '^[A-Z0-9_]{0,64}$');
    END IF;
END $$;
CREATE INDEX IF NOT EXISTS idx_abee_todo_source_recheck
    ON lark_abee_group_todo_sources (environment,app_id,source_check_started_at ASC NULLS FIRST,created_at)
    WHERE recalled_at IS NULL;
COMMENT ON COLUMN lark_abee_group_todo_sources.source_check_started_at IS 'Durable attempt time for bounded fair source recall recovery';
