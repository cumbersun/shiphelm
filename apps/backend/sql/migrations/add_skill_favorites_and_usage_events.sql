-- SkillHub 收藏关系与执行页明确选择事件。
-- 收藏按用户 + Skill 幂等；使用事件按任务 + Skill 幂等。

CREATE TABLE IF NOT EXISTS public.skill_favorites (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    skill_id    UUID NOT NULL REFERENCES public.skills (id),
    user_id     UUID NOT NULL REFERENCES public.users (id),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (user_id, skill_id)
);

CREATE INDEX IF NOT EXISTS idx_skill_favorites_user_created
    ON public.skill_favorites (user_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_skill_favorites_skill
    ON public.skill_favorites (skill_id);

CREATE TABLE IF NOT EXISTS public.skill_usage_events (
    id                   UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    task_id              UUID NOT NULL REFERENCES public.requirement_tasks (id),
    user_id              UUID NOT NULL REFERENCES public.users (id),
    skill_id             UUID NOT NULL REFERENCES public.skills (id),
    template_node_id     UUID REFERENCES public.requirement_template_nodes (id),
    requirement_node_id  UUID NOT NULL REFERENCES public.requirement_nodes (id),
    work_item_id         UUID REFERENCES public.work_items (id),
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (task_id, skill_id)
);

CREATE INDEX IF NOT EXISTS idx_skill_usage_user_template_skill
    ON public.skill_usage_events (user_id, template_node_id, skill_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_skill_usage_user_runtime_skill
    ON public.skill_usage_events (user_id, requirement_node_id, skill_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_skill_usage_skill_created
    ON public.skill_usage_events (skill_id, created_at DESC);
