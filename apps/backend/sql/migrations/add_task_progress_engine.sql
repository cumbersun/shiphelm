BEGIN;

CREATE TABLE IF NOT EXISTS public.task_progress_current (
    work_item_id UUID PRIMARY KEY REFERENCES public.work_items(id),
    workspace_id UUID NOT NULL,
    requirement_id UUID,
    engine_generation BIGINT NOT NULL,
    result_id UUID NOT NULL UNIQUE,
    calculation_id TEXT NOT NULL,
    request_hash TEXT NOT NULL,
    rule_id TEXT NOT NULL,
    result_type TEXT NOT NULL,
    urgency TEXT NOT NULL CHECK (urgency IN ('RED', 'YELLOW', 'GREEN', 'NONE')),
    next_handler_user_id UUID NOT NULL,
    action_required BOOLEAN NOT NULL,
    action_code TEXT NOT NULL,
    action_text TEXT NOT NULL,
    reason_text TEXT NOT NULL,
    semantic_hash TEXT NOT NULL,
    calculation_state TEXT NOT NULL,
    context_completeness TEXT NOT NULL,
    ai_result_id UUID,
    ai_job_id UUID,
    ai_attempt_id UUID,
    ai_plugin_status TEXT NOT NULL,
    trigger_type TEXT NOT NULL,
    trigger_local_date DATE,
    evaluated_at TIMESTAMPTZ NOT NULL,
    abee_should_write BOOLEAN NOT NULL DEFAULT FALSE,
    abee_reason TEXT NOT NULL DEFAULT '',
    abee_projection_status TEXT NOT NULL DEFAULT 'NOT_REQUIRED',
    abee_comment_id TEXT,
    abee_locatable BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_task_progress_current_workbench
    ON public.task_progress_current (next_handler_user_id, action_required DESC, urgency, evaluated_at DESC);

CREATE TABLE IF NOT EXISTS public.task_progress_result_history (
    id UUID PRIMARY KEY,
    workspace_id UUID NOT NULL,
    work_item_id UUID NOT NULL REFERENCES public.work_items(id),
    requirement_id UUID,
    calculation_id TEXT NOT NULL UNIQUE,
    request_hash TEXT NOT NULL,
    engine_generation BIGINT NOT NULL,
    context_fetched_at TIMESTAMPTZ NOT NULL,
    trigger_type TEXT NOT NULL,
    trigger_operation TEXT NOT NULL DEFAULT '',
    trigger_local_date DATE,
    rule_version TEXT NOT NULL,
    result_json JSONB NOT NULL,
    ai_indicators_snapshot JSONB,
    ai_result_id UUID,
    ai_job_id UUID,
    ai_attempt_id UUID,
    ai_plugin_status TEXT NOT NULL,
    context_completeness TEXT NOT NULL,
    should_write_abee_comment BOOLEAN NOT NULL DEFAULT FALSE,
    abee_comment_reason TEXT NOT NULL DEFAULT '',
    semantic_hash TEXT NOT NULL,
    evaluated_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (work_item_id, engine_generation)
);

CREATE INDEX IF NOT EXISTS idx_task_progress_history_daily
    ON public.task_progress_result_history (work_item_id, trigger_type, trigger_local_date);
CREATE UNIQUE INDEX IF NOT EXISTS uniq_task_progress_history_daily
    ON public.task_progress_result_history (work_item_id, trigger_local_date)
    WHERE trigger_type = 'DAILY_SCAN';

CREATE TABLE IF NOT EXISTS public.task_progress_abee_outbox (
    id UUID PRIMARY KEY,
    result_id UUID NOT NULL REFERENCES public.task_progress_result_history(id),
    workspace_id UUID NOT NULL,
    work_item_id UUID NOT NULL REFERENCES public.work_items(id),
    origin_type TEXT NOT NULL,
    origin_ref_id TEXT NOT NULL,
    payload JSONB NOT NULL,
    state TEXT NOT NULL,
    attempts INTEGER NOT NULL DEFAULT 0,
    available_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    locked_by TEXT,
    locked_until TIMESTAMPTZ,
    last_error TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (origin_type, origin_ref_id)
);

CREATE INDEX IF NOT EXISTS idx_task_progress_abee_outbox_claim
    ON public.task_progress_abee_outbox (state, available_at, created_at);

CREATE TABLE IF NOT EXISTS public.task_progress_feedback (
    comment_id TEXT NOT NULL,
    user_id UUID NOT NULL,
    value TEXT NOT NULL CHECK (value IN ('AGREE', 'DISAGREE')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (comment_id, user_id)
);

CREATE TABLE IF NOT EXISTS public.task_progress_trigger_outbox (
    id UUID PRIMARY KEY,
    workspace_id UUID NOT NULL,
    work_item_id UUID NOT NULL REFERENCES public.work_items(id),
    event_payload JSONB NOT NULL,
    traceparent TEXT NOT NULL DEFAULT '',
    state TEXT NOT NULL DEFAULT 'PENDING',
    attempts INTEGER NOT NULL DEFAULT 0,
    available_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    locked_by TEXT,
    locked_until TIMESTAMPTZ,
    last_error TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_task_progress_trigger_outbox_claim
    ON public.task_progress_trigger_outbox (state, available_at, created_at);

COMMIT;
