BEGIN;
ALTER TABLE public.vibe_share_topics
    ADD COLUMN IF NOT EXISTS legacy_source VARCHAR(64),
    ADD COLUMN IF NOT EXISTS legacy_source_id VARCHAR(255),
    ADD COLUMN IF NOT EXISTS legacy_payload JSONB;
CREATE UNIQUE INDEX IF NOT EXISTS uq_vibe_share_topics_legacy_source
    ON public.vibe_share_topics (space_id, legacy_source, legacy_source_id)
    WHERE legacy_source IS NOT NULL AND legacy_source_id IS NOT NULL AND deleted_at IS NULL;
COMMIT;
