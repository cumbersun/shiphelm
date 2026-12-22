-- REQ-6493: thread context coverage per bot membership generation.
-- This stores coordinates only; message content remains in Lark.
CREATE TABLE IF NOT EXISTS lark_abee_group_todo_threads (
    environment varchar(32) NOT NULL,
    app_id varchar(128) NOT NULL,
    chat_id varchar(128) NOT NULL,
    membership_generation integer NOT NULL,
    thread_id varchar(128) NOT NULL,
    first_seen_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (environment, app_id, chat_id, membership_generation, thread_id),
    CONSTRAINT ck_lark_abee_group_todo_thread_scope CHECK (
        environment <> '' AND app_id <> '' AND chat_id <> '' AND
        membership_generation > 0 AND thread_id <> ''
    )
);

CREATE TABLE IF NOT EXISTS lark_abee_group_todo_thread_coverage (
    environment varchar(32) NOT NULL,
    app_id varchar(128) NOT NULL,
    chat_id varchar(128) NOT NULL,
    membership_generation integer NOT NULL,
    covered_from timestamptz NOT NULL,
    covered_until timestamptz NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (environment, app_id, chat_id, membership_generation),
    CONSTRAINT ck_lark_abee_group_todo_thread_coverage_scope CHECK (
        environment <> '' AND app_id <> '' AND chat_id <> '' AND membership_generation > 0
    ),
    CONSTRAINT ck_lark_abee_group_todo_thread_coverage_window CHECK (covered_from < covered_until)
);
