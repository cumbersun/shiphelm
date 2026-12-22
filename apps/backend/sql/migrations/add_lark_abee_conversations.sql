-- REQ-3730 Lark @Abee：把会话状态从进程内存挪到库里。
--
-- 现状：limen 的 threadID 和写前确认票只活在 api 进程的内存里（larkabee 的 conversationStore）。
-- 四种情况会把它整段抹掉，用户看到的都是「聊着聊着失忆」或「确认了却没写进去」：
--   1. 换了实例接管（长连接选主故障转移、或旧镜像抢消息）——2026-09-22 的真根因
--   2. api 发版 / Pod 重启 —— 当天 11:03:19 与多次发版都清过
--   3. 空闲满 30 分钟被 TTL 淘汰
--   4. 会话数超 1024 被 LRU 淘汰
-- 落库之后，谁接到消息都能接上同一段对话。
--
-- 键为什么拆成三列而不是存一个字符串：内存里的键是 chatID + "\x00" + LarkUserID，
-- 而 **Postgres 的 text/varchar 不能存 0x00 字节**，硬塞会报错。顺带也让这张表能人读。
--
-- 纯新增表，不动任何存量表。**pre 与 prod 同库**，在 pre 跑即等于在 prod 跑；
-- 对还没有 larkabee 的生产代码完全无害（没人读写它）。回滚直接 DROP TABLE。

CREATE TABLE IF NOT EXISTS lark_abee_conversations (
    -- 三列共同构成「某个群里的某个人」这条会话。与内存里的 conversationKey 一一对应。
    chat_id      varchar(128) NOT NULL,           -- Lark 群 ID（oc_xxx）；单聊时是会话 ID
    lark_user_id varchar(128) NOT NULL,           -- Lark 用户 ID（ou_xxx）
    user_id      varchar(64)  NOT NULL,           -- 反查到的 Codrive 用户 ID
    -- limen 侧的会话线程。空串表示下一轮要新建。
    thread_id    varchar(128) NOT NULL DEFAULT '',
    -- 上一轮遗留的澄清卡 / 写前确认票，原样存 PendingInterrupt 的 JSON；没有待确认时为 NULL。
    -- 用 jsonb 而不是拆列：票的结构由 limen 的返回决定，拆了每次对方加字段都要改表。
    pending      jsonb,
    -- 最后一次使用时间。清理陈旧会话用，不参与业务判断。
    last_used_at timestamptz  NOT NULL DEFAULT now(),
    created_at   timestamptz  NOT NULL DEFAULT now(),
    updated_at   timestamptz  NOT NULL DEFAULT now(),
    PRIMARY KEY (chat_id, lark_user_id, user_id)
);

COMMENT ON TABLE lark_abee_conversations IS 'Lark Abee 的会话状态：群+人 → limen 线程与待确认票，跨实例与重启共享';
COMMENT ON COLUMN lark_abee_conversations.thread_id IS 'limen 侧线程 ID；空串表示下一轮新建';
COMMENT ON COLUMN lark_abee_conversations.pending IS '上一轮遗留的澄清卡/写前确认票（PendingInterrupt 的 JSON）；无待确认时为 NULL';

-- 清理陈旧会话时按时间扫，避免全表。
CREATE INDEX IF NOT EXISTS idx_lark_abee_conversations_last_used
    ON lark_abee_conversations (last_used_at);
