ALTER TABLE request_events
    ADD COLUMN IF NOT EXISTS user_id TEXT,
    ADD COLUMN IF NOT EXISTS username TEXT,
    ADD COLUMN IF NOT EXISTS operation_id TEXT;

ALTER TABLE nexus_outbox
    ADD COLUMN IF NOT EXISTS dedupe_key TEXT NOT NULL DEFAULT '';

CREATE UNIQUE INDEX IF NOT EXISTS uq_nexus_outbox_dedupe_key
    ON nexus_outbox (dedupe_key)
    WHERE dedupe_key <> '';

CREATE INDEX IF NOT EXISTS idx_request_events_env_status_id
    ON request_events (env, status, id);
