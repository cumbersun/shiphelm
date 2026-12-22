-- REQ-3933 自动拉群：Codrive 对象（需求 / 项目）与 Lark 群的绑定关系。
-- 纯新增表，回滚直接 DROP TABLE 即可，不影响存量表。

CREATE TABLE IF NOT EXISTS lark_chat_bindings (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    object_type   varchar(32)  NOT NULL,           -- requirement | project
    object_id     uuid         NOT NULL,
    chat_id       varchar(128) NOT NULL,           -- Lark 群 ID（oc_xxx）
    chat_name     varchar(255) NOT NULL DEFAULT '', -- 建群当时的群名，仅留痕；后续标题变更不回写
    owner_user_id uuid,                            -- 建群时确定的群主（Codrive 用户 ID）
    -- 绑定来源：auto=自动拉群，manual=绑定现有群/换绑。前端据此走两套展示
    bind_source   varchar(16)  NOT NULL DEFAULT 'manual',
    -- 分步结果：供页面展示「Abee 未入群 / 链接未写入标签页」并支持单步重试
    abee_joined   boolean      NOT NULL DEFAULT false,
    tab_created   boolean      NOT NULL DEFAULT false,
    -- 成员对账指纹：记「尝试同步过的成员集合」，不是「成功的集合」，
    -- 否则某人始终拿不到飞书标识时会每轮重试
    member_sync_digest varchar(64) NOT NULL DEFAULT '',
    member_synced_at   timestamptz,
    created_by    uuid         NOT NULL,
    created_at    timestamptz  NOT NULL DEFAULT now(),
    updated_at    timestamptz  NOT NULL DEFAULT now(),
    deleted_at    timestamptz
);

COMMENT ON TABLE lark_chat_bindings IS 'Codrive 需求/项目与 Lark 群的绑定关系';

-- 一个对象只允许绑定一个未删除的群，用于建群幂等。
-- chat_id 刻意不加唯一约束：一个群可以绑多个需求 / 项目。
CREATE UNIQUE INDEX IF NOT EXISTS uk_lark_chat_bindings_object
    ON lark_chat_bindings (object_type, object_id) WHERE deleted_at IS NULL;
-- 反查「一个群绑了哪些对象」与成员对账按群聚合都要走这个索引
CREATE INDEX IF NOT EXISTS idx_lark_chat_bindings_chat ON lark_chat_bindings (chat_id) WHERE deleted_at IS NULL;

-- 已经建过表的环境（如测试库）补列，幂等
ALTER TABLE lark_chat_bindings ADD COLUMN IF NOT EXISTS bind_source varchar(16) NOT NULL DEFAULT 'manual';
