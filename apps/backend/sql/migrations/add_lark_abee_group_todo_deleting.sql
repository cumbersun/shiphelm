-- REQ-6493: a remote delete is sent at most once per durable claim. An
-- expired or failed request is unknown, never silently retried or completed.
ALTER TABLE lark_abee_group_todos
    DROP CONSTRAINT IF EXISTS ck_lark_abee_group_todo_status;
ALTER TABLE lark_abee_group_todos
    ADD CONSTRAINT ck_lark_abee_group_todo_status CHECK (status IN (
        'PENDING', 'PRECHECKING', 'CREATING', 'PRECHECK_BLOCKED',
        'CREATE_UNKNOWN', 'CREATED', 'COMPLETED', 'CANCEL_PENDING',
        'DELETING', 'DELETE_UNKNOWN', 'CANCELLED'
    ));
ALTER TABLE lark_abee_group_todos
    DROP CONSTRAINT IF EXISTS ck_lark_abee_group_todo_guid;
ALTER TABLE lark_abee_group_todos
    ADD CONSTRAINT ck_lark_abee_group_todo_guid CHECK (
        (status IN ('PRECHECKING', 'PRECHECK_BLOCKED') AND task_guid IS NULL) OR
        (status IN ('DELETING', 'DELETE_UNKNOWN', 'CREATED', 'COMPLETED') AND task_guid IS NOT NULL) OR
        (status IN ('PENDING', 'CREATING', 'CREATE_UNKNOWN', 'CANCEL_PENDING', 'CANCELLED'))
    );
ALTER TABLE lark_abee_group_todos
    DROP CONSTRAINT IF EXISTS ck_lark_abee_group_todo_claim;
ALTER TABLE lark_abee_group_todos
    ADD CONSTRAINT ck_lark_abee_group_todo_claim CHECK (
        (status IN ('PRECHECKING', 'CREATING', 'DELETING')) = (locked_until IS NOT NULL)
    );
CREATE INDEX IF NOT EXISTS idx_lark_abee_group_todo_delete_pending
    ON lark_abee_group_todos (cancelled_at, created_at)
    WHERE status = 'CANCEL_PENDING' AND task_guid IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_lark_abee_group_todo_deleting
    ON lark_abee_group_todos (locked_until, created_at)
    WHERE status = 'DELETING';
