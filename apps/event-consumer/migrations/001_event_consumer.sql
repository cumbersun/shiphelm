-- Event Consumer storage. The worker and backend currently share the same
-- PostgreSQL database, so request_events is created here as the input log.

CREATE TABLE IF NOT EXISTS request_events (
    id            BIGSERIAL PRIMARY KEY,
    request_id    UUID NOT NULL UNIQUE,
    trace_id      TEXT NOT NULL,
    env           TEXT NOT NULL DEFAULT 'default',
    method        TEXT NOT NULL,
    path          TEXT NOT NULL,
    request_body  JSONB,
    response_body JSONB,
    status_code   INTEGER,
    status        TEXT NOT NULL DEFAULT 'completed',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    completed_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_request_events_env_status_id
    ON request_events (env, status, id);

CREATE TABLE IF NOT EXISTS consumer_offsets (
    group_name TEXT NOT NULL,
    resource   TEXT NOT NULL,
    env        TEXT NOT NULL DEFAULT 'default',
    offset_id  BIGINT NOT NULL DEFAULT 0,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (group_name, resource, env)
);

CREATE TABLE IF NOT EXISTS retry_queue (
    id               BIGSERIAL PRIMARY KEY,
    request_event_id BIGINT NOT NULL REFERENCES request_events(id) ON DELETE CASCADE,
    env              TEXT NOT NULL DEFAULT 'default',
    error_msg        TEXT,
    retry_count      INTEGER NOT NULL DEFAULT 0,
    max_retries      INTEGER NOT NULL DEFAULT 5,
    next_retry_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (request_event_id, env)
);

CREATE INDEX IF NOT EXISTS idx_retry_queue_env_next
    ON retry_queue (env, next_retry_at, retry_count);

CREATE TABLE IF NOT EXISTS nexus_outbox (
    id                BIGSERIAL PRIMARY KEY,
    event_id          UUID NOT NULL UNIQUE,
    request_event_id  BIGINT REFERENCES request_events(id) ON DELETE SET NULL,
    event_type        TEXT NOT NULL,
    aggregate_type    TEXT NOT NULL,
    aggregate_id      TEXT NOT NULL,
    object_type       TEXT NOT NULL DEFAULT '',
    object_id         TEXT NOT NULL DEFAULT '',
    aggregate_version BIGINT NOT NULL DEFAULT 0,
    scope_type        TEXT NOT NULL DEFAULT '',
    scope_id          TEXT NOT NULL DEFAULT '',
    payload           JSONB NOT NULL,
    payload_hash      TEXT NOT NULL DEFAULT '',
    status            TEXT NOT NULL DEFAULT 'pending',
    lane              TEXT NOT NULL DEFAULT 'default',
    trace_id          TEXT,
    correlation_id    TEXT,
    occurred_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    available_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    dispatched_at     TIMESTAMPTZ,
    retry_count       INTEGER NOT NULL DEFAULT 0,
    next_retry_at     TIMESTAMPTZ,
    last_error        TEXT NOT NULL DEFAULT ''
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_nexus_outbox_dispatch
    ON nexus_outbox (
        event_type,
        aggregate_type,
        aggregate_id,
        aggregate_version,
        lane,
        payload_hash
    );

CREATE INDEX IF NOT EXISTS idx_nexus_outbox_pending
    ON nexus_outbox (status, available_at, next_retry_at);

CREATE INDEX IF NOT EXISTS idx_nexus_outbox_aggregate
    ON nexus_outbox (aggregate_type, aggregate_id, occurred_at DESC);

CREATE INDEX IF NOT EXISTS idx_nexus_outbox_request_event
    ON nexus_outbox (request_event_id);

CREATE TABLE IF NOT EXISTS backfill_progress (
    resource        TEXT PRIMARY KEY,
    last_scan_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    status          TEXT NOT NULL DEFAULT 'pending',
    processed_count BIGINT NOT NULL DEFAULT 0,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
