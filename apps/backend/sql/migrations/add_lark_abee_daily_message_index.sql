-- REQ-5237: passive source coordinates for eligible requirement groups only.
-- Message bodies, attachment contents and credentials are never stored here.
CREATE TABLE IF NOT EXISTS lark_abee_daily_message_index (
    environment    varchar(32)  NOT NULL,
    app_id         varchar(128) NOT NULL,
    chat_id        varchar(128) NOT NULL,
    message_id     varchar(128) NOT NULL,
    sender_open_id varchar(128) NOT NULL,
    created_at     timestamptz  NOT NULL,
    observed_at    timestamptz  NOT NULL DEFAULT now(),
    PRIMARY KEY (environment, app_id, chat_id, message_id)
);
CREATE INDEX IF NOT EXISTS idx_lark_abee_daily_message_index_created
    ON lark_abee_daily_message_index (environment, app_id, chat_id, created_at);

CREATE TABLE IF NOT EXISTS lark_abee_daily_message_events (
    environment varchar(32)  NOT NULL,
    app_id      varchar(128) NOT NULL,
    chat_id     varchar(128) NOT NULL,
    message_id  varchar(128) NOT NULL,
    event_type  varchar(16)  NOT NULL CHECK (event_type = 'recalled'),
    event_at    timestamptz  NOT NULL,
    observed_at timestamptz  NOT NULL DEFAULT now(),
    PRIMARY KEY (environment, app_id, chat_id, message_id, event_type)
);
