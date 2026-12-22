-- Source failures are durable work, separate from completed inference windows.
CREATE TABLE IF NOT EXISTS lark_abee_group_todo_resource_retries (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    environment text NOT NULL,
    app_id text NOT NULL,
    chat_id text NOT NULL,
    membership_generation integer NOT NULL CHECK (membership_generation > 0),
    run_kind text NOT NULL CHECK (run_kind IN ('daily', 'debug')),
    debug_run_id text NOT NULL DEFAULT '',
    window_start timestamptz NOT NULL,
    window_end timestamptz NOT NULL CHECK (window_end > window_start),
    failed_sources jsonb NOT NULL CHECK (jsonb_typeof(failed_sources) = 'object'),
    failure_history jsonb NOT NULL DEFAULT '{}'::jsonb,
    status text NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING','RESOLVED')),
    attempt_count integer NOT NULL DEFAULT 0,
    next_retry_at timestamptz NOT NULL DEFAULT now(),
    locked_until timestamptz,
    last_error_code text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (environment,app_id,chat_id,membership_generation,run_kind,debug_run_id,window_start,window_end),
    CHECK ((run_kind = 'daily' AND debug_run_id = '') OR (run_kind = 'debug' AND debug_run_id <> ''))
);
CREATE INDEX IF NOT EXISTS idx_abee_todo_resource_retry_due
ON lark_abee_group_todo_resource_retries(environment,app_id,run_kind,debug_run_id,next_retry_at)
WHERE status='PENDING';

ALTER TABLE lark_abee_group_todo_runs ADD COLUMN IF NOT EXISTS resource_partition jsonb NOT NULL DEFAULT '{}'::jsonb;

ALTER TABLE lark_abee_group_todo_resource_retries ADD COLUMN IF NOT EXISTS source_attempts jsonb NOT NULL DEFAULT '{}'::jsonb;

-- Each actual execution owns its own fence, independent of monotonic budgets.
ALTER TABLE lark_abee_group_todo_resource_retries ADD COLUMN IF NOT EXISTS claim_token text NOT NULL DEFAULT '';
