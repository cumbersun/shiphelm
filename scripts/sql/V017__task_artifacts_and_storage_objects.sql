-- Object storage metadata + task artifact bindings (card detail / task materials API)

CREATE TABLE IF NOT EXISTS storage_objects (
    id            uuid         PRIMARY KEY DEFAULT gen_random_uuid(),
    provider      varchar(32)  NOT NULL,
    bucket        text         NOT NULL,
    object_key    text         NOT NULL,
    region        text,
    content_type  varchar(128),
    size_bytes    bigint,
    checksum      varchar(128),
    status        varchar(32)  NOT NULL DEFAULT 'ACTIVE',
    created_at    timestamptz  NOT NULL DEFAULT now(),
    updated_at    timestamptz  NOT NULL DEFAULT now(),
    created_by    uuid         REFERENCES users (id),
    updated_by    uuid         REFERENCES users (id),
    deleted_at    timestamptz,
    extra         jsonb        NOT NULL DEFAULT '{}'::jsonb,
    UNIQUE (bucket, object_key)
);

CREATE INDEX IF NOT EXISTS idx_storage_objects_status ON storage_objects (status);
CREATE INDEX IF NOT EXISTS idx_storage_objects_deleted ON storage_objects (deleted_at);

CREATE TABLE IF NOT EXISTS task_artifacts (
    id                  uuid         PRIMARY KEY DEFAULT gen_random_uuid(),
    task_id             uuid         NOT NULL REFERENCES requirement_tasks (id),
    requirement_node_id uuid         NOT NULL REFERENCES requirement_nodes (id),
    storage_object_id   uuid         NOT NULL REFERENCES storage_objects (id),
    format              varchar(32)  NOT NULL,
    mime_type           varchar(128) NOT NULL,
    file_name           varchar(512),
    title               varchar(512),
    size_bytes          bigint,
    checksum_sha256     varchar(128),
    status              varchar(32)  NOT NULL DEFAULT 'ACTIVE',
    created_at          timestamptz  NOT NULL DEFAULT now(),
    updated_at          timestamptz  NOT NULL DEFAULT now(),
    created_by          uuid         REFERENCES users (id),
    updated_by          uuid         REFERENCES users (id),
    deleted_at          timestamptz,
    extra               jsonb        NOT NULL DEFAULT '{}'::jsonb
);

CREATE INDEX IF NOT EXISTS idx_task_artifacts_task ON task_artifacts (task_id);
CREATE INDEX IF NOT EXISTS idx_task_artifacts_node ON task_artifacts (requirement_node_id);
CREATE INDEX IF NOT EXISTS idx_task_artifacts_storage ON task_artifacts (storage_object_id);
CREATE INDEX IF NOT EXISTS idx_task_artifacts_status ON task_artifacts (status);
CREATE INDEX IF NOT EXISTS idx_task_artifacts_deleted ON task_artifacts (deleted_at);
