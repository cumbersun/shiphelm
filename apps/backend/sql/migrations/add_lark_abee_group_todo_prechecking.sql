-- REQ-6493: claiming a due item is not yet a remote request. A crashed
-- preflight can be retried; only CREATING may mean the Lark result is unknown.
ALTER TABLE lark_abee_group_todos
    DROP CONSTRAINT IF EXISTS ck_lark_abee_group_todo_status;
ALTER TABLE lark_abee_group_todos
    ADD CONSTRAINT ck_lark_abee_group_todo_status CHECK (status IN (
        'PENDING', 'PRECHECKING', 'CREATING', 'PRECHECK_BLOCKED',
        'CREATE_UNKNOWN', 'CREATED', 'COMPLETED', 'CANCEL_PENDING', 'CANCELLED'
    ));
ALTER TABLE lark_abee_group_todos
    DROP CONSTRAINT IF EXISTS ck_lark_abee_group_todo_guid;
ALTER TABLE lark_abee_group_todos
    ADD CONSTRAINT ck_lark_abee_group_todo_guid CHECK (
        (status IN ('PRECHECKING', 'PRECHECK_BLOCKED') AND task_guid IS NULL) OR
        (status NOT IN ('PRECHECKING', 'PRECHECK_BLOCKED') AND
            (task_guid IS NOT NULL OR status IN (
                'PENDING', 'CREATING', 'CREATE_UNKNOWN', 'CANCEL_PENDING', 'CANCELLED'
            )))
    );
ALTER TABLE lark_abee_group_todos
    DROP CONSTRAINT IF EXISTS ck_lark_abee_group_todo_claim;
ALTER TABLE lark_abee_group_todos
    ADD CONSTRAINT ck_lark_abee_group_todo_claim CHECK (
        (status IN ('PRECHECKING', 'CREATING')) = (locked_until IS NOT NULL)
    );
CREATE INDEX IF NOT EXISTS idx_lark_abee_group_todo_prechecking
    ON lark_abee_group_todos (locked_until, created_at)
    WHERE status = 'PRECHECKING';
