-- REQ-5263: fresh installation; qualification facts are stored only in run pools.
-- Existing platform base tables are required. No legacy upgrade/cleanup or testbench objects.
BEGIN;
SET LOCAL lock_timeout = '5s';

-- Exclusive upload attempts rejected before any artifact write. This is a
-- private retry queue, not evidence that an unknown publication was rolled back.
CREATE TABLE IF NOT EXISTS public.product_acceptance_rejected_objects (
 id uuid PRIMARY KEY,
 bucket text NOT NULL CHECK (length(trim(bucket))>0),
 base_path text NOT NULL DEFAULT '',
 object_key text NOT NULL CHECK (length(object_key)>0),
 state text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','processing','done','retained')),
 attempts integer NOT NULL DEFAULT 0 CHECK (attempts>=0),
 next_attempt_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 lease_owner text,
 lease_token bigint NOT NULL DEFAULT 0 CHECK (lease_token>=0),
 lease_until timestamptz,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(bucket,object_key),
 CHECK ((state='processing')=(lease_owner IS NOT NULL AND lease_until IS NOT NULL))
);
ALTER TABLE public.product_acceptance_rejected_objects ADD COLUMN IF NOT EXISTS base_path text NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_acceptance_rejected_objects_scope_ready ON public.product_acceptance_rejected_objects(bucket,base_path,next_attempt_at,id) WHERE state IN ('pending','processing');

-- Submission provenance is written only by future submissions. Historical
-- rows remain NULL and must be proven from their original timestamps/content.
ALTER TABLE IF EXISTS public.work_item_acceptance_reports ADD COLUMN IF NOT EXISTS last_submitted_version bigint;
ALTER TABLE IF EXISTS public.work_item_acceptance_reports ADD COLUMN IF NOT EXISTS last_submitted_bug_ids jsonb;

ALTER TABLE public.missions ADD COLUMN IF NOT EXISTS task_type text NOT NULL DEFAULT 'normal';
ALTER TABLE public.missions ADD COLUMN IF NOT EXISTS mission_version bigint NOT NULL DEFAULT 1;
ALTER TABLE public.missions DROP CONSTRAINT IF EXISTS chk_missions_task_type;
ALTER TABLE public.missions ADD CONSTRAINT chk_missions_task_type CHECK (task_type IN ('normal','acceptance'));
ALTER TABLE public.missions DROP CONSTRAINT IF EXISTS chk_missions_status;
ALTER TABLE public.missions ADD CONSTRAINT chk_missions_status CHECK (status IN ('pending','in_progress','completed','canceled'));
ALTER TABLE public.missions DROP CONSTRAINT IF EXISTS chk_missions_version;
ALTER TABLE public.missions ADD CONSTRAINT chk_missions_version CHECK (mission_version > 0);

CREATE TABLE IF NOT EXISTS public.product_acceptance_runs (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 environment text NOT NULL,
 policy_key text NOT NULL,
 week_start date NOT NULL CHECK (extract(isodow FROM week_start)=1),
 scheduled_at timestamptz NOT NULL,
 cutoff_at timestamptz NOT NULL,
 config_snapshot jsonb NOT NULL,
 config_fingerprint text NOT NULL DEFAULT '',
 algorithm_version text NOT NULL,
 random_state jsonb NOT NULL,
 state text NOT NULL DEFAULT 'snapshotting' CHECK (state IN ('snapshotting','sampled','generating','completed','completed_with_errors')),
 lease_owner text,
 lease_until timestamptz,
 fencing_token bigint NOT NULL DEFAULT 0 CHECK (fencing_token>=0),
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(environment,policy_key,week_start)
);

ALTER TABLE public.product_acceptance_runs ADD COLUMN IF NOT EXISTS initial_week_start date;
ALTER TABLE public.product_acceptance_runs ADD COLUMN IF NOT EXISTS candidate_snapshot_complete boolean NOT NULL DEFAULT false;
ALTER TABLE public.product_acceptance_runs ADD COLUMN IF NOT EXISTS reviewer_roster jsonb;
CREATE TABLE IF NOT EXISTS public.product_acceptance_run_candidates (
 run_id uuid NOT NULL REFERENCES public.product_acceptance_runs(id),
 requirement_id uuid NOT NULL,
 revision bigint NOT NULL,
 facts jsonb NOT NULL,
 qualification_hash text NOT NULL,
 PRIMARY KEY(run_id,requirement_id)
);

CREATE INDEX IF NOT EXISTS idx_product_acceptance_run_candidate_requirement ON public.product_acceptance_run_candidates(requirement_id,run_id);

-- Existing work-item schemas use text or UUID relations. These expression
-- indexes keep transaction-time eligibility refreshes scoped to one requirement.
DO $$ BEGIN
 IF to_regclass('public.work_items') IS NOT NULL THEN
  CREATE INDEX IF NOT EXISTS idx_product_acceptance_source_requirement ON public.work_items((lower(requirement_id::text))) WHERE deleted_at IS NULL;
 END IF;
 IF to_regclass('public.requirement_nodes') IS NOT NULL THEN
  CREATE INDEX IF NOT EXISTS idx_product_acceptance_source_node ON public.requirement_nodes((id::text)) WHERE deleted_at IS NULL;
 END IF;
END $$;

-- One shared receipt arbitrates manual and automatic arrangement across weeks.
-- A reserved receipt is removable only before formal sampling commits.
CREATE TABLE IF NOT EXISTS public.product_acceptance_claims (
 requirement_id uuid PRIMARY KEY,
 source text NOT NULL CHECK(source IN ('automatic','manual')),
 run_id uuid REFERENCES public.product_acceptance_runs(id),
 state text NOT NULL DEFAULT 'committed' CHECK(state IN ('reserved','committed')),
 created_at timestamptz NOT NULL DEFAULT now(),
 CHECK(source<>'automatic' OR run_id IS NOT NULL),
 CHECK(source<>'manual' OR state='committed')
);
CREATE TABLE IF NOT EXISTS public.product_acceptance_snapshots (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 requirement_id uuid NOT NULL,
 work_item_id uuid NOT NULL,
 report_id uuid NOT NULL,
 report_version bigint NOT NULL,
 submitted_by uuid NOT NULL,
 submitted_at timestamptz NOT NULL,
 completed_at timestamptz NOT NULL,
 content jsonb NOT NULL,
 attachments jsonb NOT NULL DEFAULT '[]',
 created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(work_item_id,report_id,report_version,completed_at)
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_product_acceptance_snapshot_cycle ON public.product_acceptance_snapshots(work_item_id,completed_at);
CREATE TABLE IF NOT EXISTS public.product_acceptance_selections (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 run_id uuid REFERENCES public.product_acceptance_runs(id),
 requirement_id uuid NOT NULL REFERENCES public.product_acceptance_claims(requirement_id),
 candidate_revision bigint NOT NULL,
 role text NOT NULL CHECK(role IN ('owner','leader')),
 mode text NOT NULL CHECK(mode IN ('mandatory','random','not_selected','manual')),
 frozen_facts jsonb NOT NULL,
 group_counts jsonb NOT NULL,
 reviewer_id uuid,
 assignment_state text CHECK(assignment_state IN ('assigned','pending_pmo')),
 reservation_active boolean NOT NULL DEFAULT false,
 mission_id uuid UNIQUE REFERENCES public.missions(id),
 state text NOT NULL DEFAULT 'selected' CHECK(state IN ('selected','not_selected','assigned','created','error')),
 diagnostic jsonb,
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(requirement_id,role),
 UNIQUE(run_id,requirement_id,role),
 CHECK((mode='manual')=(run_id IS NULL)),
 CHECK(NOT reservation_active OR reviewer_id IS NOT NULL),
 CHECK(mission_id IS NULL OR mode<>'not_selected')
);
ALTER TABLE public.product_acceptance_selections ADD COLUMN IF NOT EXISTS assigned_at timestamptz;
ALTER TABLE public.product_acceptance_selections ADD COLUMN IF NOT EXISTS assignment_snapshot jsonb;
ALTER TABLE public.product_acceptance_selections ADD COLUMN IF NOT EXISTS assignment_reason text;
ALTER TABLE public.product_acceptance_selections ADD COLUMN IF NOT EXISTS effective_reviewer_id uuid;
ALTER TABLE public.product_acceptance_selections ADD COLUMN IF NOT EXISTS override_version bigint NOT NULL DEFAULT 0;
ALTER TABLE public.product_acceptance_selections DROP CONSTRAINT IF EXISTS product_acceptance_selections_check1;
ALTER TABLE public.product_acceptance_selections DROP CONSTRAINT IF EXISTS chk_product_acceptance_reservation_reviewer;
ALTER TABLE public.product_acceptance_selections ADD CONSTRAINT chk_product_acceptance_reservation_reviewer CHECK(NOT reservation_active OR COALESCE(effective_reviewer_id,reviewer_id) IS NOT NULL);
CREATE TABLE IF NOT EXISTS public.product_acceptance_management_receipts(
 actor_id uuid NOT NULL,idempotency_key text NOT NULL,request_fingerprint text NOT NULL,action text NOT NULL,
 requirement_id uuid NOT NULL,selection_id uuid NOT NULL REFERENCES public.product_acceptance_selections(id),
 reason text NOT NULL,response jsonb NOT NULL,created_at timestamptz NOT NULL DEFAULT now(),PRIMARY KEY(actor_id,idempotency_key)
);
CREATE TABLE IF NOT EXISTS public.product_acceptance_assignment_overrides(
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),selection_id uuid NOT NULL REFERENCES public.product_acceptance_selections(id),
 version bigint NOT NULL,reviewer_id uuid NOT NULL,actor_id uuid NOT NULL,reason text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),UNIQUE(selection_id,version)
);
CREATE TABLE IF NOT EXISTS public.mission_acceptance_records (
 mission_id uuid PRIMARY KEY REFERENCES public.missions(id),
 selection_id uuid NOT NULL UNIQUE REFERENCES public.product_acceptance_selections(id),
 requirement_id uuid NOT NULL,
 role text NOT NULL CHECK(role IN ('owner','leader')),
 reviewer_id uuid NOT NULL,
 execution_pd_id uuid NOT NULL,
 assignment_state text NOT NULL CHECK(assignment_state IN ('assigned','pending_pmo')),
 snapshot_ids jsonb NOT NULL,
 result text CHECK(result IN ('passed','conditional_passed','failed')),
 result_version bigint NOT NULL DEFAULT 0 CHECK(result_version>=0),
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS public.mission_acceptance_result_history (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 mission_id uuid NOT NULL REFERENCES public.mission_acceptance_records(mission_id),
 idempotency_key text NOT NULL,
 request_fingerprint text NOT NULL,
 old_result text CHECK(old_result IN ('passed','conditional_passed','failed')),
 new_result text NOT NULL CHECK(new_result IN ('passed','conditional_passed','failed')),
 result_version bigint NOT NULL CHECK(result_version>0),
 actor_id uuid NOT NULL,
 event_id uuid NOT NULL UNIQUE,
 created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(mission_id,idempotency_key),
 UNIQUE(mission_id,result_version),
 CHECK(old_result IS DISTINCT FROM new_result)
);
-- Receipts include same-value writes and task actions so retries can return
-- original responses without creating fake history or extra completion events.
CREATE TABLE IF NOT EXISTS public.product_acceptance_action_receipts (
 mission_id uuid NOT NULL REFERENCES public.missions(id),
 idempotency_key text NOT NULL,
 request_fingerprint text NOT NULL,
 actor_id uuid NOT NULL,
 action text NOT NULL,
 reason text,
 response jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(mission_id,idempotency_key)
);
CREATE TABLE IF NOT EXISTS public.product_acceptance_deliveries (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 mission_id uuid NOT NULL REFERENCES public.missions(id),
 recipient_id uuid NOT NULL,
 event_key text NOT NULL,
 payload jsonb NOT NULL,
 state text NOT NULL DEFAULT 'pending' CHECK(state IN ('pending','sending','sent','error','skipped')),
 attempt_count integer NOT NULL DEFAULT 0 CHECK(attempt_count>=0),
 next_attempt_at timestamptz NOT NULL DEFAULT now(),
 lease_until timestamptz,
 last_error text,
 sent_at timestamptz,
 created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(mission_id,event_key,recipient_id)
);
ALTER TABLE public.product_acceptance_deliveries ADD COLUMN IF NOT EXISTS lease_owner text;
ALTER TABLE public.product_acceptance_deliveries ADD COLUMN IF NOT EXISTS lease_token bigint NOT NULL DEFAULT 0;
ALTER TABLE public.product_acceptance_deliveries ADD COLUMN IF NOT EXISTS message_id text;
ALTER TABLE public.product_acceptance_deliveries DROP CONSTRAINT IF EXISTS product_acceptance_deliveries_state_check;
ALTER TABLE public.product_acceptance_deliveries ADD CONSTRAINT product_acceptance_deliveries_state_check CHECK(state IN ('pending','sending','sent','error','skipped'));
CREATE INDEX IF NOT EXISTS idx_product_acceptance_delivery_ready ON public.product_acceptance_deliveries(next_attempt_at,id) WHERE state IN ('pending','error');
CREATE INDEX IF NOT EXISTS idx_product_acceptance_delivery_recovery ON public.product_acceptance_deliveries(lease_until,id) WHERE state='sending';
CREATE INDEX IF NOT EXISTS idx_product_acceptance_selection_reservations ON public.product_acceptance_selections(reviewer_id) WHERE reservation_active;

-- Result/evidence history is appended by backend transactions.
-- Production installation intentionally creates no custom triggers or trigger functions.

-- Private, recipient-specific exception digests. They are never Mission or
-- requirement events, and their payload is not an outbound message body.
CREATE TABLE IF NOT EXISTS public.product_acceptance_alert_states (
 environment text NOT NULL,
 policy_key text NOT NULL,
 recipient_id uuid NOT NULL,
 fingerprint text NOT NULL,
 version bigint NOT NULL CHECK(version>0),
 payload jsonb NOT NULL,
 updated_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(environment,policy_key,recipient_id)
);
CREATE TABLE IF NOT EXISTS public.product_acceptance_alert_deliveries (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 environment text NOT NULL,
 policy_key text NOT NULL,
 recipient_id uuid NOT NULL,
 version bigint NOT NULL CHECK(version>0),
 payload jsonb NOT NULL,
 state text NOT NULL DEFAULT 'pending' CHECK(state IN ('pending','sending','error','sent','skipped')),
 attempt_count integer NOT NULL DEFAULT 0 CHECK(attempt_count>=0),
 next_attempt_at timestamptz NOT NULL DEFAULT now(),
 lease_owner text,
 lease_token bigint NOT NULL DEFAULT 0 CHECK(lease_token>=0),
 lease_until timestamptz,
 message_id text,
 last_error text,
 sent_at timestamptz,
 created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(environment,policy_key,recipient_id,version)
);
CREATE INDEX IF NOT EXISTS idx_acceptance_alert_delivery_due ON public.product_acceptance_alert_deliveries(environment,policy_key,next_attempt_at,id) WHERE state IN ('pending','error');
CREATE INDEX IF NOT EXISTS idx_acceptance_alert_delivery_recovery ON public.product_acceptance_alert_deliveries(environment,policy_key,lease_until,id) WHERE state='sending';

COMMIT;
