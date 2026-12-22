CREATE TABLE IF NOT EXISTS public.agent_favorites (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    agent_id UUID NOT NULL REFERENCES public.agents(id) ON DELETE CASCADE,
    user_id UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (user_id, agent_id)
);

CREATE INDEX IF NOT EXISTS idx_agent_favorites_agent_id ON public.agent_favorites(agent_id);
CREATE INDEX IF NOT EXISTS idx_agent_favorites_user_id ON public.agent_favorites(user_id);
