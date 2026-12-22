-- REQ-2758 AgentHub 发版 SQL（手动执行汇总）
-- 与下列四个迁移二选一执行，无需重复执行原脚本。
-- 保留原迁移的执行顺序与事务边界；仅可见性迁移位于 BEGIN/COMMIT 内。
-- 执行前备份 skill_grants 及 USERS_GRANTS Skill 的原可见性；后端发版前执行。
-- Skill 收藏与使用记录表的历史依赖见 V020__skill_favorites_and_usage_events.sql。

-- Source: apps/backend/sql/migrations/simplify_skill_visibility_levels.sql
BEGIN;

-- 历史部门级（USERS_GRANTS）升级为组织级；个人级（PRIVATE）保持不变。
UPDATE public.skills
SET visibility = 'PUBLIC',
    updated_at = NOW()
WHERE UPPER(COALESCE(visibility, 'PRIVATE')) = 'USERS_GRANTS';

DELETE FROM public.skill_grants;

DO $$
DECLARE
    constraint_name text;
BEGIN
    FOR constraint_name IN
        SELECT con.conname
        FROM pg_constraint con
        JOIN pg_class rel ON rel.oid = con.conrelid
        JOIN pg_namespace nsp ON nsp.oid = rel.relnamespace
        WHERE nsp.nspname = 'public'
          AND rel.relname = 'skills'
          AND con.contype = 'c'
          AND pg_get_constraintdef(con.oid) ILIKE '%visibility%'
    LOOP
        EXECUTE format('ALTER TABLE public.skills DROP CONSTRAINT %I', constraint_name);
    END LOOP;
END $$;

ALTER TABLE public.skills
    ADD CONSTRAINT skills_visibility_check
    CHECK (visibility IN ('PRIVATE', 'PUBLIC'));

COMMIT;

-- Source: scripts/sql/V033__agent_skill_disabled.sql
-- Keep existing Agent Skill bindings enabled by default.
ALTER TABLE public.agent_skill_bindings
    ADD COLUMN IF NOT EXISTS disabled boolean NOT NULL DEFAULT false;

-- Source: scripts/sql/V030__agent_catalog_metadata.sql
-- AgentHub 列表展示与调用统计字段。
ALTER TABLE public.agents
    ADD COLUMN IF NOT EXISTS scene VARCHAR(64) NOT NULL DEFAULT '其他',
    ADD COLUMN IF NOT EXISTS version VARCHAR(32) NOT NULL DEFAULT '0.0.1',
    ADD COLUMN IF NOT EXISTS call_count BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS favorite_count BIGINT NOT NULL DEFAULT 0;

-- Source: scripts/sql/V031__agent_favorites.sql
CREATE TABLE IF NOT EXISTS public.agent_favorites (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    agent_id UUID NOT NULL REFERENCES public.agents(id) ON DELETE CASCADE,
    user_id UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (user_id, agent_id)
);

CREATE INDEX IF NOT EXISTS idx_agent_favorites_agent_id ON public.agent_favorites(agent_id);
CREATE INDEX IF NOT EXISTS idx_agent_favorites_user_id ON public.agent_favorites(user_id);
