-- REQ-6493: persist Lark Task UI completion/reopen notifications for readback.
CREATE TABLE IF NOT EXISTS lark_abee_group_todo_task_status_events (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    environment varchar(32) NOT NULL,
    app_id varchar(128) NOT NULL,
    event_id varchar(128) NOT NULL,
    task_guid varchar(128) NOT NULL,
    trigger_type varchar(16) NOT NULL CHECK (trigger_type IN ('WEBHOOK', 'RECONCILE')),
    object_type smallint CHECK (object_type IS NULL OR object_type IN (5, 6)),
    status varchar(16) NOT NULL DEFAULT 'PENDING'
        CHECK (status IN ('PENDING', 'PROCESSING', 'RETRY', 'UNVERIFIED', 'OBSERVED', 'IGNORED')),
    claim_token uuid,
    locked_until timestamptz,
    available_at timestamptz NOT NULL DEFAULT now(),
    attempt_count integer NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
    observed_status varchar(16) CHECK (observed_status IS NULL OR observed_status IN ('todo', 'done')),
    remote_updated_at timestamptz,
    remote_completed_at timestamptz,
    checked_at timestamptz,
    last_error_code varchar(64) NOT NULL DEFAULT '' CHECK (last_error_code ~ '^[A-Z0-9_]{0,64}$'),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (environment, app_id, event_id),
    CHECK (
        (status = 'PROCESSING' AND claim_token IS NOT NULL AND locked_until IS NOT NULL)
        OR (status <> 'PROCESSING' AND claim_token IS NULL AND locked_until IS NULL)
    ),
    CHECK (remote_completed_at IS NULL OR observed_status = 'done')
);
CREATE INDEX IF NOT EXISTS idx_lark_abee_task_status_events_pending
    ON lark_abee_group_todo_task_status_events(environment, app_id, available_at, created_at)
    WHERE status IN ('PENDING', 'RETRY', 'PROCESSING');
CREATE INDEX IF NOT EXISTS idx_lark_abee_task_status_events_task_checked
    ON lark_abee_group_todo_task_status_events(environment, app_id, task_guid, checked_at DESC);
COMMENT ON TABLE lark_abee_group_todo_task_status_events IS
    'Durable webhook or periodic reconciliation triggers. Event payload never supplies Task status truth';
