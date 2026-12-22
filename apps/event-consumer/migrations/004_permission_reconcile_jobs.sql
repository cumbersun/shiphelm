CREATE TABLE IF NOT EXISTS permission_reconcile_jobs (
    env              TEXT NOT NULL,
    generation       TEXT NOT NULL,
    status           TEXT NOT NULL,
    lease_owner      TEXT,
    lease_until      TIMESTAMPTZ,
    group_cursor     TEXT NOT NULL DEFAULT '',
    user_cursor      TEXT NOT NULL DEFAULT '',
    groups_processed BIGINT NOT NULL DEFAULT 0,
    users_processed  BIGINT NOT NULL DEFAULT 0,
    last_error       TEXT NOT NULL DEFAULT '',
    started_at       TIMESTAMPTZ,
    completed_at     TIMESTAMPTZ,
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (env, generation),
    CONSTRAINT ck_permission_reconcile_jobs_status
        CHECK (status IN ('pending', 'running', 'completed', 'failed'))
);
