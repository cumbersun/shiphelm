-- REQ-6493: freeze the app-owned tasklist in the same transaction as source_url.
-- Existing unknown creates have no index and must never be blindly re-posted.
ALTER TABLE lark_abee_group_todos ADD COLUMN IF NOT EXISTS recovery_tasklist_guid text,
 ADD COLUMN IF NOT EXISTS recovery_after timestamptz;
COMMENT ON COLUMN lark_abee_group_todos.recovery_tasklist_guid IS
 'Tasklist sent in the original create payload; immutable after PRECHECKING promotion';
CREATE INDEX IF NOT EXISTS idx_abee_todo_unknown_recovery_list
 ON lark_abee_group_todos(environment, app_id, recovery_after)
 WHERE task_guid IS NULL AND recovery_tasklist_guid IS NOT NULL
 AND status IN ('CREATE_UNKNOWN', 'CANCEL_PENDING');
