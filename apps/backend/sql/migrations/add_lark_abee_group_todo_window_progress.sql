-- REQ-6493: inference progress is distinct from source/thread read coverage.
-- A completed read never by itself means the TODO review was committed.
CREATE TABLE IF NOT EXISTS lark_abee_group_todo_window_progress (
    environment           varchar(32) NOT NULL,
    app_id                varchar(128) NOT NULL,
    chat_id               varchar(128) NOT NULL,
    membership_generation integer NOT NULL,
    baseline              timestamptz NOT NULL,
    processed_until       timestamptz NOT NULL,
    updated_at            timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (environment, app_id, chat_id, membership_generation),
    CONSTRAINT ck_lark_abee_group_todo_window_progress_scope CHECK (
        environment <> '' AND app_id <> '' AND chat_id <> '' AND membership_generation > 0
    ),
    CONSTRAINT ck_lark_abee_group_todo_window_progress_time CHECK (baseline <= processed_until)
);
