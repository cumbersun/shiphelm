CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE IF NOT EXISTS public.storage_objects (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    provider VARCHAR(32) NOT NULL DEFAULT 's3',
    bucket TEXT NOT NULL,
    object_key TEXT NOT NULL,
    region VARCHAR(64),
    content_type TEXT,
    size_bytes BIGINT,
    checksum TEXT,
    status VARCHAR(32) NOT NULL DEFAULT 'ACTIVE',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_by TEXT,
    updated_by TEXT,
    deleted_at TIMESTAMPTZ,
    extra JSONB NOT NULL DEFAULT '{}'::jsonb,
    CONSTRAINT storage_objects_status_check CHECK (status IN ('PENDING', 'ACTIVE', 'ORPHAN', 'CORRUPTED', 'DELETED', 'deleted', 'DRAFT', 'draft'))
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_storage_objects_bucket_key
    ON public.storage_objects (bucket, object_key);

CREATE INDEX IF NOT EXISTS idx_storage_objects_active_prefix
    ON public.storage_objects (bucket, object_key)
    WHERE status = 'ACTIVE' AND deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_storage_objects_draft_cleanup
    ON public.storage_objects (created_at)
    WHERE lower(status) = 'draft' AND deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS public.activity_attachments (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    item_type VARCHAR(32) NOT NULL,
    item_id TEXT NOT NULL,
    storage_object_id UUID REFERENCES public.storage_objects(id),
    file_name TEXT NOT NULL,
    file_url TEXT NOT NULL,
    file_size BIGINT NOT NULL DEFAULT 0,
    content_type TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_by TEXT NOT NULL,
    deleted_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_activity_attachments_item
    ON public.activity_attachments (item_type, item_id, created_at)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_activity_attachments_storage_object
    ON public.activity_attachments (storage_object_id)
    WHERE deleted_at IS NULL;
