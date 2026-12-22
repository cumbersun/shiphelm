-- REQ-6493: append reviewed follow-up details to the same remote Task.
-- Keep the real original source_version; mutation_key identifies the follow-up.
ALTER TABLE lark_abee_group_todo_edits ADD COLUMN IF NOT EXISTS mutation_kind varchar(24) NOT NULL DEFAULT 'source_edit';
ALTER TABLE lark_abee_group_todo_edits ADD COLUMN IF NOT EXISTS mutation_key varchar(128) NOT NULL DEFAULT '';
ALTER TABLE lark_abee_group_todo_edits ADD COLUMN IF NOT EXISTS supplement_evidence jsonb;
ALTER TABLE lark_abee_group_todo_edits ADD COLUMN IF NOT EXISTS supplement_parameters jsonb;
ALTER TABLE lark_abee_group_todo_edits ADD COLUMN IF NOT EXISTS execute_after timestamptz;
ALTER TABLE lark_abee_group_todo_edits DROP CONSTRAINT IF EXISTS lark_abee_group_todo_edits_item_id_source_version_key;
CREATE UNIQUE INDEX IF NOT EXISTS uk_lark_abee_todo_edit_mutation ON lark_abee_group_todo_edits(item_id,source_version,mutation_kind,mutation_key);
-- Existing uk_lark_abee_todo_active_edit continues to serialize every write
-- to one Task, including unknown PATCH results. No row or history is removed.
