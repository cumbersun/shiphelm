-- On-demand @Abee topic conversations. Run once in each environment before API
-- deployment. Pre/Prod may share a DB: inspect the target first; execute once.
-- Existing conversation mappings and old Pods remain compatible. A rollback
-- keeps this table/data; do not drop confirmation/history rows during rollback.
CREATE TABLE IF NOT EXISTS lark_abee_topic_conversations (
    chat_id varchar(128) NOT NULL,
    lark_user_id varchar(128) NOT NULL,
    user_id varchar(64) NOT NULL,
    topic_id varchar(128) NOT NULL CHECK (length(btrim(topic_id)) > 0),
    thread_id varchar(128) NOT NULL DEFAULT '',
    pending jsonb,
    last_used_at timestamptz NOT NULL DEFAULT now(),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (chat_id, lark_user_id, user_id, topic_id)
);
CREATE INDEX IF NOT EXISTS idx_lark_abee_topic_conversations_last_used
    ON lark_abee_topic_conversations (last_used_at);
COMMENT ON TABLE lark_abee_topic_conversations IS 'Explicit @Abee topic turns: original chat/author/platform owner plus Lark topic ID, isolated thread and confirmation state';
