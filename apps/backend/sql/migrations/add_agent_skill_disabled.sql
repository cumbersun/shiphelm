-- Keep existing Agent Skill bindings enabled by default.
ALTER TABLE public.agent_skill_bindings
    ADD COLUMN IF NOT EXISTS disabled boolean NOT NULL DEFAULT false;
