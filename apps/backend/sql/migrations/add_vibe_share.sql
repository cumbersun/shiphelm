-- REQ-3486 VibeShare schema migration
-- Extracted from the reviewed backend technical plan.
BEGIN;

CREATE TABLE IF NOT EXISTS public.vibe_share_topics (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    space_id UUID NULL REFERENCES public.spaces(id),
    title VARCHAR(100) NOT NULL,
    function_key VARCHAR(32) NULL,
    share_category VARCHAR(32) NULL,
    duration_minutes INTEGER NOT NULL DEFAULT 20,
    share_date DATE NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'draft',
    is_codrive_integrated BOOLEAN NOT NULL DEFAULT FALSE,
    is_delivered BOOLEAN NOT NULL DEFAULT FALSE,
    needs_follow_up BOOLEAN NOT NULL DEFAULT FALSE,
    is_visible BOOLEAN NOT NULL DEFAULT TRUE,
    created_by UUID NOT NULL,
    updated_by UUID NOT NULL,
    version BIGINT NOT NULL DEFAULT 1,
    submitted_at TIMESTAMPTZ NULL,
    archived_at TIMESTAMPTZ NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT ck_vibe_share_topic_title_not_blank CHECK (length(btrim(title)) > 0),
    CONSTRAINT ck_vibe_share_topic_duration_positive CHECK (duration_minutes > 0),
    CONSTRAINT ck_vibe_share_topic_status CHECK (status IN ('draft', 'submitted', 'archived')),
    CONSTRAINT ck_vibe_share_topic_category CHECK (share_category IS NULL OR share_category IN ('internal_efficiency', 'ai_product', 'codrive'))
);
CREATE INDEX IF NOT EXISTS idx_vibe_share_topics_space_date
    ON public.vibe_share_topics (space_id, share_date DESC, created_at DESC, id);
CREATE INDEX IF NOT EXISTS idx_vibe_share_topics_space_visible
    ON public.vibe_share_topics (space_id, is_visible, share_date DESC, created_at DESC, id);
CREATE INDEX IF NOT EXISTS idx_vibe_share_topics_public_date
    ON public.vibe_share_topics (space_id, share_date DESC, created_at DESC, id)
    WHERE status = 'submitted' AND is_visible = TRUE;
CREATE INDEX IF NOT EXISTS idx_vibe_share_topics_public_function_date
    ON public.vibe_share_topics (space_id, function_key, share_date DESC, created_at DESC, id)
    WHERE status = 'submitted' AND is_visible = TRUE;
CREATE INDEX IF NOT EXISTS idx_vibe_share_topics_public_category_date
    ON public.vibe_share_topics (space_id, share_category, share_date DESC, created_at DESC, id)
    WHERE status = 'submitted' AND is_visible = TRUE;
CREATE INDEX IF NOT EXISTS idx_vibe_share_topics_creator
    ON public.vibe_share_topics (space_id, created_by, status, updated_at DESC, id);
CREATE INDEX IF NOT EXISTS idx_vibe_share_topics_title_trgm
    ON public.vibe_share_topics USING gin (lower(title) gin_trgm_ops)
    WHERE status <> 'archived';

CREATE TABLE IF NOT EXISTS public.vibe_share_topic_users (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    topic_id UUID NOT NULL REFERENCES public.vibe_share_topics(id) ON DELETE CASCADE,
    user_id UUID NOT NULL,
    display_name VARCHAR(128) NOT NULL,
    sort_order INTEGER NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (topic_id, sort_order),
    UNIQUE (topic_id, user_id)
);
CREATE INDEX IF NOT EXISTS idx_vibe_share_topic_users_topic
    ON public.vibe_share_topic_users (topic_id, sort_order);
CREATE INDEX IF NOT EXISTS idx_vibe_share_topic_users_user_topic
    ON public.vibe_share_topic_users (user_id, topic_id);
CREATE INDEX IF NOT EXISTS idx_vibe_share_topic_users_display_name_trgm
    ON public.vibe_share_topic_users USING gin (lower(display_name) gin_trgm_ops);

CREATE TABLE IF NOT EXISTS public.vibe_share_materials (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    topic_id UUID NOT NULL REFERENCES public.vibe_share_topics(id) ON DELETE CASCADE,
    material_url TEXT NULL,
    description TEXT NULL,
    parsed_title TEXT NULL,
    provider VARCHAR(32) NOT NULL DEFAULT 'unknown',
    title_status VARCHAR(24) NOT NULL DEFAULT 'pending',
    parse_error_code VARCHAR(64) NULL,
    parsed_at TIMESTAMPTZ NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT ck_vibe_share_material_has_content CHECK (
        NULLIF(btrim(material_url), '') IS NOT NULL OR NULLIF(btrim(description), '') IS NOT NULL
    )
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_vibe_share_material_topic
    ON public.vibe_share_materials (topic_id);

CREATE TABLE IF NOT EXISTS public.vibe_share_attachments (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    topic_id UUID NOT NULL REFERENCES public.vibe_share_topics(id) ON DELETE CASCADE,
    storage_object_id UUID NULL,
    file_name TEXT NOT NULL,
    content_type VARCHAR(128) NOT NULL,
    size_bytes BIGINT NOT NULL,
    object_key TEXT NOT NULL,
    upload_status VARCHAR(24) NOT NULL DEFAULT 'pending',
    failure_code VARCHAR(64) NULL,
    created_by UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMPTZ NULL,
    CONSTRAINT ck_vibe_share_attachment_size CHECK (size_bytes > 0 AND size_bytes <= 52428800),
    CONSTRAINT ck_vibe_share_attachment_status CHECK (upload_status IN ('pending', 'ready', 'failed', 'deleted'))
);
CREATE INDEX IF NOT EXISTS idx_vibe_share_attachments_topic
    ON public.vibe_share_attachments (topic_id, upload_status, created_at DESC)
    WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_vibe_share_attachments_storage_object
    ON public.vibe_share_attachments (storage_object_id)
    WHERE storage_object_id IS NOT NULL AND deleted_at IS NULL;
-- Ready attachments must always point at the durable storage metadata row and key.
ALTER TABLE public.vibe_share_attachments
    DROP CONSTRAINT IF EXISTS ck_vibe_share_attachment_ready_storage;
ALTER TABLE public.vibe_share_attachments
    ADD CONSTRAINT ck_vibe_share_attachment_ready_storage CHECK (
        upload_status <> 'ready' OR (storage_object_id IS NOT NULL AND NULLIF(btrim(object_key), '') IS NOT NULL)
    );
CREATE INDEX IF NOT EXISTS idx_vibe_share_attachments_ready
    ON public.vibe_share_attachments (topic_id, created_at DESC, id)
    WHERE deleted_at IS NULL AND upload_status = 'ready' AND storage_object_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS public.vibe_share_sessions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    space_id UUID NULL REFERENCES public.spaces(id),
    session_no INTEGER NOT NULL,
    share_date DATE NOT NULL,
    archive_status VARCHAR(24) NOT NULL DEFAULT 'active',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (space_id, session_no),
    UNIQUE (space_id, share_date),
    CONSTRAINT ck_vibe_share_session_archive CHECK (archive_status IN ('active', 'pending_archive', 'archived'))
);
CREATE INDEX IF NOT EXISTS idx_vibe_share_sessions_space_date
    ON public.vibe_share_sessions (space_id, share_date DESC);

CREATE TABLE IF NOT EXISTS public.vibe_share_session_items (
    session_id UUID NOT NULL REFERENCES public.vibe_share_sessions(id) ON DELETE CASCADE,
    topic_id UUID NOT NULL REFERENCES public.vibe_share_topics(id) ON DELETE CASCADE,
    sort_order INTEGER NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (session_id, sort_order),
    UNIQUE (topic_id)
);
CREATE INDEX IF NOT EXISTS idx_vibe_share_session_items_topic
    ON public.vibe_share_session_items (topic_id);

CREATE TABLE IF NOT EXISTS public.vibe_share_session_docs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id UUID NOT NULL REFERENCES public.vibe_share_sessions(id) ON DELETE CASCADE,
    doc_type VARCHAR(32) NOT NULL DEFAULT 'meeting_video',
    doc_name TEXT NOT NULL DEFAULT '本期会议视频',
    doc_url TEXT NOT NULL,
    created_by UUID NOT NULL,
    updated_by UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (session_id, doc_type),
    CONSTRAINT ck_vibe_share_doc_type CHECK (doc_type IN ('meeting_video'))
);

CREATE TABLE IF NOT EXISTS public.vibe_share_copywriting (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id UUID NOT NULL REFERENCES public.vibe_share_sessions(id) ON DELETE CASCADE,
    copy_type VARCHAR(32) NOT NULL,
    generated_text TEXT NOT NULL DEFAULT '',
    edited_text TEXT NULL,
    updated_by UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (session_id, copy_type),
    CONSTRAINT ck_vibe_share_copy_type CHECK (copy_type IN ('pre_notice', 'post_todo'))
);

CREATE INDEX IF NOT EXISTS idx_vibe_share_copywriting_session
    ON public.vibe_share_copywriting (session_id, copy_type);

-- Incremental cleanup folded into the release script.
DROP INDEX IF EXISTS public.idx_vibe_share_topic_users_display_name_trgm;
ALTER TABLE public.vibe_share_topics ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ NULL;
COMMENT ON COLUMN public.vibe_share_topics.deleted_at IS 'Soft deletion timestamp; deleted topics are excluded from public queries.';
CREATE INDEX IF NOT EXISTS idx_vibe_share_topics_active_space_date
    ON public.vibe_share_topics (space_id, share_date DESC, updated_at DESC, id)
    WHERE deleted_at IS NULL;

-- Existing rows remain NULL; submit flow should populate submitted_at on first formal submission.
COMMENT ON COLUMN public.vibe_share_topics.submitted_at IS 'Timestamp of first formal submission.';

COMMIT;
