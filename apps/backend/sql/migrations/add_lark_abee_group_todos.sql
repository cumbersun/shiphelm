-- REQ-6493: stable source-item identity and durable Lark creation intent.
-- Only source coordinates and task metadata live here; no chat body, files or secrets.
CREATE TABLE IF NOT EXISTS lark_abee_group_todo_sources (
    environment       varchar(32)  NOT NULL,
    app_id            varchar(128) NOT NULL,
    chat_id           varchar(128) NOT NULL,
    source_message_id varchar(128) NOT NULL,
    recalled_at       timestamptz,
    created_at        timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (environment, app_id, chat_id, source_message_id),
    CONSTRAINT ck_lark_abee_group_todo_source_scope CHECK (
        environment <> '' AND app_id <> '' AND chat_id <> '' AND source_message_id <> ''
    )
);

CREATE TABLE IF NOT EXISTS lark_abee_group_todos (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    environment       varchar(32)  NOT NULL,
    app_id            varchar(128) NOT NULL,
    chat_id           varchar(128) NOT NULL,
    source_message_id varchar(128) NOT NULL,
    source_item_key   varchar(128) NOT NULL,
    source_version    varchar(128) NOT NULL,
    membership_generation integer NOT NULL,
    run_kind          varchar(16)  NOT NULL DEFAULT 'daily',
    debug_run_id      varchar(128) NOT NULL DEFAULT '',
    summary           text         NOT NULL,
    description       text         NOT NULL DEFAULT '',
    assignee_open_id  varchar(128) NOT NULL,
    due_date          date         NOT NULL,
    recognized_at     timestamptz  NOT NULL,
    create_after      timestamptz  NOT NULL,
    create_token      uuid         NOT NULL DEFAULT gen_random_uuid(),
    task_guid         varchar(128),
    status            varchar(24)  NOT NULL DEFAULT 'PENDING',
    revision          bigint       NOT NULL DEFAULT 0,
    attempt_count     integer      NOT NULL DEFAULT 0,
    locked_until      timestamptz,
    completed_at      timestamptz,
    cancelled_at      timestamptz,
    deleted_at        timestamptz,
    last_error_code   varchar(64)  NOT NULL DEFAULT '',
    created_at        timestamptz  NOT NULL DEFAULT now(),
    updated_at        timestamptz  NOT NULL DEFAULT now(),
    CONSTRAINT ck_lark_abee_group_todo_scope CHECK (
        environment <> '' AND app_id <> '' AND chat_id <> '' AND
        source_message_id <> '' AND source_item_key <> '' AND source_version <> '' AND
        assignee_open_id <> '' AND btrim(summary) <> '' AND membership_generation > 0
    ),
    CONSTRAINT ck_lark_abee_group_todo_run CHECK (
        (run_kind = 'daily' AND debug_run_id = '') OR
        (run_kind = 'debug' AND environment = 'test' AND debug_run_id <> '')
    ),
    CONSTRAINT ck_lark_abee_group_todo_status CHECK (status IN (
        'PENDING', 'CREATING', 'CREATE_UNKNOWN', 'CREATED', 'COMPLETED',
        'CANCEL_PENDING', 'CANCELLED'
    )),
    CONSTRAINT ck_lark_abee_group_todo_guid CHECK (
        task_guid IS NOT NULL OR status IN (
            'PENDING', 'CREATING', 'CREATE_UNKNOWN', 'CANCEL_PENDING', 'CANCELLED'
        )
    ),
    CONSTRAINT ck_lark_abee_group_todo_completion CHECK (
        completed_at IS NULL OR task_guid IS NOT NULL
    ),
    CONSTRAINT ck_lark_abee_group_todo_claim CHECK (
        (status = 'CREATING') = (locked_until IS NOT NULL)
    ),
    CONSTRAINT ck_lark_abee_group_todo_revision CHECK (revision >= 0 AND attempt_count >= 0),
    CONSTRAINT ck_lark_abee_group_todo_error CHECK (last_error_code ~ '^[A-Z0-9_]{0,64}$')
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_lark_abee_group_todo_source_item
    ON lark_abee_group_todos (
        environment, app_id, chat_id, source_message_id, source_item_key,
        run_kind, debug_run_id
    );
CREATE UNIQUE INDEX IF NOT EXISTS uk_lark_abee_group_todo_create_token
    ON lark_abee_group_todos (create_token);
CREATE UNIQUE INDEX IF NOT EXISTS uk_lark_abee_group_todo_task_guid
    ON lark_abee_group_todos (environment, app_id, task_guid)
    WHERE task_guid IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_lark_abee_group_todo_due
    ON lark_abee_group_todos (create_after, created_at)
    WHERE status = 'PENDING';
CREATE INDEX IF NOT EXISTS idx_lark_abee_group_todo_inflight
    ON lark_abee_group_todos (locked_until, created_at)
    WHERE status = 'CREATING';
CREATE INDEX IF NOT EXISTS idx_lark_abee_group_todo_reconcile
    ON lark_abee_group_todos (updated_at, created_at)
    WHERE status IN ('CREATE_UNKNOWN', 'CANCEL_PENDING');

COMMENT ON TABLE lark_abee_group_todos IS 'REQ-6493 group TODO metadata and frozen creation intent';
COMMENT ON COLUMN lark_abee_group_todos.source_item_key IS 'Stable identity within a source message; not title or list order';
COMMENT ON COLUMN lark_abee_group_todos.membership_generation IS 'Joined bot generation frozen when evidence was accepted';
COMMENT ON COLUMN lark_abee_group_todos.create_token IS 'Frozen before remote create; unknown results require reconciliation';
