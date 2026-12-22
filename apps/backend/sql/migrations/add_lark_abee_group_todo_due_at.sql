-- REQ-6493: retain explicit clock deadlines; NULL preserves existing all-day intents.
ALTER TABLE lark_abee_group_todos ADD COLUMN IF NOT EXISTS due_at timestamptz;
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'lark_abee_group_todos_due_at_day_check'
    AND conrelid = 'lark_abee_group_todos'::regclass) THEN
    ALTER TABLE lark_abee_group_todos ADD CONSTRAINT lark_abee_group_todos_due_at_day_check
      CHECK (due_at IS NULL OR (isfinite(due_at) AND (due_at AT TIME ZONE 'Asia/Shanghai')::date = due_date));
  END IF;
END $$;
