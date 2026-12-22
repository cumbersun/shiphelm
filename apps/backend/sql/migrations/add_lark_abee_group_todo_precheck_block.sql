-- REQ-6493: distinguish a failed pre-send evidence check from an unknown
-- remote create result. Only an operator/reconciliation path may revisit it.
ALTER TABLE lark_abee_group_todos
    DROP CONSTRAINT IF EXISTS ck_lark_abee_group_todo_status;
ALTER TABLE lark_abee_group_todos
    ADD CONSTRAINT ck_lark_abee_group_todo_status CHECK (status IN (
        'PENDING', 'CREATING', 'PRECHECK_BLOCKED', 'CREATE_UNKNOWN', 'CREATED',
        'COMPLETED', 'CANCEL_PENDING', 'CANCELLED'
    ));
ALTER TABLE lark_abee_group_todos
    DROP CONSTRAINT IF EXISTS ck_lark_abee_group_todo_guid;
ALTER TABLE lark_abee_group_todos
    ADD CONSTRAINT ck_lark_abee_group_todo_guid CHECK (
        (status = 'PRECHECK_BLOCKED' AND task_guid IS NULL) OR
        (status <> 'PRECHECK_BLOCKED' AND (task_guid IS NOT NULL OR status IN (
            'PENDING', 'CREATING', 'CREATE_UNKNOWN', 'CANCEL_PENDING', 'CANCELLED'
        )))
    );
CREATE INDEX IF NOT EXISTS idx_lark_abee_group_todo_precheck_blocked
    ON lark_abee_group_todos (updated_at, created_at)
    WHERE status = 'PRECHECK_BLOCKED';
