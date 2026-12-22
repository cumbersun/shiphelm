-- REQ-5237: remember topic containers across natural days without persisting message bodies.
CREATE TABLE IF NOT EXISTS lark_abee_daily_threads (
    environment   varchar(32)  NOT NULL,
    app_id        varchar(128) NOT NULL,
    chat_id       varchar(128) NOT NULL,
    thread_id     varchar(128) NOT NULL,
    discovered_at timestamptz  NOT NULL DEFAULT now(),
    PRIMARY KEY (environment, app_id, chat_id, thread_id)
);

COMMENT ON TABLE lark_abee_daily_threads IS 'REQ-5237 Abee daily summary topic index; no message body or credentials';

CREATE TABLE IF NOT EXISTS lark_abee_daily_thread_coverage (
    environment  varchar(32)  NOT NULL,
    app_id       varchar(128) NOT NULL,
    chat_id      varchar(128) NOT NULL,
    covered_from timestamptz  NOT NULL,
    covered_until timestamptz NOT NULL,
    updated_at   timestamptz  NOT NULL DEFAULT now(),
    PRIMARY KEY (environment, app_id, chat_id),
    CONSTRAINT ck_lark_abee_daily_thread_coverage_window CHECK (covered_from < covered_until)
);

COMMENT ON TABLE lark_abee_daily_thread_coverage IS 'REQ-5237 complete historical thread discovery interval; no message body or credentials';
