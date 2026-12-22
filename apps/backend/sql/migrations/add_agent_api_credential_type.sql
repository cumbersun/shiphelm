-- REQ-3036 Codrive 支持用户 MCP 连接：区分「内部系统凭证」与「个人访问凭证」
--
-- 设计要点（改动前请读完再执行）：
-- 1. 默认值刻意选 'system'：存量凭证一律归系统凭证（PD 口径），且迁移到 backend 发版之间
--    任何走旧代码路径写入的行（Multica GetOrCreate 等）也会落 system，不会变成孤儿个人凭证。
--    新版 backend 创建个人凭证时显式写 'personal'，是唯一产生 personal 的入口。
-- 2. 本脚本只加列与索引，不修改任何存量 secret_hash / secret_prefix / scopes / expires_at，
--    鉴权链路不读 credential_type，执行后行为零变化。
-- 3. 全脚本幂等，可重复执行。

ALTER TABLE agent_api_credentials
    ADD COLUMN IF NOT EXISTS credential_type TEXT NOT NULL DEFAULT 'system';

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint WHERE conname = 'agent_api_credentials_type_check'
    ) THEN
        ALTER TABLE agent_api_credentials
            ADD CONSTRAINT agent_api_credentials_type_check
            CHECK (credential_type IN ('system', 'personal'));
    END IF;
END $$;

-- 兜底：防止有人先加了列却漏了默认值
UPDATE agent_api_credentials
SET credential_type = 'system'
WHERE credential_type IS NULL OR btrim(credential_type) = '';

-- 个人凭证按「人 + 类型」查询（列表、数量上限校验）
CREATE INDEX IF NOT EXISTS idx_agent_api_credentials_user_type
    ON agent_api_credentials (user_id, credential_type, created_at DESC)
    WHERE deleted_at IS NULL;

-- 个人凭证名称同人唯一：去首尾空格、忽略大小写；软删后名称可复用；不约束系统凭证
CREATE UNIQUE INDEX IF NOT EXISTS uniq_agent_api_credentials_personal_name
    ON agent_api_credentials (user_id, lower(btrim(name)))
    WHERE deleted_at IS NULL AND credential_type = 'personal';
