-- Local artifact metadata only. File bytes remain on the user's device.
CREATE TABLE IF NOT EXISTS local_conversation_artifacts (
    id UUID PRIMARY KEY,
    user_id UUID NOT NULL,
    work_item_id UUID NOT NULL,
    requirement_id UUID NOT NULL,
    gateway_id UUID NOT NULL REFERENCES local_gateway_devices(id),
    file_path TEXT NOT NULL CHECK (left(file_path, 1) = '/'),
    path_hash CHAR(64) NOT NULL,
    -- One entry per conversation, retaining its latest Run/evidence identity.
    sources JSONB NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(sources) = 'object'),
    status VARCHAR(16) NOT NULL DEFAULT 'unpublished' CHECK (status IN ('unpublished','published')),
    last_published_artifact_id UUID,
    published_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (user_id, work_item_id, gateway_id, path_hash),
    CHECK ((status = 'unpublished' AND published_at IS NULL AND last_published_artifact_id IS NULL)
        OR (status = 'published' AND published_at IS NOT NULL AND last_published_artifact_id IS NOT NULL))
);
CREATE INDEX IF NOT EXISTS idx_local_artifacts_task_status
    ON local_conversation_artifacts(user_id, work_item_id, status, updated_at DESC, id);
CREATE INDEX IF NOT EXISTS idx_local_artifacts_sources
    ON local_conversation_artifacts USING GIN(sources);
