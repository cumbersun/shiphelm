-- 云文档 Codrive 链接自动改写：订阅游标与全量走树进度。
--
-- 订阅和改写拆开：这里只记「订过没有」，不触发 PATCH。
-- 不调 get_subscribe（10 次/分）。subscribe 返回 code=0 就记 ok。
-- 多副本用已有的 lark_abee_worker_leases（name=lark-doc-unfurl-*）选主，
-- 避免每台都去列节点 / get_node 打满 100 次/分。
--
-- 纯新增表，不动存量表。
--
-- ⚠️ 建表账号可能不是用表账号，跑完必须移交 owner：
--     prod / pre : ALTER TABLE public.<表> OWNER TO gateai_codriver_rw;
--     test       : ALTER TABLE public.<表> OWNER TO gateai_aicp_rw;

CREATE TABLE IF NOT EXISTS lark_doc_wiki_nodes (
    space_id       varchar(64)  NOT NULL,
    node_token     varchar(128) NOT NULL,
    obj_token      varchar(128) NOT NULL DEFAULT '',
    obj_type       varchar(32)  NOT NULL DEFAULT '',
    status         varchar(16)  NOT NULL,
    last_error     text         NOT NULL DEFAULT '',
    attempted_at   timestamptz  NOT NULL DEFAULT now(),
    subscribed_at  timestamptz,
    created_at     timestamptz  NOT NULL DEFAULT now(),
    updated_at     timestamptz  NOT NULL DEFAULT now(),
    PRIMARY KEY (space_id, node_token)
);

CREATE INDEX IF NOT EXISTS idx_lark_doc_wiki_nodes_node_token
    ON lark_doc_wiki_nodes (node_token);
CREATE INDEX IF NOT EXISTS idx_lark_doc_wiki_nodes_obj_token
    ON lark_doc_wiki_nodes (obj_token);

COMMENT ON TABLE lark_doc_wiki_nodes IS 'Wiki 节点订阅游标：只记订阅结果，不调 get_subscribe，事件改写不查这张表';
COMMENT ON COLUMN lark_doc_wiki_nodes.status IS 'ok / failed / skipped';
COMMENT ON COLUMN lark_doc_wiki_nodes.obj_token IS 'subscribe 用的文件 token；变了才重订';

CREATE TABLE IF NOT EXISTS lark_doc_sync_cursors (
    name       varchar(64) PRIMARY KEY,
    payload    jsonb       NOT NULL DEFAULT '{}',
    updated_at timestamptz NOT NULL DEFAULT now()
);

COMMENT ON TABLE lark_doc_sync_cursors IS '全量列节点的持久游标：每拍只走几步，多副本只由租约持有者写';
