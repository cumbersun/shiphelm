BEGIN;


ALTER TABLE public.vibe_share_attachments
    ALTER COLUMN topic_id DROP NOT NULL;

ALTER TABLE public.vibe_share_attachments
    ADD COLUMN IF NOT EXISTS space_id UUID NULL,
    ADD COLUMN IF NOT EXISTS draft_key VARCHAR(128) NULL;

ALTER TABLE public.vibe_share_attachments
    ALTER COLUMN space_id DROP NOT NULL;

ALTER TABLE public.vibe_share_attachments
    DROP CONSTRAINT IF EXISTS ck_vibe_share_attachment_pre_upload_scope;

ALTER TABLE public.vibe_share_attachments
    ADD CONSTRAINT ck_vibe_share_attachment_pre_upload_scope CHECK (
        topic_id IS NOT NULL
        OR NULLIF(BTRIM(draft_key), '') IS NOT NULL
    );

CREATE INDEX IF NOT EXISTS idx_vibe_share_attachments_pre_upload
    ON public.vibe_share_attachments (space_id, draft_key, created_by, created_at DESC)
    WHERE topic_id IS NULL AND deleted_at IS NULL;

COMMIT;
