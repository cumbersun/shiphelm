-- Apply to the Data Platform database before enabling modules.bugProgress.
CREATE TABLE IF NOT EXISTS bug_progress_subjects (
    bug_id uuid PRIMARY KEY,
    workspace_id uuid NOT NULL,
    source_revision bigint NOT NULL DEFAULT 0,
    generation bigint NOT NULL DEFAULT 0,
    completed_generation bigint NOT NULL DEFAULT 0,
    next_evaluation_at timestamptz,
    next_cause text NOT NULL DEFAULT '',
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_bug_progress_subjects_due ON bug_progress_subjects (next_evaluation_at)
    WHERE next_evaluation_at IS NOT NULL;

CREATE TABLE IF NOT EXISTS bug_progress_jobs (
    id uuid PRIMARY KEY,
    trigger_key text NOT NULL UNIQUE,
    bug_id uuid NOT NULL REFERENCES bug_progress_subjects(bug_id),
    workspace_id uuid NOT NULL,
    source_revision bigint NOT NULL,
    generation bigint NOT NULL,
    cause text NOT NULL,
    traceparent text NOT NULL DEFAULT '',
    state text NOT NULL DEFAULT 'READY',
    due_at timestamptz NOT NULL,
    lease_token text NOT NULL DEFAULT '',
    lease_until timestamptz,
    attempts integer NOT NULL DEFAULT 0,
    request_json jsonb,
    result_id text NOT NULL DEFAULT '',
    last_error_code text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE(bug_id, generation)
);
CREATE INDEX IF NOT EXISTS idx_bug_progress_jobs_claim ON bug_progress_jobs (due_at, lease_until)
    WHERE state IN ('READY','RETRY_WAIT','RUNNING');

CREATE TABLE IF NOT EXISTS bug_progress_scan_runs (
    id uuid PRIMARY KEY,
    workspace_id text NOT NULL DEFAULT '',
    scan_at timestamptz NOT NULL,
    upper_bound text NOT NULL DEFAULT '',
    cursor text NOT NULL DEFAULT '',
    state text NOT NULL DEFAULT 'RUNNING',
    owner text NOT NULL,
    lease_until timestamptz NOT NULL,
    processed_count bigint NOT NULL DEFAULT 0,
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE(workspace_id, scan_at)
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_bug_progress_scan_active ON bug_progress_scan_runs (workspace_id)
    WHERE state='RUNNING';
