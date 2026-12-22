-- ---------------------------------------------------------------------------
-- Skill 管理 v1.0.0 — 表结构变更
-- ---------------------------------------------------------------------------

-- 1. skills 表新增 visibility 字段
ALTER TABLE skills ADD COLUMN IF NOT EXISTS visibility varchar(32) NOT NULL DEFAULT 'PRIVATE'
    CHECK (visibility IN ('PRIVATE', 'USERS_GRANTS', 'PUBLIC'));

-- 1.1 skills 表新增资源 URL（S3 等），与 API skillResourceUrl 对齐；避免写入 extra 产生覆盖风险
ALTER TABLE skills ADD COLUMN IF NOT EXISTS skill_resource_url text;

-- 2. skill_grants 授权规则表
CREATE TABLE IF NOT EXISTS skill_grants (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    skill_id     uuid NOT NULL REFERENCES skills(id),
    space_id     uuid,                              -- NULL 表示 ALL（所有空间均生效）
    business_id  uuid,                              -- NULL 表示 ALL（所有业务线均生效）
    user_id      uuid,                              -- NULL 表示 ALL（不校验用户，任何人满足空间+业务线即授权）
    created_at   timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT uq_skill_grant UNIQUE (skill_id, space_id, business_id, user_id)
);

CREATE INDEX IF NOT EXISTS idx_sg_skill ON skill_grants(skill_id);
CREATE INDEX IF NOT EXISTS idx_sg_user  ON skill_grants(user_id);
CREATE INDEX IF NOT EXISTS idx_sg_space_biz ON skill_grants(space_id, business_id);
