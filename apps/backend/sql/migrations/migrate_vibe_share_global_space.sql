BEGIN;

-- A wildcard VibeShare record is stored without a space association.
ALTER TABLE public.vibe_share_topics
    ALTER COLUMN space_id DROP NOT NULL;

ALTER TABLE public.vibe_share_sessions
    ALTER COLUMN space_id DROP NOT NULL;

CREATE UNIQUE INDEX IF NOT EXISTS uq_vibe_share_sessions_global_no
    ON public.vibe_share_sessions (session_no)
    WHERE space_id IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS uq_vibe_share_sessions_global_date
    ON public.vibe_share_sessions (share_date)
    WHERE space_id IS NULL;

COMMIT;
