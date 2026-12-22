-- Epic 4 attachment bindings and orphan cleanup support.
CREATE TABLE IF NOT EXISTS activity_attachments (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    item_type varchar(32) NOT NULL,
    item_id uuid NOT NULL,
    storage_object_id uuid NULL REFERENCES storage_objects(id),
    file_name varchar(255) NOT NULL,
    file_url text NOT NULL,
    file_size bigint NOT NULL DEFAULT 0,
    content_type varchar(128) NOT NULL DEFAULT 'application/octet-stream',
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by uuid NOT NULL,
    deleted_at timestamptz NULL
);

CREATE INDEX IF NOT EXISTS idx_activity_attachments_item
    ON activity_attachments (item_type, item_id) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_activity_attachments_storage
    ON activity_attachments (storage_object_id) WHERE deleted_at IS NULL;

-- Draft rows are created by pre-upload and are promoted to ACTIVE when linked
-- to an activity item. The partial index keeps orphan scans bounded.
CREATE INDEX IF NOT EXISTS idx_storage_objects_draft_created
    ON storage_objects (created_at) WHERE lower(status) = 'draft' AND deleted_at IS NULL;
