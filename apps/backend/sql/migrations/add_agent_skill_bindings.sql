-- Agent ↔ Skill 绑定表
-- 代码引用：
--   apps/backend/internal/handler/agent_handler.go (agentSkillBindingRow / TableName "agent_skill_bindings")
--   apps/backend/internal/logic/inner_task_components_logic.go
-- 此前仓库缺少对应迁移（既无 SQL 也无 AutoMigrate），本地库无此表，
-- 导致 GET /api/agents/:id/skills 报 relation "agent_skill_bindings" does not exist (42P01)。
--
-- 类型说明：agent_id 对齐 agents.id（character varying），skill_id 亦用 varchar，
-- 由 GORM 传字符串、Postgres 按列推断，避免 uuid = text 的算子缺失问题。

CREATE TABLE IF NOT EXISTS public.agent_skill_bindings (
    id          VARCHAR(64) PRIMARY KEY,
    agent_id    VARCHAR(64) NOT NULL,
    skill_id    VARCHAR(64) NOT NULL,
    skill_key   VARCHAR(255) NOT NULL DEFAULT '',
    sort_order  INT NOT NULL DEFAULT 0,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at  TIMESTAMPTZ
);

-- 按 agent 查询绑定（ListAgentSkills：where deleted_at is null and agent_id = ? order by sort_order）
CREATE INDEX IF NOT EXISTS idx_agent_skill_bindings_agent
    ON public.agent_skill_bindings (agent_id, sort_order)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_agent_skill_bindings_skill
    ON public.agent_skill_bindings (skill_id)
    WHERE deleted_at IS NULL;
