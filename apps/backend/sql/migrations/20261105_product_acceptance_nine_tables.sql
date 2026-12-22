-- REQ-5263: 14 -> 9 dedicated tables. Stop ONLY acceptance schedulers/workers
-- and acceptance mutation traffic before this transaction; ordinary features stay up.
-- Deploy matching code before re-enabling acceptance. Do not run with old writers.
BEGIN;
SET LOCAL lock_timeout = '5s';
SELECT pg_advisory_xact_lock(hashtextextended('product_acceptance/compact-storage',0));
ALTER TABLE public.product_acceptance_action_receipts
 ADD COLUMN IF NOT EXISTS id uuid NOT NULL DEFAULT gen_random_uuid(),
 ADD COLUMN IF NOT EXISTS receipt_scope text NOT NULL DEFAULT 'mission',
 ADD COLUMN IF NOT EXISTS scope_id uuid,
 ADD COLUMN IF NOT EXISTS requirement_id uuid,
 ADD COLUMN IF NOT EXISTS selection_id uuid,
 ADD COLUMN IF NOT EXISTS reviewer_id uuid,
 ADD COLUMN IF NOT EXISTS assignment_version bigint,
 ADD COLUMN IF NOT EXISTS old_result text,
 ADD COLUMN IF NOT EXISTS new_result text,
 ADD COLUMN IF NOT EXISTS result_version bigint,
 ADD COLUMN IF NOT EXISTS event_id uuid;
UPDATE public.product_acceptance_action_receipts SET scope_id=mission_id WHERE scope_id IS NULL AND receipt_scope='mission';
ALTER TABLE public.product_acceptance_action_receipts ALTER COLUMN scope_id SET NOT NULL;
ALTER TABLE public.product_acceptance_action_receipts ALTER COLUMN response SET DEFAULT '{}';
ALTER TABLE public.product_acceptance_action_receipts ALTER COLUMN receipt_scope DROP DEFAULT;
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM pg_constraint WHERE conrelid='public.product_acceptance_action_receipts'::regclass AND contype='p' AND pg_get_constraintdef(oid) <> 'PRIMARY KEY (id)') THEN
  ALTER TABLE public.product_acceptance_action_receipts DROP CONSTRAINT product_acceptance_action_receipts_pkey;
  ALTER TABLE public.product_acceptance_action_receipts ADD PRIMARY KEY(id);
 END IF;
END $$;
ALTER TABLE public.product_acceptance_action_receipts ALTER COLUMN mission_id DROP NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS idx_acceptance_receipt_scope ON public.product_acceptance_action_receipts(receipt_scope,scope_id,idempotency_key);
-- Changes below affect review tables only; no shared outbox migration or indexes.
ALTER TABLE public.product_acceptance_deliveries
 ADD COLUMN IF NOT EXISTS kind text NOT NULL DEFAULT 'task',
 ADD COLUMN IF NOT EXISTS environment text,
 ADD COLUMN IF NOT EXISTS policy_key text,
 ADD COLUMN IF NOT EXISTS version bigint,
 ADD COLUMN IF NOT EXISTS fingerprint text,
 ADD COLUMN IF NOT EXISTS updated_at timestamptz NOT NULL DEFAULT now();
ALTER TABLE public.product_acceptance_deliveries ALTER COLUMN mission_id DROP NOT NULL;
ALTER TABLE public.product_acceptance_deliveries ALTER COLUMN event_key DROP NOT NULL;
ALTER TABLE public.product_acceptance_deliveries DROP CONSTRAINT IF EXISTS product_acceptance_deliveries_state_check;
DO $$ BEGIN
 IF to_regclass('public.product_acceptance_management_receipts') IS NOT NULL THEN
  LOCK TABLE public.product_acceptance_management_receipts IN ACCESS EXCLUSIVE MODE;
  INSERT INTO public.product_acceptance_action_receipts(receipt_scope,scope_id,actor_id,idempotency_key,request_fingerprint,action,requirement_id,selection_id,reason,response,created_at)
  SELECT 'management',actor_id,actor_id,idempotency_key,request_fingerprint,action,requirement_id,selection_id,reason,response,created_at FROM public.product_acceptance_management_receipts;
  DROP TABLE public.product_acceptance_management_receipts;
 END IF;
 IF to_regclass('public.product_acceptance_assignment_overrides') IS NOT NULL THEN
  LOCK TABLE public.product_acceptance_assignment_overrides IN ACCESS EXCLUSIVE MODE;
  INSERT INTO public.product_acceptance_action_receipts(id,receipt_scope,scope_id,idempotency_key,selection_id,assignment_version,reviewer_id,actor_id,reason,created_at,action,request_fingerprint)
  SELECT id,'assignment',selection_id,version::text,selection_id,version,reviewer_id,actor_id,reason,created_at,'override_assignment','legacy-assignment' FROM public.product_acceptance_assignment_overrides;
  DROP TABLE public.product_acceptance_assignment_overrides;
 END IF;
 IF to_regclass('public.mission_acceptance_result_history') IS NOT NULL THEN
  LOCK TABLE public.mission_acceptance_result_history IN ACCESS EXCLUSIVE MODE;
  INSERT INTO public.product_acceptance_action_receipts(id,receipt_scope,scope_id,mission_id,idempotency_key,request_fingerprint,old_result,new_result,result_version,actor_id,event_id,created_at,action)
  SELECT id,'result_history',mission_id,mission_id,idempotency_key,request_fingerprint,old_result,new_result,result_version,actor_id,event_id,created_at,'result_history' FROM public.mission_acceptance_result_history;
  DROP TABLE public.mission_acceptance_result_history;
 END IF;
 IF to_regclass('public.product_acceptance_alert_deliveries') IS NOT NULL THEN
  LOCK TABLE public.product_acceptance_alert_deliveries IN ACCESS EXCLUSIVE MODE;
  INSERT INTO public.product_acceptance_deliveries(id,kind,recipient_id,environment,policy_key,version,payload,state,attempt_count,next_attempt_at,lease_until,lease_owner,lease_token,message_id,last_error,sent_at,created_at,updated_at)
  SELECT id,'alert',recipient_id,environment,policy_key,version,payload,state,attempt_count,next_attempt_at,lease_until,lease_owner,lease_token,message_id,last_error,sent_at,created_at,COALESCE(sent_at,created_at) FROM public.product_acceptance_alert_deliveries;
  DROP TABLE public.product_acceptance_alert_deliveries;
 END IF;
 IF to_regclass('public.product_acceptance_alert_states') IS NOT NULL THEN
  LOCK TABLE public.product_acceptance_alert_states IN ACCESS EXCLUSIVE MODE;
  INSERT INTO public.product_acceptance_deliveries(kind,environment,policy_key,recipient_id,version,fingerprint,payload,state,created_at,updated_at)
  SELECT 'alert_state',environment,policy_key,recipient_id,version,fingerprint,payload,'digest',updated_at,updated_at FROM public.product_acceptance_alert_states;
  DROP TABLE public.product_acceptance_alert_states;
 END IF;
END $$;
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
CREATE UNIQUE INDEX IF NOT EXISTS idx_acceptance_receipt_result_version ON public.product_acceptance_action_receipts(mission_id,result_version) WHERE receipt_scope='result_history';
CREATE UNIQUE INDEX IF NOT EXISTS idx_acceptance_receipt_result_event ON public.product_acceptance_action_receipts(event_id) WHERE receipt_scope='result_history';
CREATE UNIQUE INDEX IF NOT EXISTS idx_acceptance_receipt_assignment_version ON public.product_acceptance_action_receipts(selection_id,assignment_version) WHERE receipt_scope='assignment';
CREATE INDEX IF NOT EXISTS idx_acceptance_receipt_assignment_load ON public.product_acceptance_action_receipts(reviewer_id,created_at) WHERE receipt_scope='assignment';
CREATE INDEX IF NOT EXISTS idx_acceptance_receipt_selection ON public.product_acceptance_action_receipts(selection_id);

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

COMMIT;
