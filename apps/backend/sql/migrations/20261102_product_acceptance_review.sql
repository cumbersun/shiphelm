BEGIN;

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
CREATE OR REPLACE FUNCTION public.product_acceptance_rejected_object_identity() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF OLD.id IS DISTINCT FROM NEW.id OR OLD.bucket IS DISTINCT FROM NEW.bucket OR OLD.base_path IS DISTINCT FROM NEW.base_path
 OR OLD.object_key IS DISTINCT FROM NEW.object_key OR OLD.created_at IS DISTINCT FROM NEW.created_at THEN
  RAISE EXCEPTION 'rejected object cleanup identity is immutable';
 END IF;
 RETURN NEW;
END;
$$;
DROP TRIGGER IF EXISTS trg_acceptance_rejected_object_identity ON public.product_acceptance_rejected_objects;
CREATE TRIGGER trg_acceptance_rejected_object_identity BEFORE UPDATE ON public.product_acceptance_rejected_objects FOR EACH ROW EXECUTE FUNCTION public.product_acceptance_rejected_object_identity();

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

CREATE TABLE IF NOT EXISTS public.product_acceptance_policies (
 environment text NOT NULL,
 policy_key text NOT NULL,
 initial_week_start date NOT NULL CHECK (extract(isodow FROM initial_week_start)=1),
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(environment,policy_key)
);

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

-- Current projection and append-only revisions allow cutoff recovery without
-- reconstructing old eligibility from mutable requirement/work-item tables.
CREATE TABLE IF NOT EXISTS public.product_acceptance_candidates (
 requirement_id uuid PRIMARY KEY,
 revision bigint NOT NULL CHECK (revision>0),
 business_id uuid,
 grade smallint CHECK (grade BETWEEN 1 AND 4),
 execution_pd_id uuid,
 pd_completed_at timestamptz,
 eligible_from_run_date date,
 state text NOT NULL CHECK (state IN ('eligible','paused','quarantined','excluded','participated','manual')),
 isolation_reason text,
 snapshot_ids jsonb NOT NULL DEFAULT '[]',
 updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS public.product_acceptance_candidate_revisions (
 requirement_id uuid NOT NULL,
 revision bigint NOT NULL CHECK (revision>0),
 facts jsonb NOT NULL,
 valid_from timestamptz NOT NULL,
 valid_until timestamptz,
 PRIMARY KEY(requirement_id,revision),
 CHECK(valid_until IS NULL OR valid_until>=valid_from)
);
CREATE INDEX IF NOT EXISTS idx_product_acceptance_candidate_cutoff ON public.product_acceptance_candidate_revisions(valid_from,requirement_id,revision);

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
CREATE INDEX IF NOT EXISTS idx_product_acceptance_candidate_ready ON public.product_acceptance_candidates(eligible_from_run_date,requirement_id) WHERE state='eligible';
CREATE INDEX IF NOT EXISTS idx_product_acceptance_selection_reservations ON public.product_acceptance_selections(reviewer_id) WHERE reservation_active;


-- Completed evidence and receipts are append-only, including for internal
-- callers. Corrections create new task cycles/results, never rewrite history.
CREATE OR REPLACE FUNCTION public.product_acceptance_immutable_row() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 RAISE EXCEPTION 'product acceptance evidence is immutable: %', TG_TABLE_NAME USING ERRCODE='23514';
END;
$$;
DROP TRIGGER IF EXISTS trg_product_acceptance_policy_immutable ON public.product_acceptance_policies;
CREATE TRIGGER trg_product_acceptance_policy_immutable BEFORE UPDATE OR DELETE ON public.product_acceptance_policies FOR EACH ROW EXECUTE FUNCTION public.product_acceptance_immutable_row();
DROP TRIGGER IF EXISTS trg_product_acceptance_snapshot_immutable ON public.product_acceptance_snapshots;
CREATE TRIGGER trg_product_acceptance_snapshot_immutable BEFORE UPDATE OR DELETE ON public.product_acceptance_snapshots FOR EACH ROW EXECUTE FUNCTION public.product_acceptance_immutable_row();
DROP TRIGGER IF EXISTS trg_product_acceptance_result_history_immutable ON public.mission_acceptance_result_history;
CREATE TRIGGER trg_product_acceptance_result_history_immutable BEFORE UPDATE OR DELETE ON public.mission_acceptance_result_history FOR EACH ROW EXECUTE FUNCTION public.product_acceptance_immutable_row();
DROP TRIGGER IF EXISTS trg_product_acceptance_receipt_immutable ON public.product_acceptance_action_receipts;
CREATE TRIGGER trg_product_acceptance_receipt_immutable BEFORE UPDATE OR DELETE ON public.product_acceptance_action_receipts FOR EACH ROW EXECUTE FUNCTION public.product_acceptance_immutable_row();
DROP TRIGGER IF EXISTS trg_product_acceptance_management_receipt_immutable ON public.product_acceptance_management_receipts;
CREATE TRIGGER trg_product_acceptance_management_receipt_immutable BEFORE UPDATE OR DELETE ON public.product_acceptance_management_receipts FOR EACH ROW EXECUTE FUNCTION public.product_acceptance_immutable_row();
DROP TRIGGER IF EXISTS trg_product_acceptance_override_immutable ON public.product_acceptance_assignment_overrides;
CREATE TRIGGER trg_product_acceptance_override_immutable BEFORE UPDATE OR DELETE ON public.product_acceptance_assignment_overrides FOR EACH ROW EXECUTE FUNCTION public.product_acceptance_immutable_row();
CREATE OR REPLACE FUNCTION public.product_acceptance_guard_revision() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP='DELETE' THEN RAISE EXCEPTION 'candidate revision cannot be deleted' USING ERRCODE='23514'; END IF;
 IF NEW.requirement_id IS DISTINCT FROM OLD.requirement_id OR NEW.revision IS DISTINCT FROM OLD.revision
   OR NEW.facts IS DISTINCT FROM OLD.facts OR NEW.valid_from IS DISTINCT FROM OLD.valid_from
   OR (OLD.valid_until IS NOT NULL AND NEW.valid_until IS DISTINCT FROM OLD.valid_until)
 THEN RAISE EXCEPTION 'candidate revision facts are immutable' USING ERRCODE='23514'; END IF;
 RETURN NEW;
END;
$$;
DROP TRIGGER IF EXISTS trg_product_acceptance_revision_immutable ON public.product_acceptance_candidate_revisions;
CREATE TRIGGER trg_product_acceptance_revision_immutable BEFORE UPDATE OR DELETE ON public.product_acceptance_candidate_revisions FOR EACH ROW EXECUTE FUNCTION public.product_acceptance_guard_revision();
CREATE UNIQUE INDEX IF NOT EXISTS idx_product_acceptance_one_open_revision ON public.product_acceptance_candidate_revisions(requirement_id) WHERE valid_until IS NULL;
CREATE OR REPLACE FUNCTION public.product_acceptance_guard_claim() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF OLD.state='committed' THEN
  IF TG_OP='DELETE' THEN RAISE EXCEPTION 'committed participation cannot be released' USING ERRCODE='23514'; END IF;
  IF NEW IS DISTINCT FROM OLD THEN RAISE EXCEPTION 'committed participation cannot be changed' USING ERRCODE='23514'; END IF;
 END IF;
 IF TG_OP='DELETE' THEN RETURN OLD; END IF;
 RETURN NEW;
END;
$$;
DROP TRIGGER IF EXISTS trg_product_acceptance_claim_immutable ON public.product_acceptance_claims;
CREATE TRIGGER trg_product_acceptance_claim_immutable BEFORE UPDATE OR DELETE ON public.product_acceptance_claims FOR EACH ROW EXECUTE FUNCTION public.product_acceptance_guard_claim();

CREATE OR REPLACE FUNCTION public.product_acceptance_guard_run_identity() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP='DELETE' THEN RAISE EXCEPTION 'established batch cannot be deleted' USING ERRCODE='23514'; END IF;
 IF NEW.id IS DISTINCT FROM OLD.id OR NEW.environment IS DISTINCT FROM OLD.environment OR NEW.policy_key IS DISTINCT FROM OLD.policy_key
  OR NEW.week_start IS DISTINCT FROM OLD.week_start OR NEW.initial_week_start IS DISTINCT FROM OLD.initial_week_start
  OR NEW.scheduled_at IS DISTINCT FROM OLD.scheduled_at OR NEW.cutoff_at IS DISTINCT FROM OLD.cutoff_at
  OR NEW.config_snapshot IS DISTINCT FROM OLD.config_snapshot OR NEW.config_fingerprint IS DISTINCT FROM OLD.config_fingerprint
  OR NEW.algorithm_version IS DISTINCT FROM OLD.algorithm_version OR NEW.random_state IS DISTINCT FROM OLD.random_state
  OR (OLD.reviewer_roster IS NOT NULL AND NEW.reviewer_roster IS DISTINCT FROM OLD.reviewer_roster)
 THEN RAISE EXCEPTION 'established batch inputs are immutable' USING ERRCODE='23514'; END IF;
 RETURN NEW;
END;
$$;
DROP TRIGGER IF EXISTS trg_product_acceptance_run_identity ON public.product_acceptance_runs;
CREATE TRIGGER trg_product_acceptance_run_identity BEFORE UPDATE OR DELETE ON public.product_acceptance_runs FOR EACH ROW EXECUTE FUNCTION public.product_acceptance_guard_run_identity();
CREATE OR REPLACE FUNCTION public.product_acceptance_guard_selection_identity() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP='DELETE' THEN RAISE EXCEPTION 'formal selection cannot be deleted' USING ERRCODE='23514'; END IF;
 IF NEW.id IS DISTINCT FROM OLD.id OR NEW.run_id IS DISTINCT FROM OLD.run_id OR NEW.requirement_id IS DISTINCT FROM OLD.requirement_id
  OR NEW.candidate_revision IS DISTINCT FROM OLD.candidate_revision OR NEW.role IS DISTINCT FROM OLD.role OR NEW.mode IS DISTINCT FROM OLD.mode
  OR NEW.frozen_facts IS DISTINCT FROM OLD.frozen_facts OR NEW.group_counts IS DISTINCT FROM OLD.group_counts
  OR (OLD.mission_id IS NOT NULL AND NEW.mission_id IS DISTINCT FROM OLD.mission_id)
  OR (OLD.reviewer_id IS NOT NULL AND NEW.reviewer_id IS DISTINCT FROM OLD.reviewer_id)
  OR (OLD.assignment_state IS NOT NULL AND NEW.assignment_state IS DISTINCT FROM OLD.assignment_state)
  OR (OLD.assigned_at IS NOT NULL AND NEW.assigned_at IS DISTINCT FROM OLD.assigned_at)
  OR (OLD.assignment_snapshot IS NOT NULL AND NEW.assignment_snapshot IS DISTINCT FROM OLD.assignment_snapshot)
  OR (OLD.reviewer_id IS NOT NULL AND NEW.assignment_reason IS DISTINCT FROM OLD.assignment_reason)
 THEN RAISE EXCEPTION 'formal selection identity and locked assignment are immutable' USING ERRCODE='23514'; END IF;
 IF NEW.effective_reviewer_id IS DISTINCT FROM OLD.effective_reviewer_id OR NEW.override_version IS DISTINCT FROM OLD.override_version THEN
  IF OLD.mission_id IS NOT NULL OR NEW.effective_reviewer_id IS NULL OR NEW.override_version<>OLD.override_version+1
   OR NOT EXISTS(SELECT 1 FROM public.product_acceptance_assignment_overrides o WHERE o.selection_id=OLD.id AND o.version=NEW.override_version AND o.reviewer_id=NEW.effective_reviewer_id)
  THEN RAISE EXCEPTION 'effective reviewer requires an unpublished versioned assignment audit' USING ERRCODE='23514'; END IF;
 END IF;
 RETURN NEW;
END;
$$;
DROP TRIGGER IF EXISTS trg_product_acceptance_selection_identity ON public.product_acceptance_selections;
CREATE TRIGGER trg_product_acceptance_selection_identity BEFORE UPDATE OR DELETE ON public.product_acceptance_selections FOR EACH ROW EXECUTE FUNCTION public.product_acceptance_guard_selection_identity();

CREATE OR REPLACE FUNCTION public.product_acceptance_guard_delivery_identity() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP='DELETE' THEN RAISE EXCEPTION 'notification intent cannot be deleted' USING ERRCODE='23514'; END IF;
 IF NEW.id IS DISTINCT FROM OLD.id OR NEW.mission_id IS DISTINCT FROM OLD.mission_id
  OR NEW.recipient_id IS DISTINCT FROM OLD.recipient_id OR NEW.event_key IS DISTINCT FROM OLD.event_key
  OR NEW.payload IS DISTINCT FROM OLD.payload
  OR (OLD.state='sent' AND (NEW.state IS DISTINCT FROM OLD.state OR NEW.message_id IS DISTINCT FROM OLD.message_id OR NEW.sent_at IS DISTINCT FROM OLD.sent_at))
 THEN RAISE EXCEPTION 'notification identity and committed send receipt are immutable' USING ERRCODE='23514'; END IF;
 RETURN NEW;
END;
$$;
DROP TRIGGER IF EXISTS trg_product_acceptance_delivery_identity ON public.product_acceptance_deliveries;
CREATE TRIGGER trg_product_acceptance_delivery_identity BEFORE UPDATE OR DELETE ON public.product_acceptance_deliveries FOR EACH ROW EXECUTE FUNCTION public.product_acceptance_guard_delivery_identity();

-- Private scheduler failures contain no requirement or candidate identities.
CREATE TABLE IF NOT EXISTS public.product_acceptance_missed_schedules (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 environment text NOT NULL CHECK (length(btrim(environment))>0),
 policy_key text NOT NULL CHECK (length(btrim(policy_key))>0),
 week_start date NOT NULL CHECK (extract(isodow FROM week_start)=1),
 scheduled_at timestamptz NOT NULL,
 detected_at timestamptz NOT NULL,
 reason_code text NOT NULL CHECK (reason_code IN ('timer_late','worker_busy','establishment_failed','unobserved_plan')),
 state text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','handled')),
 version bigint NOT NULL DEFAULT 0,
 handled_by uuid,
 handling_reason text,
 handled_at timestamptz,
 idempotency_key text,
 request_fingerprint text,
 UNIQUE(environment,policy_key,week_start),
 CHECK ((state='pending' AND version=0 AND handled_by IS NULL AND handling_reason IS NULL AND handled_at IS NULL AND idempotency_key IS NULL AND request_fingerprint IS NULL)
  OR (state='handled' AND version=1 AND handled_by IS NOT NULL AND length(btrim(handling_reason)) BETWEEN 1 AND 2000 AND handled_at IS NOT NULL AND length(btrim(idempotency_key)) BETWEEN 1 AND 200 AND request_fingerprint IS NOT NULL))
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_acceptance_missed_receipt ON public.product_acceptance_missed_schedules(handled_by,idempotency_key) WHERE handled_by IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_acceptance_missed_pending ON public.product_acceptance_missed_schedules(environment,policy_key,state,id);
CREATE OR REPLACE FUNCTION public.product_acceptance_guard_missed_schedule() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP='DELETE' THEN RAISE EXCEPTION 'missed schedule audit cannot be deleted' USING ERRCODE='23514'; END IF;
 IF OLD.state='handled' OR NEW.id IS DISTINCT FROM OLD.id OR NEW.environment IS DISTINCT FROM OLD.environment
 OR NEW.policy_key IS DISTINCT FROM OLD.policy_key OR NEW.week_start IS DISTINCT FROM OLD.week_start
 OR NEW.scheduled_at IS DISTINCT FROM OLD.scheduled_at OR NEW.detected_at IS DISTINCT FROM OLD.detected_at
 OR NEW.reason_code IS DISTINCT FROM OLD.reason_code OR NEW.state<>'handled'
 THEN RAISE EXCEPTION 'missed schedule identity and handling audit are immutable' USING ERRCODE='23514'; END IF;
 RETURN NEW;
END;
$$;
DROP TRIGGER IF EXISTS trg_acceptance_missed_audit ON public.product_acceptance_missed_schedules;
CREATE TRIGGER trg_acceptance_missed_audit BEFORE UPDATE OR DELETE ON public.product_acceptance_missed_schedules FOR EACH ROW EXECUTE FUNCTION public.product_acceptance_guard_missed_schedule();

ALTER TABLE public.product_acceptance_missed_schedules DROP CONSTRAINT IF EXISTS product_acceptance_missed_schedules_reason_code_check;
ALTER TABLE public.product_acceptance_missed_schedules ADD CONSTRAINT product_acceptance_missed_schedules_reason_code_check CHECK (reason_code IN ('timer_late','worker_busy','establishment_failed','unobserved_plan'));

-- Latest accepted observation prevents a delayed old process from undoing a
-- newer disable/change even when its original plan never reached PostgreSQL.
CREATE TABLE IF NOT EXISTS public.product_acceptance_schedule_configuration (
 environment text NOT NULL,
 policy_key text NOT NULL,
 observed_at timestamptz NOT NULL,
 enabled boolean NOT NULL,
 config_fingerprint text NOT NULL,
 PRIMARY KEY(environment,policy_key),
 CHECK (NOT enabled OR length(btrim(config_fingerprint)) BETWEEN 1 AND 512)
);

-- An observed plan is not a batch and contains no sampling/person data. Only
-- actual future observations can be armed; recovery never invents past plans.
CREATE TABLE IF NOT EXISTS public.product_acceptance_schedule_observations (
 id uuid PRIMARY KEY,
 environment text NOT NULL CHECK (length(btrim(environment))>0),
 policy_key text NOT NULL CHECK (length(btrim(policy_key))>0),
 initial_week_start date NOT NULL CHECK (extract(isodow FROM initial_week_start)=1),
 config_fingerprint text NOT NULL CHECK (length(btrim(config_fingerprint)) BETWEEN 1 AND 512),
 scheduled_at timestamptz NOT NULL,
 observed_at timestamptz NOT NULL,
 state text NOT NULL DEFAULT 'armed' CHECK (state IN ('armed','superseded','missed','established')),
 resolved_at timestamptz,
 run_id uuid REFERENCES public.product_acceptance_runs(id),
 missed_schedule_id uuid REFERENCES public.product_acceptance_missed_schedules(id),
 CHECK (scheduled_at>observed_at),
 CHECK ((state='armed' AND resolved_at IS NULL AND run_id IS NULL AND missed_schedule_id IS NULL)
 OR (state='superseded' AND resolved_at IS NOT NULL AND run_id IS NULL AND missed_schedule_id IS NULL)
 OR (state='missed' AND resolved_at IS NOT NULL AND run_id IS NULL AND missed_schedule_id IS NOT NULL)
 OR (state='established' AND resolved_at IS NOT NULL AND run_id IS NOT NULL AND missed_schedule_id IS NULL))
);
CREATE INDEX IF NOT EXISTS idx_acceptance_schedule_observed_due ON public.product_acceptance_schedule_observations(environment,policy_key,scheduled_at,id) WHERE state='armed';
CREATE OR REPLACE FUNCTION public.product_acceptance_guard_schedule_observation() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP='DELETE' THEN RAISE EXCEPTION 'schedule observation audit cannot be deleted' USING ERRCODE='23514'; END IF;
 IF OLD.state<>'armed' OR NEW.id IS DISTINCT FROM OLD.id OR NEW.environment IS DISTINCT FROM OLD.environment
 OR NEW.policy_key IS DISTINCT FROM OLD.policy_key OR NEW.initial_week_start IS DISTINCT FROM OLD.initial_week_start
 OR NEW.config_fingerprint IS DISTINCT FROM OLD.config_fingerprint OR NEW.scheduled_at IS DISTINCT FROM OLD.scheduled_at
 OR NEW.observed_at IS DISTINCT FROM OLD.observed_at OR NEW.state NOT IN ('superseded','missed','established')
 THEN RAISE EXCEPTION 'schedule observation identity and resolution are immutable' USING ERRCODE='23514'; END IF;
 RETURN NEW;
END;
$$;
DROP TRIGGER IF EXISTS trg_acceptance_schedule_observation_audit ON public.product_acceptance_schedule_observations;
CREATE TRIGGER trg_acceptance_schedule_observation_audit BEFORE UPDATE OR DELETE ON public.product_acceptance_schedule_observations FOR EACH ROW EXECUTE FUNCTION public.product_acceptance_guard_schedule_observation();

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
CREATE OR REPLACE FUNCTION public.product_acceptance_guard_alert_delivery() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP='DELETE' THEN RAISE EXCEPTION 'alert delivery audit cannot be deleted' USING ERRCODE='23514'; END IF;
 IF NEW.id IS DISTINCT FROM OLD.id OR NEW.environment IS DISTINCT FROM OLD.environment OR NEW.policy_key IS DISTINCT FROM OLD.policy_key
 OR NEW.recipient_id IS DISTINCT FROM OLD.recipient_id OR NEW.version IS DISTINCT FROM OLD.version OR NEW.payload IS DISTINCT FROM OLD.payload
 OR (OLD.state IN ('sent','skipped') AND (NEW.state IS DISTINCT FROM OLD.state OR NEW.message_id IS DISTINCT FROM OLD.message_id OR NEW.sent_at IS DISTINCT FROM OLD.sent_at))
 THEN RAISE EXCEPTION 'alert identity and committed receipt are immutable' USING ERRCODE='23514'; END IF;
 RETURN NEW;
END;
$$;
DROP TRIGGER IF EXISTS trg_acceptance_alert_delivery_audit ON public.product_acceptance_alert_deliveries;
CREATE TRIGGER trg_acceptance_alert_delivery_audit BEFORE UPDATE OR DELETE ON public.product_acceptance_alert_deliveries FOR EACH ROW EXECUTE FUNCTION public.product_acceptance_guard_alert_delivery();

CREATE TABLE IF NOT EXISTS public.product_acceptance_identity_changes (
 user_id uuid PRIMARY KEY,
 revision bigint NOT NULL DEFAULT 1 CHECK(revision>0),
 completed_revision bigint NOT NULL DEFAULT 0 CHECK(completed_revision>=0 AND completed_revision<=revision),
 requested_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 next_attempt_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 attempts integer NOT NULL DEFAULT 0 CHECK(attempts>=0),
 last_error text
);
CREATE INDEX IF NOT EXISTS idx_acceptance_identity_due ON public.product_acceptance_identity_changes(next_attempt_at,requested_at,user_id) WHERE revision>completed_revision;

CREATE OR REPLACE FUNCTION public.product_acceptance_enqueue_identity(actor uuid) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
 IF actor IS NULL OR actor='00000000-0000-0000-0000-000000000000'::uuid THEN RETURN; END IF;
 INSERT INTO public.product_acceptance_identity_changes(user_id) VALUES(actor)
 ON CONFLICT(user_id) DO UPDATE SET revision=product_acceptance_identity_changes.revision+1,requested_at=clock_timestamp(),next_attempt_at=clock_timestamp(),attempts=0,last_error=NULL;
END;
$$;
CREATE OR REPLACE FUNCTION public.product_acceptance_capture_identity() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE before_row jsonb; after_row jsonb; actor uuid; prior_actor uuid; affected text;
BEGIN
 IF TG_OP<>'INSERT' THEN before_row=to_jsonb(OLD); END IF;
 IF TG_OP<>'DELETE' THEN after_row=to_jsonb(NEW); END IF;
 IF TG_TABLE_NAME='roles' THEN
  IF TG_OP='INSERT' THEN RETURN NEW; END IF;
  IF TG_OP='UPDATE' AND jsonb_build_array(before_row->'id',before_row->'role_key',before_row->'status',before_row->'deleted_at')=jsonb_build_array(after_row->'id',after_row->'role_key',after_row->'status',after_row->'deleted_at') THEN RETURN NEW; END IF;
  IF to_regclass('public.user_roles') IS NOT NULL THEN
   FOR affected IN EXECUTE 'SELECT DISTINCT user_id::text FROM public.user_roles WHERE role_id::text=$1' USING before_row->>'id' LOOP
    PERFORM public.product_acceptance_enqueue_identity(affected::uuid);
   END LOOP;
  END IF;
  IF to_regclass('public.requirement_participants') IS NOT NULL THEN
   FOR affected IN EXECUTE 'SELECT DISTINCT user_id::text FROM public.requirement_participants WHERE role_id::text=$1' USING before_row->>'id' LOOP
    PERFORM public.product_acceptance_enqueue_identity(affected::uuid);
   END LOOP;
  END IF;
 ELSE
  IF TG_TABLE_NAME='users' THEN
   IF TG_OP='UPDATE' AND jsonb_build_array(before_row->'id',before_row->'status',before_row->'deleted_at')=jsonb_build_array(after_row->'id',after_row->'status',after_row->'deleted_at') THEN RETURN NEW; END IF;
   actor=COALESCE(after_row->>'id',before_row->>'id')::uuid;
   prior_actor=(before_row->>'id')::uuid;
  ELSIF TG_TABLE_NAME='resource_pool_profiles' THEN
   IF TG_OP='UPDATE' AND jsonb_build_array(before_row->'user_id',before_row->'in_sync_scope',before_row->'employment_status',before_row->'is_owner')=jsonb_build_array(after_row->'user_id',after_row->'in_sync_scope',after_row->'employment_status',after_row->'is_owner') THEN RETURN NEW; END IF;
   actor=COALESCE(after_row->>'user_id',before_row->>'user_id')::uuid;
   prior_actor=(before_row->>'user_id')::uuid;
  ELSE
   IF TG_OP='UPDATE' AND jsonb_build_array(before_row->'user_id',before_row->'role_id',before_row->'deleted_at',before_row->'created_at')=jsonb_build_array(after_row->'user_id',after_row->'role_id',after_row->'deleted_at',after_row->'created_at') THEN RETURN NEW; END IF;
   actor=COALESCE(after_row->>'user_id',before_row->>'user_id')::uuid;
   prior_actor=(before_row->>'user_id')::uuid;
  END IF;
  IF prior_actor IS DISTINCT FROM actor THEN PERFORM public.product_acceptance_enqueue_identity(prior_actor); END IF;
  PERFORM public.product_acceptance_enqueue_identity(actor);
 END IF;
 IF TG_OP='DELETE' THEN RETURN OLD; END IF;
 RETURN NEW;
END;
$$;
-- Foundation tables exist before feature deployment. Minimal/bootstrap schemas
-- can apply this migration again after their foundation is installed.
DO $$ DECLARE target text; BEGIN
 FOREACH target IN ARRAY ARRAY['users','resource_pool_profiles','user_roles','roles'] LOOP
  IF to_regclass('public.'||target) IS NOT NULL THEN
   EXECUTE format('DROP TRIGGER IF EXISTS trg_acceptance_identity ON public.%I',target);
   EXECUTE format('CREATE TRIGGER trg_acceptance_identity BEFORE INSERT OR UPDATE OR DELETE ON public.%I FOR EACH ROW EXECUTE FUNCTION public.product_acceptance_capture_identity()',target);
  END IF;
 END LOOP;
END $$;

-- Private requirement-level invalidations for non-personnel source changes.
CREATE TABLE IF NOT EXISTS public.product_acceptance_source_changes (
 requirement_id uuid PRIMARY KEY,
 revision bigint NOT NULL DEFAULT 1 CHECK(revision>0),
 completed_revision bigint NOT NULL DEFAULT 0 CHECK(completed_revision>=0 AND completed_revision<=revision),
 requested_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 next_attempt_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 attempts integer NOT NULL DEFAULT 0 CHECK(attempts>=0),
 last_error text
);
CREATE INDEX IF NOT EXISTS idx_acceptance_source_due ON public.product_acceptance_source_changes(next_attempt_at,requested_at,requirement_id) WHERE revision>completed_revision;
CREATE OR REPLACE FUNCTION public.product_acceptance_enqueue_source(source_id uuid) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
 IF source_id IS NULL OR source_id='00000000-0000-0000-0000-000000000000'::uuid THEN RETURN; END IF;
 INSERT INTO public.product_acceptance_source_changes(requirement_id) VALUES(source_id)
 ON CONFLICT(requirement_id) DO UPDATE SET revision=product_acceptance_source_changes.revision+1,requested_at=clock_timestamp(),next_attempt_at=clock_timestamp(),attempts=0,last_error=NULL;
END;
$$;
CREATE OR REPLACE FUNCTION public.product_acceptance_capture_source() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE before_row jsonb; after_row jsonb; affected text; old_id text; new_id text; affected_query text;
BEGIN
 IF TG_OP<>'INSERT' THEN before_row=to_jsonb(OLD); END IF;
 IF TG_OP<>'DELETE' THEN after_row=to_jsonb(NEW); END IF;
 IF TG_TABLE_NAME='requirements' THEN
  IF TG_OP='UPDATE' AND jsonb_build_array(before_row->'id',before_row->'project_id',before_row->'lead_business_id',before_row->'info_review_complexity',before_row->'deleted_at',before_row->'title',before_row->'requirement_no')=jsonb_build_array(after_row->'id',after_row->'project_id',after_row->'lead_business_id',after_row->'info_review_complexity',after_row->'deleted_at',after_row->'title',after_row->'requirement_no') THEN RETURN NEW; END IF;
  old_id=before_row->>'id'; new_id=after_row->>'id';
  PERFORM public.product_acceptance_enqueue_source(old_id::uuid);
  IF new_id IS DISTINCT FROM old_id THEN PERFORM public.product_acceptance_enqueue_source(new_id::uuid); END IF;
 ELSIF TG_TABLE_NAME='spaces' THEN
  IF TG_OP='UPDATE' AND jsonb_build_array(before_row->'id',before_row->'status',before_row->'deleted_at')=jsonb_build_array(after_row->'id',after_row->'status',after_row->'deleted_at') THEN RETURN NEW; END IF;
  old_id=before_row->>'id'; new_id=after_row->>'id';
  IF to_regclass('public.requirements') IS NOT NULL AND to_regclass('public.projects') IS NOT NULL THEN
   FOR affected IN EXECUTE 'SELECT r.id::text FROM public.requirements r JOIN public.projects p ON p.id=r.project_id WHERE p.space_id::text=$1 OR p.space_id::text=$2 ORDER BY r.id' USING old_id,new_id LOOP
    PERFORM public.product_acceptance_enqueue_source(affected::uuid);
   END LOOP;
  END IF;
 ELSIF TG_TABLE_NAME='requirement_business_line' THEN
  IF COALESCE(before_row->>'business_type','')<>'LEAD' AND COALESCE(after_row->>'business_type','')<>'LEAD' THEN
   IF TG_OP='DELETE' THEN RETURN OLD; END IF; RETURN NEW;
  END IF;
  IF TG_OP='UPDATE' AND jsonb_build_array(before_row->'requirement_id',before_row->'business_id',before_row->'business_type',before_row->'deleted_at')=jsonb_build_array(after_row->'requirement_id',after_row->'business_id',after_row->'business_type',after_row->'deleted_at') THEN RETURN NEW; END IF;
  old_id=before_row->>'requirement_id'; new_id=after_row->>'requirement_id';
  PERFORM public.product_acceptance_enqueue_source(old_id::uuid);
  IF new_id IS DISTINCT FROM old_id THEN PERFORM public.product_acceptance_enqueue_source(new_id::uuid); END IF;
 ELSE
  old_id=before_row->>'id'; new_id=after_row->>'id';
  IF TG_TABLE_NAME='projects' THEN
   IF TG_OP='UPDATE' AND jsonb_build_array(before_row->'id',before_row->'space_id',before_row->'deleted_at')=jsonb_build_array(after_row->'id',after_row->'space_id',after_row->'deleted_at') THEN RETURN NEW; END IF;
   IF to_regclass('public.requirements') IS NOT NULL THEN
    FOR affected IN EXECUTE 'SELECT id::text FROM public.requirements WHERE project_id::text=$1 OR project_id::text=$2 ORDER BY id' USING old_id,new_id LOOP
     PERFORM public.product_acceptance_enqueue_source(affected::uuid);
    END LOOP;
   END IF;
  ELSE
   IF TG_TABLE_NAME='space_business' THEN
    IF TG_OP='UPDATE' AND jsonb_build_array(before_row->'space_id',before_row->'business_id',before_row->'deleted_at')=jsonb_build_array(after_row->'space_id',after_row->'business_id',after_row->'deleted_at') THEN RETURN NEW; END IF;
    old_id=before_row->>'business_id'; new_id=after_row->>'business_id';
   ELSE
    IF TG_OP='UPDATE' AND jsonb_build_array(before_row->'id',before_row->'status',before_row->'deleted_at')=jsonb_build_array(after_row->'id',after_row->'status',after_row->'deleted_at') THEN RETURN NEW; END IF;
   END IF;
   affected_query='SELECT NULL::text AS requirement_id WHERE FALSE';
   IF to_regclass('public.requirements') IS NOT NULL THEN
    affected_query=affected_query||' UNION SELECT id::text FROM public.requirements WHERE lead_business_id::text=$1 OR lead_business_id::text=$2';
   END IF;
   IF to_regclass('public.requirement_business_line') IS NOT NULL THEN
    affected_query=affected_query||' UNION SELECT requirement_id::text FROM public.requirement_business_line WHERE business_type=''LEAD'' AND (business_id::text=$1 OR business_id::text=$2)';
   END IF;
   -- Deduplicate both read paths and acquire retained queue rows in one order.
   FOR affected IN EXECUTE affected_query||' ORDER BY 1' USING old_id,new_id LOOP
    PERFORM public.product_acceptance_enqueue_source(affected::uuid);
   END LOOP;
  END IF;
 END IF;
 IF TG_OP='DELETE' THEN RETURN OLD; END IF;
 RETURN NEW;
END;
$$;
DO $$ DECLARE target text; BEGIN
 FOREACH target IN ARRAY ARRAY['requirements','projects','business','requirement_business_line','spaces','space_business'] LOOP
  IF to_regclass('public.'||target) IS NOT NULL THEN
   EXECUTE format('DROP TRIGGER IF EXISTS trg_acceptance_source ON public.%I',target);
   EXECUTE format('CREATE TRIGGER trg_acceptance_source BEFORE INSERT OR UPDATE OR DELETE ON public.%I FOR EACH ROW EXECUTE FUNCTION public.product_acceptance_capture_source()',target);
  END IF;
 END LOOP;
END $$;

COMMIT;
