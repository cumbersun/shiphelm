-- Data Platform 本地 Mock 所需的最小 PostgreSQL 结构。
-- 仅覆盖 Context 文件消费回源 SQL 实际访问的列，不替代 Backend 完整业务库迁移。

CREATE EXTENSION IF NOT EXISTS "pgcrypto";

CREATE TABLE IF NOT EXISTS work_items (
    id              uuid        PRIMARY KEY,
    requirement_id  uuid        NOT NULL,
    deleted_at      timestamptz
);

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
    created_by    uuid,
    updated_by    uuid,
    deleted_at    timestamptz,
    extra         jsonb        NOT NULL DEFAULT '{}'::jsonb,
    UNIQUE (bucket, object_key)
);

CREATE TABLE IF NOT EXISTS task_artifacts (
    id                  uuid         PRIMARY KEY DEFAULT gen_random_uuid(),
    task_id             uuid,
    requirement_node_id uuid,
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
    created_by          uuid,
    updated_by          uuid,
    deleted_at          timestamptz,
    extra               jsonb        NOT NULL DEFAULT '{}'::jsonb,
    work_item_id        uuid,
    artifact_type       varchar(16)  NOT NULL DEFAULT 'FINAL',
    artifact_kind       varchar(16)  NOT NULL DEFAULT 'FILE',
    source_url          text
);

CREATE INDEX IF NOT EXISTS idx_local_mock_storage_status
    ON storage_objects (status) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_local_mock_task_artifact_source
    ON task_artifacts (storage_object_id, status) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_local_mock_task_artifact_work_item
    ON task_artifacts (work_item_id);

