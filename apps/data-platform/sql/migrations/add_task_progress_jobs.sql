BEGIN;

CREATE TABLE IF NOT EXISTS task_progress_subjects (
    workspace_id UUID NOT NULL,
    work_item_id UUID NOT NULL,
    latest_generation BIGINT NOT NULL DEFAULT 0,
    active_job_id UUID,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (workspace_id, work_item_id)
);

CREATE TABLE IF NOT EXISTS task_progress_job_events (
    event_id UUID PRIMARY KEY,
    job_id UUID,
    workspace_id UUID NOT NULL,
    work_item_id UUID NOT NULL,
    requirement_id UUID,
    comment_id TEXT,
    comment_revision BIGINT,
    traceparent TEXT NOT NULL DEFAULT '',
    state TEXT NOT NULL DEFAULT 'RECEIVED',
    skip_reason TEXT NOT NULL DEFAULT '',
    received_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at TIMESTAMPTZ
);

CREATE TABLE IF NOT EXISTS task_progress_ai_jobs (
    id UUID PRIMARY KEY,
    workspace_id UUID NOT NULL,
    work_item_id UUID,
    requirement_id UUID,
    analysis_scope TEXT NOT NULL CHECK (analysis_scope IN ('WORK_ITEM', 'REQUIREMENT')),
    subject_id UUID NOT NULL,
    ai_job_type TEXT NOT NULL CHECK (ai_job_type IN ('WORK_ITEM_COMMENT_AI', 'REQUIREMENT_COMMENT_AI')),
    comment_id TEXT NOT NULL,
    comment_revision BIGINT NOT NULL,
    engine_generation BIGINT,
    state TEXT NOT NULL,
    due_at TIMESTAMPTZ NOT NULL,
    failure_count INTEGER NOT NULL DEFAULT 0,
    next_retry_at TIMESTAMPTZ,
    last_attempt_id UUID,
    last_error_code TEXT NOT NULL DEFAULT '',
    last_error_message_redacted TEXT NOT NULL DEFAULT '',
    traceparent TEXT NOT NULL DEFAULT '',
    locked_by TEXT,
    locked_until TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at TIMESTAMPTZ,
    UNIQUE (workspace_id, analysis_scope, subject_id, comment_id, comment_revision)
);

CREATE TABLE IF NOT EXISTS task_progress_jobs (
    id UUID PRIMARY KEY,
    workspace_id UUID NOT NULL,
    work_item_id UUID NOT NULL,
    requirement_id UUID,
    job_type TEXT NOT NULL,
    event_id UUID,
    trigger_type TEXT NOT NULL,
    trigger_operation TEXT NOT NULL DEFAULT '',
    comment_id TEXT,
    comment_revision BIGINT,
    ai_job_id UUID REFERENCES task_progress_ai_jobs(id),
    engine_generation BIGINT NOT NULL,
    trigger_local_date DATE,
    state TEXT NOT NULL,
    context_completeness TEXT NOT NULL DEFAULT 'COMPLETE',
    attempt_count INTEGER NOT NULL DEFAULT 0,
    next_retry_at TIMESTAMPTZ,
    locked_by TEXT,
    locked_until TIMESTAMPTZ,
    last_error_code TEXT NOT NULL DEFAULT '',
    traceparent TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at TIMESTAMPTZ,
    UNIQUE (workspace_id, work_item_id, engine_generation)
);

ALTER TABLE task_progress_job_events
    DROP CONSTRAINT IF EXISTS fk_task_progress_job_events_job;
ALTER TABLE task_progress_job_events
    ADD CONSTRAINT fk_task_progress_job_events_job
    FOREIGN KEY (job_id) REFERENCES task_progress_jobs(id);

CREATE TABLE IF NOT EXISTS task_progress_ai_job_targets (
    ai_job_id UUID NOT NULL REFERENCES task_progress_ai_jobs(id),
    work_item_id UUID NOT NULL,
    requirement_id UUID,
    target_state TEXT NOT NULL,
    engine_generation BIGINT NOT NULL,
    PRIMARY KEY (ai_job_id, work_item_id)
);

CREATE TABLE IF NOT EXISTS task_progress_ai_cooldowns (
    workspace_id UUID NOT NULL,
    analysis_scope TEXT NOT NULL,
    subject_id UUID NOT NULL,
    last_called_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (workspace_id, analysis_scope, subject_id)
);

CREATE TABLE IF NOT EXISTS task_progress_ai_results (
    id UUID PRIMARY KEY,
    ai_job_id UUID NOT NULL REFERENCES task_progress_ai_jobs(id),
    analysis_scope TEXT NOT NULL,
    workspace_id UUID NOT NULL,
    work_item_id UUID,
    requirement_id UUID,
    target_comment_id TEXT NOT NULL,
    target_comment_revision BIGINT NOT NULL,
    prompt_version TEXT NOT NULL,
    schema_version TEXT NOT NULL,
    model TEXT NOT NULL,
    indicators_json JSONB NOT NULL,
    evidence_ids JSONB NOT NULL DEFAULT '[]'::jsonb,
    evaluated_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (workspace_id, analysis_scope, target_comment_id, target_comment_revision, prompt_version, schema_version, model)
);

CREATE TABLE IF NOT EXISTS task_progress_ai_attempts (
    id UUID PRIMARY KEY,
    ai_job_id UUID NOT NULL REFERENCES task_progress_ai_jobs(id),
    event_id UUID,
    trace_id TEXT NOT NULL DEFAULT '',
    attempt_no INTEGER NOT NULL,
    provider TEXT NOT NULL,
    endpoint TEXT NOT NULL DEFAULT '',
    model TEXT NOT NULL,
    prompt_version TEXT NOT NULL,
    response_id TEXT NOT NULL DEFAULT '',
    provider_request_id TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL,
    request_started_at TIMESTAMPTZ NOT NULL,
    request_finished_at TIMESTAMPTZ NOT NULL,
    latency_ms BIGINT NOT NULL,
    input_tokens BIGINT,
    cached_input_tokens BIGINT,
    cache_write_tokens BIGINT,
    output_tokens BIGINT,
    reasoning_tokens BIGINT,
    total_tokens BIGINT,
    cache_hit BOOLEAN,
    cache_hit_ratio DOUBLE PRECISION,
    raw_usage_json JSONB,
    error_code TEXT NOT NULL DEFAULT '',
    error_message_redacted TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (ai_job_id, attempt_no)
);

CREATE TABLE IF NOT EXISTS task_progress_executions (
    job_id UUID PRIMARY KEY REFERENCES task_progress_jobs(id),
    workspace_id UUID NOT NULL,
    work_item_id UUID NOT NULL,
    engine_generation BIGINT NOT NULL,
    semantic_hash TEXT NOT NULL,
    result_id TEXT NOT NULL DEFAULT '',
    completed_at TIMESTAMPTZ NOT NULL,
    UNIQUE (workspace_id, work_item_id, engine_generation)
);

CREATE TABLE IF NOT EXISTS task_progress_daily_runs (
    local_date DATE PRIMARY KEY,
    state TEXT NOT NULL,
    cursor TEXT NOT NULL DEFAULT '',
    started_at TIMESTAMPTZ NOT NULL,
    lease_until TIMESTAMPTZ NOT NULL,
    finished_at TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_task_progress_jobs_claim
    ON task_progress_jobs (state, next_retry_at, created_at);
CREATE UNIQUE INDEX IF NOT EXISTS uniq_task_progress_daily_job
    ON task_progress_jobs (workspace_id, work_item_id, trigger_local_date)
    WHERE job_type = 'DAILY_CALCULATION';
CREATE INDEX IF NOT EXISTS idx_task_progress_ai_jobs_claim
    ON task_progress_ai_jobs (state, due_at, next_retry_at, created_at);
CREATE INDEX IF NOT EXISTS idx_task_progress_ai_job_targets_state
    ON task_progress_ai_job_targets (ai_job_id, target_state);
CREATE INDEX IF NOT EXISTS idx_task_progress_ai_results_subject
    ON task_progress_ai_results (workspace_id, work_item_id, requirement_id, evaluated_at DESC);

COMMIT;
