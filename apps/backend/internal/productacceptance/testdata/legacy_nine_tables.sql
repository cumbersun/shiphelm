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
-- One scoped journal preserves command responses, result history and assignment audit.
CREATE TABLE IF NOT EXISTS public.product_acceptance_action_receipts (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 receipt_scope text NOT NULL CHECK(receipt_scope IN ('mission','management','assignment','result_history')),
 scope_id uuid NOT NULL,
 mission_id uuid REFERENCES public.missions(id),
 idempotency_key text NOT NULL,
 request_fingerprint text NOT NULL,
 actor_id uuid NOT NULL,
 action text NOT NULL,
 reason text,
 response jsonb NOT NULL DEFAULT '{}',
 requirement_id uuid,
 selection_id uuid,
 reviewer_id uuid,
 assignment_version bigint,
 old_result text CHECK(old_result IN ('passed','conditional_passed','failed')),
 new_result text CHECK(new_result IN ('passed','conditional_passed','failed')),
 result_version bigint,
 event_id uuid,
 created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(receipt_scope,scope_id,idempotency_key),
 CHECK(receipt_scope NOT IN ('mission','result_history') OR (mission_id IS NOT NULL AND scope_id=mission_id)),
 CHECK(receipt_scope<>'management' OR scope_id=actor_id),
 CHECK(receipt_scope<>'assignment' OR (selection_id IS NOT NULL AND scope_id=selection_id AND assignment_version IS NOT NULL AND assignment_version>0 AND reviewer_id IS NOT NULL)),
 CHECK(receipt_scope<>'result_history' OR (new_result IS NOT NULL AND result_version IS NOT NULL AND result_version>0 AND event_id IS NOT NULL AND old_result IS DISTINCT FROM new_result))
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_acceptance_receipt_result_version ON public.product_acceptance_action_receipts(mission_id,result_version) WHERE receipt_scope='result_history';
CREATE UNIQUE INDEX IF NOT EXISTS idx_acceptance_receipt_result_event ON public.product_acceptance_action_receipts(event_id) WHERE receipt_scope='result_history';
CREATE UNIQUE INDEX IF NOT EXISTS idx_acceptance_receipt_assignment_version ON public.product_acceptance_action_receipts(selection_id,assignment_version) WHERE receipt_scope='assignment';
CREATE INDEX IF NOT EXISTS idx_acceptance_receipt_assignment_load ON public.product_acceptance_action_receipts(reviewer_id,created_at) WHERE receipt_scope='assignment';
CREATE INDEX IF NOT EXISTS idx_acceptance_receipt_selection ON public.product_acceptance_action_receipts(selection_id);
CREATE INDEX IF NOT EXISTS idx_product_acceptance_selection_reservations ON public.product_acceptance_selections(reviewer_id) WHERE reservation_active;

CREATE TABLE IF NOT EXISTS public.product_acceptance_deliveries (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 kind text NOT NULL DEFAULT 'task',
 mission_id uuid REFERENCES public.missions(id),
 recipient_id uuid NOT NULL,
 event_key text,
 environment text,
 policy_key text,
 version bigint,
 fingerprint text,
 payload jsonb NOT NULL,
 state text NOT NULL DEFAULT 'pending',
 attempt_count integer NOT NULL DEFAULT 0 CHECK(attempt_count>=0),
 next_attempt_at timestamptz NOT NULL DEFAULT now(),
 lease_until timestamptz,
 lease_owner text,
 lease_token bigint NOT NULL DEFAULT 0,
 message_id text,
 last_error text,
 sent_at timestamptz,
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now()
);
DO $$ BEGIN
 IF NOT EXISTS(SELECT 1 FROM pg_constraint WHERE conrelid='public.product_acceptance_deliveries'::regclass AND conname='chk_acceptance_delivery_kind') THEN
 ALTER TABLE public.product_acceptance_deliveries ADD CONSTRAINT chk_acceptance_delivery_kind CHECK(
 kind IN ('task','alert','alert_state')
 AND state IN ('pending','sending','sent','error','skipped','digest')
 AND (kind<>'task' OR (mission_id IS NOT NULL AND event_key IS NOT NULL))
 AND (kind='task' OR (environment IS NOT NULL AND policy_key IS NOT NULL AND version IS NOT NULL AND version>0 AND mission_id IS NULL))
 AND ((kind='alert_state')=(state='digest'))
 AND (kind<>'alert_state' OR fingerprint IS NOT NULL));
 END IF;
END $$;
CREATE UNIQUE INDEX IF NOT EXISTS idx_acceptance_delivery_task_identity ON public.product_acceptance_deliveries(mission_id,event_key,recipient_id) WHERE kind='task';
CREATE UNIQUE INDEX IF NOT EXISTS idx_acceptance_delivery_alert_identity ON public.product_acceptance_deliveries(environment,policy_key,recipient_id,version) WHERE kind='alert';
CREATE UNIQUE INDEX IF NOT EXISTS idx_acceptance_delivery_alert_state ON public.product_acceptance_deliveries(environment,policy_key,recipient_id) WHERE kind='alert_state';
CREATE INDEX IF NOT EXISTS idx_acceptance_delivery_ready ON public.product_acceptance_deliveries(kind,next_attempt_at,id) WHERE state IN ('pending','error');
CREATE INDEX IF NOT EXISTS idx_acceptance_delivery_recovery ON public.product_acceptance_deliveries(kind,lease_until,id) WHERE state='sending';
DO $$ BEGIN
 IF NOT EXISTS(SELECT 1 FROM pg_constraint WHERE conrelid='public.product_acceptance_action_receipts'::regclass AND conname='chk_acceptance_receipt_scope') THEN
 ALTER TABLE public.product_acceptance_action_receipts ADD CONSTRAINT chk_acceptance_receipt_scope CHECK(
 receipt_scope IN ('mission','management','assignment','result_history')
 AND (receipt_scope NOT IN ('mission','result_history') OR (mission_id IS NOT NULL AND scope_id=mission_id))
 AND (receipt_scope<>'management' OR scope_id=actor_id)
 AND (receipt_scope<>'assignment' OR (selection_id IS NOT NULL AND scope_id=selection_id AND assignment_version IS NOT NULL AND assignment_version>0 AND reviewer_id IS NOT NULL))
 AND (receipt_scope<>'result_history' OR (new_result IN ('passed','conditional_passed','failed') AND new_result IS NOT NULL AND result_version IS NOT NULL AND result_version>0 AND event_id IS NOT NULL AND old_result IS DISTINCT FROM new_result)));
 END IF;
END $$;

COMMIT;
