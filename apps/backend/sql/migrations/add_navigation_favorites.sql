CREATE TABLE IF NOT EXISTS public.navigation_favorites (
    id UUID PRIMARY KEY,
    user_id UUID NOT NULL,
    target_type VARCHAR(40) NOT NULL,
    target_id VARCHAR(128),
    page_key VARCHAR(128),
    space_id UUID,
    title_snapshot VARCHAR(255) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_used_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT fk_navigation_favorites_user
        FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT fk_navigation_favorites_space
        FOREIGN KEY (space_id) REFERENCES public.spaces(id) ON DELETE CASCADE,
    CONSTRAINT ck_navigation_favorites_target
        CHECK (NULLIF(target_id, '') IS NOT NULL OR NULLIF(page_key, '') IS NOT NULL)
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_navigation_favorites_target
    ON public.navigation_favorites (
        user_id,
        target_type,
        COALESCE(target_id, ''),
        COALESCE(page_key, ''),
        COALESCE(space_id::TEXT, '')
    );

CREATE INDEX IF NOT EXISTS idx_navigation_favorites_user_last_used
    ON public.navigation_favorites (user_id, last_used_at DESC);
