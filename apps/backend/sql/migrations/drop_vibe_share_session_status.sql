BEGIN;

ALTER TABLE public.vibe_share_sessions
    DROP COLUMN IF EXISTS status;

COMMIT;
