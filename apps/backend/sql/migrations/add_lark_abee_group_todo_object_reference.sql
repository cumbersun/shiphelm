-- REQ-6493: canonical object identity from a successful per-author read.
ALTER TABLE lark_abee_group_todos
  ADD COLUMN IF NOT EXISTS object_type text NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS object_id text NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS object_reference text NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS object_verified_at timestamptz;
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname='lark_abee_group_todos_object_reference_check'
    AND conrelid='lark_abee_group_todos'::regclass) THEN
    ALTER TABLE lark_abee_group_todos ADD CONSTRAINT lark_abee_group_todos_object_reference_check CHECK (
      (object_type='' AND object_id='' AND object_reference='' AND object_verified_at IS NULL) OR
      (object_type IN ('requirement','work_item','bug','project')
       AND object_id ~ '^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$'
       AND btrim(object_reference)<>'' AND object_verified_at IS NOT NULL AND isfinite(object_verified_at)));
  END IF;
END $$;
