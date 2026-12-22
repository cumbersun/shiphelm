-- REQ-7193: pre-release and production confirmations are separate from the
-- existing test acceptance report. No historical rows are copied or changed.
CREATE TABLE IF NOT EXISTS public.work_item_environment_acceptances (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    work_item_id UUID NOT NULL UNIQUE REFERENCES public.work_items(id),
    requirement_id UUID NOT NULL REFERENCES public.requirements(id),
    environment VARCHAR(16) NOT NULL CHECK (environment IN ('pre_release', 'production')),
    content JSONB NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(content) = 'object'),
    version INTEGER NOT NULL DEFAULT 1 CHECK (version > 0),
    submission_count INTEGER NOT NULL DEFAULT 0 CHECK (submission_count >= 0),
    last_submitted_at TIMESTAMPTZ,
    last_submitted_by UUID REFERENCES public.users(id),
    last_submitted_content JSONB,
    test_snapshot JSONB,
    pre_release_snapshot JSONB,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_by UUID REFERENCES public.users(id),
    updated_by UUID REFERENCES public.users(id),
    CONSTRAINT environment_acceptance_submitted_content_check
        CHECK (last_submitted_content IS NULL OR jsonb_typeof(last_submitted_content) = 'object'),
    CONSTRAINT environment_acceptance_test_snapshot_check
        CHECK (test_snapshot IS NULL OR jsonb_typeof(test_snapshot) = 'object'),
    CONSTRAINT environment_acceptance_pre_snapshot_check
        CHECK (pre_release_snapshot IS NULL OR jsonb_typeof(pre_release_snapshot) = 'object'),
    CONSTRAINT environment_acceptance_submission_check
        CHECK ((submission_count = 0 AND last_submitted_at IS NULL) OR
               (submission_count > 0 AND last_submitted_at IS NOT NULL AND last_submitted_content IS NOT NULL))
);

CREATE INDEX IF NOT EXISTS idx_work_item_environment_acceptances_requirement
    ON public.work_item_environment_acceptances (requirement_id, environment, last_submitted_at DESC);
