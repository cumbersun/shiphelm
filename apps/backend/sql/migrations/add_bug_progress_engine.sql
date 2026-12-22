BEGIN;

-- Apply through the migration pipeline. Historical suspension timestamps must
-- be backfilled from status events, never from created_at or updated_at.
ALTER TABLE public.bugs ADD COLUMN IF NOT EXISTS progress_revision BIGINT NOT NULL DEFAULT 1;
ALTER TABLE public.bugs ADD COLUMN IF NOT EXISTS last_suspended_at TIMESTAMPTZ;

CREATE TABLE IF NOT EXISTS public.bug_progress_result_history (
    id UUID PRIMARY KEY,
    bug_id UUID NOT NULL REFERENCES public.bugs(id),
    workspace_id UUID NOT NULL,
    source_revision BIGINT NOT NULL CHECK (source_revision > 0),
    engine_generation BIGINT NOT NULL CHECK (engine_generation > 0),
    calculation_id TEXT NOT NULL UNIQUE,
    request_hash TEXT NOT NULL,
    context_fetched_at TIMESTAMPTZ NOT NULL,
    trigger_cause TEXT NOT NULL,
    result_json JSONB NOT NULL,
    semantic_hash TEXT NOT NULL,
    evaluated_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (bug_id, engine_generation)
);

CREATE TABLE IF NOT EXISTS public.bug_progress_current (
    bug_id UUID PRIMARY KEY REFERENCES public.bugs(id),
    workspace_id UUID NOT NULL,
    source_revision BIGINT NOT NULL,
    engine_generation BIGINT NOT NULL,
    result_id UUID NOT NULL REFERENCES public.bug_progress_result_history(id),
    calculation_id TEXT NOT NULL,
    request_hash TEXT NOT NULL,
    result_json JSONB NOT NULL,
    semantic_hash TEXT NOT NULL,
    calculation_state TEXT NOT NULL CHECK (calculation_state IN ('VALID','DATA_ERROR','UPDATING','REMOVED')),
    action_required BOOLEAN NOT NULL,
    urgency TEXT NOT NULL CHECK (urgency IN ('RED','YELLOW','GREEN','NONE')),
    next_handler_user_ids JSONB NOT NULL CHECK (jsonb_typeof(next_handler_user_ids)='array'),
    deadline_at TIMESTAMPTZ,
    next_evaluation_at TIMESTAMPTZ,
    evaluated_at TIMESTAMPTZ NOT NULL,
    last_published_semantic_hash TEXT NOT NULL DEFAULT '',
    abee_comment_id TEXT NOT NULL DEFAULT '',
    abee_published_at TIMESTAMPTZ,
    abee_projection_status TEXT NOT NULL DEFAULT 'NOT_REQUIRED',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_bug_progress_current_due ON public.bug_progress_current(next_evaluation_at)
    WHERE next_evaluation_at IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_bug_progress_current_workspace ON public.bug_progress_current(workspace_id, bug_id);

CREATE TABLE IF NOT EXISTS public.bug_progress_trigger_outbox (
    id UUID PRIMARY KEY,
    bug_id UUID NOT NULL REFERENCES public.bugs(id),
    workspace_id UUID NOT NULL,
    event_payload JSONB NOT NULL,
    traceparent TEXT NOT NULL DEFAULT '',
    state TEXT NOT NULL DEFAULT 'PENDING' CHECK (state IN ('PENDING','RUNNING','FAILED_RETRYABLE')),
    available_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    attempts INTEGER NOT NULL DEFAULT 0,
    locked_by TEXT,
    locked_until TIMESTAMPTZ,
    last_error TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_bug_progress_trigger_claim
    ON public.bug_progress_trigger_outbox(available_at, created_at);

CREATE TABLE IF NOT EXISTS public.bug_progress_abee_outbox (
    id UUID PRIMARY KEY,
    bug_id UUID NOT NULL REFERENCES public.bugs(id),
    workspace_id UUID NOT NULL,
    result_id UUID NOT NULL REFERENCES public.bug_progress_result_history(id),
    source_revision BIGINT NOT NULL,
    engine_generation BIGINT NOT NULL,
    semantic_hash TEXT NOT NULL,
    payload JSONB NOT NULL,
    send_not_before TIMESTAMPTZ NOT NULL,
    available_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    state TEXT NOT NULL DEFAULT 'PENDING' CHECK (state IN ('PENDING','RUNNING','FAILED_RETRYABLE','SUCCEEDED','CANCELLED')),
    attempts INTEGER NOT NULL DEFAULT 0,
    locked_by TEXT,
    locked_until TIMESTAMPTZ,
    last_error TEXT NOT NULL DEFAULT '',
    comment_id TEXT NOT NULL DEFAULT '',
    published_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_bug_progress_abee_claim
    ON public.bug_progress_abee_outbox(available_at, send_not_before, created_at)
    WHERE state IN ('PENDING','RUNNING','FAILED_RETRYABLE');
CREATE INDEX IF NOT EXISTS idx_bug_progress_abee_subject ON public.bug_progress_abee_outbox(bug_id,state);
CREATE INDEX IF NOT EXISTS idx_bugs_progress_scan ON public.bugs(space_id,id);

COMMIT;
