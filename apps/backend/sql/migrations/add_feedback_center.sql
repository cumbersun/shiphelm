-- REQ-4364: apply before enabling feedback routes. Existing attachments need no backfill.
BEGIN;

CREATE SEQUENCE IF NOT EXISTS public.feedback_number_seq;
CREATE TABLE IF NOT EXISTS public.feedback_tickets (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    feedback_no TEXT NOT NULL UNIQUE DEFAULT ('FB-' || nextval('public.feedback_number_seq')),
    space_id UUID NOT NULL REFERENCES public.spaces(id),
    feedback_type TEXT NOT NULL CHECK (feedback_type IN ('suggestion', 'issue')),
    title TEXT NOT NULL,
    description TEXT NOT NULL,
    business_id UUID NULL REFERENCES public.business(id),
    user_info JSONB NOT NULL DEFAULT '{}',
    attributes JSONB NOT NULL DEFAULT '{}' CHECK(jsonb_typeof(attributes) = 'object'),
    stage TEXT NOT NULL DEFAULT 'pending_acceptance'
        CHECK (stage IN ('pending_acceptance', 'processing', 'pending_confirmation', 'pending_review', 'closed')),
    current_step TEXT NOT NULL DEFAULT 'acceptance',
    is_suspended BOOLEAN NOT NULL DEFAULT false,
    suspend_reason TEXT NULL,
    resolution TEXT NULL,
    node_data JSONB NOT NULL DEFAULT '{}',
    node_result_validity JSONB NOT NULL DEFAULT '{}',
    version BIGINT NOT NULL DEFAULT 1 CHECK (version > 0),
    cycle_no INTEGER NOT NULL DEFAULT 1 CHECK (cycle_no > 0),
    node_attempt INTEGER NOT NULL DEFAULT 1 CHECK (node_attempt > 0),
    created_by UUID NOT NULL REFERENCES public.users(id),
    updated_by UUID NOT NULL REFERENCES public.users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    closed_at TIMESTAMPTZ NULL,
    CONSTRAINT feedback_step_matches_stage CHECK (
        (stage = 'pending_acceptance' AND current_step = 'acceptance') OR
        (stage = 'processing' AND feedback_type = 'suggestion' AND current_step = 'suggestion_evaluation') OR
        (stage = 'processing' AND feedback_type = 'issue' AND current_step IN ('issue_evaluation', 'issue_processing')) OR
        (stage = 'pending_confirmation' AND current_step = 'ts_confirmation') OR
        (stage = 'pending_review' AND current_step = 'ts_review') OR
        (stage = 'closed' AND current_step = 'closed')
    ),
    CONSTRAINT feedback_suspend_stage CHECK (NOT is_suspended OR
        (feedback_type = 'suggestion' AND stage = 'processing') OR
        (feedback_type = 'issue' AND stage = 'pending_confirmation')),
    CONSTRAINT feedback_json_objects CHECK (
        jsonb_typeof(user_info) = 'object' AND jsonb_typeof(node_data) = 'object'
        AND jsonb_typeof(node_result_validity) = 'object')
);
ALTER TABLE public.feedback_tickets ADD COLUMN IF NOT EXISTS attributes JSONB NOT NULL DEFAULT '{}' CHECK(jsonb_typeof(attributes) = 'object');
CREATE INDEX IF NOT EXISTS idx_feedback_space_updated
    ON public.feedback_tickets (space_id, updated_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_feedback_space_state
    ON public.feedback_tickets (space_id, is_suspended, stage);

CREATE TABLE IF NOT EXISTS public.feedback_participants (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    feedback_id UUID NOT NULL REFERENCES public.feedback_tickets(id),
    role_code TEXT NOT NULL,
    user_id UUID NOT NULL REFERENCES public.users(id),
    created_by UUID NOT NULL REFERENCES public.users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at TIMESTAMPTZ NULL,
    deleted_by UUID NULL REFERENCES public.users(id)
);
CREATE UNIQUE INDEX IF NOT EXISTS uk_feedback_participants_active
    ON public.feedback_participants (feedback_id, role_code, user_id) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_feedback_participant_user
    ON public.feedback_participants (user_id, feedback_id) WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS public.feedback_links (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    feedback_id UUID NOT NULL REFERENCES public.feedback_tickets(id),
    requirement_id UUID NULL REFERENCES public.requirements(id),
    bug_id UUID NULL REFERENCES public.bugs(id),
    source TEXT NOT NULL DEFAULT 'existing' CHECK (source IN ('existing', 'created')),
    created_by UUID NOT NULL REFERENCES public.users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at TIMESTAMPTZ NULL,
    deleted_by UUID NULL REFERENCES public.users(id),
    CONSTRAINT feedback_link_one_target CHECK ((requirement_id IS NOT NULL) <> (bug_id IS NOT NULL))
);
CREATE UNIQUE INDEX IF NOT EXISTS uk_feedback_requirement_active
    ON public.feedback_links (feedback_id, requirement_id) WHERE deleted_at IS NULL AND requirement_id IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS uk_feedback_bug_active
    ON public.feedback_links (feedback_id, bug_id) WHERE deleted_at IS NULL AND bug_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS public.feedback_node_submissions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    feedback_id UUID NOT NULL REFERENCES public.feedback_tickets(id),
    module_key TEXT NOT NULL CHECK (module_key IN ('suggestionEvaluation', 'issueEvaluation', 'issueProcessing', 'confirmation', 'review')),
    action TEXT NOT NULL,
    submitted_by UUID NOT NULL REFERENCES public.users(id),
    submitted_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    cycle_no INTEGER NOT NULL CHECK (cycle_no > 0),
    node_attempt INTEGER NOT NULL CHECK (node_attempt > 0),
    submitted_version BIGINT NOT NULL CHECK (submitted_version > 0),
    snapshot JSONB NOT NULL CHECK (jsonb_typeof(snapshot) = 'object'),
    operation_id TEXT NOT NULL,
    CONSTRAINT uk_feedback_submission_instance UNIQUE (feedback_id, cycle_no, node_attempt, module_key)
);
CREATE INDEX IF NOT EXISTS idx_feedback_submissions_history
    ON public.feedback_node_submissions (feedback_id, submitted_version DESC, id DESC);

ALTER TABLE public.attachments
    ADD COLUMN IF NOT EXISTS storage_object_id UUID NULL REFERENCES public.storage_objects(id),
    ADD COLUMN IF NOT EXISTS module_key TEXT NULL,
    ADD COLUMN IF NOT EXISTS created_by UUID NULL REFERENCES public.users(id),
    ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ NULL,
    ADD COLUMN IF NOT EXISTS deleted_by UUID NULL REFERENCES public.users(id);
DO $$ BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid = 'public.attachments'::regclass AND conname = 'feedback_attachment_storage_required') THEN
        ALTER TABLE public.attachments ADD CONSTRAINT feedback_attachment_storage_required CHECK (
            entity_type <> 'feedback' OR (storage_object_id IS NOT NULL AND created_by IS NOT NULL
                AND module_key IS NOT NULL AND module_key IN ('description', 'suggestionEvaluation', 'issueEvaluation', 'issueProcessing', 'confirmation', 'review')));
    END IF;
END $$;
CREATE UNIQUE INDEX IF NOT EXISTS uk_feedback_attachment_active
    ON public.attachments (entity_id, module_key, storage_object_id) WHERE entity_type = 'feedback' AND deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_attachment_storage_object ON public.attachments (storage_object_id) WHERE storage_object_id IS NOT NULL;

-- Actor + key is global across feedback operations. Ordinary HTTP/Agent audits are excluded.
CREATE UNIQUE INDEX IF NOT EXISTS uk_feedback_audit_receipt
    ON public.audit_logs (actor_id, (context ->> 'idempotencyKey'))
    WHERE resource_type = 'FEEDBACK' AND context ->> 'recordKind' = 'feedback_mutation';
DO $$ BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid = 'public.audit_logs'::regclass AND conname = 'feedback_audit_receipt_required') THEN
        ALTER TABLE public.audit_logs ADD CONSTRAINT feedback_audit_receipt_required CHECK (
            NOT COALESCE(resource_type = 'FEEDBACK' AND context ->> 'recordKind' = 'feedback_mutation', false)
            OR (actor_id IS NOT NULL AND COALESCE(jsonb_typeof(context -> 'idempotencyKey') = 'string'
                AND length(btrim(context ->> 'idempotencyKey')) > 0, false)));
    END IF;
END $$;

-- Formal results and successful mutation receipts are append-only. Generic
-- audit maintenance must exclude feedback receipts instead of erasing retry identity.
CREATE OR REPLACE FUNCTION public.protect_feedback_history() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_TABLE_NAME = 'feedback_node_submissions' THEN
        RAISE EXCEPTION 'feedback node submissions are immutable' USING ERRCODE = '23514';
    END IF;
    IF OLD.resource_type = 'FEEDBACK' AND OLD.context ->> 'recordKind' = 'feedback_mutation' THEN
        RAISE EXCEPTION 'feedback mutation receipts are immutable' USING ERRCODE = '23514';
    END IF;
    IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
    RETURN NEW;
END $$;
DROP TRIGGER IF EXISTS protect_feedback_submission ON public.feedback_node_submissions;
CREATE TRIGGER protect_feedback_submission BEFORE UPDATE OR DELETE ON public.feedback_node_submissions
    FOR EACH ROW EXECUTE FUNCTION public.protect_feedback_history();
DROP TRIGGER IF EXISTS protect_feedback_receipt ON public.audit_logs;
CREATE TRIGGER protect_feedback_receipt BEFORE UPDATE OR DELETE ON public.audit_logs
    FOR EACH ROW EXECUTE FUNCTION public.protect_feedback_history();
COMMIT;
