-- 云文档编辑事件 Inbox：ACK 前落库，改写失败可重试。
-- event_id 唯一，飞书重投同一条事件不会再插一行。
-- 纯新增表，不动存量表、不改 lark_doc_wiki_nodes。
--
-- ⚠️ 建表账号可能不是用表账号，跑完必须移交 owner：
--     prod / pre : ALTER TABLE public.<表> OWNER TO gateai_codriver_rw;
--     test       : ALTER TABLE public.<表> OWNER TO gateai_aicp_rw;

CREATE TABLE IF NOT EXISTS lark_doc_event_inbox (
    event_id     varchar(128) NOT NULL,
    file_token   varchar(128) NOT NULL,
    file_type    varchar(32)  NOT NULL DEFAULT 'docx',
    status       varchar(16)  NOT NULL,
    attempts     int          NOT NULL DEFAULT 0,
    last_error   text         NOT NULL DEFAULT '',
    available_at timestamptz  NOT NULL DEFAULT now(),
    created_at   timestamptz  NOT NULL DEFAULT now(),
    updated_at   timestamptz  NOT NULL DEFAULT now(),
    PRIMARY KEY (event_id)
);

CREATE INDEX IF NOT EXISTS idx_lark_doc_event_inbox_due
    ON lark_doc_event_inbox (status, available_at);

COMMENT ON TABLE lark_doc_event_inbox IS 'drive.file.edit_v1 持久化 Inbox：唯一键 event_id，改写异步消费';
COMMENT ON COLUMN lark_doc_event_inbox.status IS 'pending / processing / done / failed';
