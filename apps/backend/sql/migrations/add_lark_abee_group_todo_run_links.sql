-- REQ-6493: link a frozen TODO intent to its exact reviewed evidence run.
-- Apply after add_lark_abee_group_todos.sql and add_lark_abee_group_todo_runs.sql.
-- NULL preserves old/manual rows, but ClaimDue excludes them from execution.
ALTER TABLE lark_abee_group_todos ADD COLUMN IF NOT EXISTS run_id uuid;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint WHERE conname = 'fk_lark_abee_group_todo_run'
          AND conrelid = 'lark_abee_group_todos'::regclass
    ) THEN
        ALTER TABLE lark_abee_group_todos
            ADD CONSTRAINT fk_lark_abee_group_todo_run
            FOREIGN KEY (run_id) REFERENCES lark_abee_group_todo_runs(id);
    END IF;
END $$;

CREATE INDEX IF NOT EXISTS idx_lark_abee_group_todo_run_id
    ON lark_abee_group_todos (run_id) WHERE run_id IS NOT NULL;

COMMENT ON COLUMN lark_abee_group_todos.run_id IS 'Exact reviewed evidence run; NULL items are never remotely claimable';
