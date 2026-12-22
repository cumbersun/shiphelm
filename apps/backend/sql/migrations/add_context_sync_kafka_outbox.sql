-- Backend -> Data Platform Context file async publisher failure retry.
--
-- Normal file creates/updates/deletes enter the Backend in-memory queue after
-- commit. This table is written only when asynchronous delivery
-- fails; the periodic retry worker deletes the row after a successful retry.
-- It never stores file bodies, S3 credentials, ACL data, or business content.
--
-- This first-release migration declares the final schema directly and contains
-- no historical-row backfill DML or legacy-object cleanup.
-- If a DBA/migration role executes it, grant the Backend runtime role SELECT,
-- INSERT, UPDATE and DELETE on context_sync_publish_jobs separately.

BEGIN;

CREATE TABLE IF NOT EXISTS public.context_sync_publish_jobs (
    object_type     VARCHAR(32)  NOT NULL,
    object_id       TEXT         NOT NULL,
    event_id        UUID         NOT NULL DEFAULT gen_random_uuid(),
    occurred_at     TIMESTAMPTZ  NOT NULL DEFAULT now(),
    generation      BIGINT       NOT NULL DEFAULT 1,
    status          VARCHAR(16)  NOT NULL DEFAULT 'PENDING',
    attempts        INTEGER      NOT NULL DEFAULT 0,
    available_at    TIMESTAMPTZ  NOT NULL DEFAULT now(),
    locked_until    TIMESTAMPTZ,
    last_error_code VARCHAR(160) NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ  NOT NULL DEFAULT now(),
    PRIMARY KEY (object_type, object_id),
    CONSTRAINT chk_context_sync_publish_object_type
        CHECK (object_type IN ('task_artifact', 'requirement_asset')),
    CONSTRAINT chk_context_sync_publish_status
        CHECK (status IN ('PENDING', 'PROCESSING')),
    CONSTRAINT chk_context_sync_publish_generation CHECK (generation > 0),
    CONSTRAINT chk_context_sync_publish_attempts CHECK (attempts >= 0)
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_context_sync_publish_jobs_event_id
    ON public.context_sync_publish_jobs(event_id);

CREATE INDEX IF NOT EXISTS idx_context_sync_publish_jobs_due
    ON public.context_sync_publish_jobs(status, available_at, updated_at);

COMMIT;
