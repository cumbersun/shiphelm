-- REQ-5263: reuse ordinary task notifications, retire the dedicated delivery table.
-- Pause acceptance writes and workers; ordinary services may continue.
-- All old intents (including pending task notifications) keep their UUID/body/lease.
BEGIN;
SET LOCAL lock_timeout = '5s';
SELECT pg_advisory_xact_lock(hashtextextended('product_acceptance/compact-storage',0));
ALTER TABLE public.product_acceptance_action_receipts DROP CONSTRAINT IF EXISTS product_acceptance_action_receipts_receipt_scope_check;
ALTER TABLE public.product_acceptance_action_receipts DROP CONSTRAINT IF EXISTS chk_acceptance_receipt_scope;
DO $$ BEGIN
 IF NOT EXISTS(SELECT 1 FROM pg_constraint WHERE conrelid='public.product_acceptance_action_receipts'::regclass AND conname='chk_acceptance_receipt_scope') THEN
 ALTER TABLE public.product_acceptance_action_receipts ADD CONSTRAINT chk_acceptance_receipt_scope CHECK(
 receipt_scope IN ('mission','management','assignment','result_history','notification')
 AND (receipt_scope NOT IN ('mission','result_history') OR (mission_id IS NOT NULL AND scope_id=mission_id))
 AND (receipt_scope<>'management' OR scope_id=actor_id)
 AND (receipt_scope<>'assignment' OR (selection_id IS NOT NULL AND scope_id=selection_id AND assignment_version IS NOT NULL AND assignment_version>0 AND reviewer_id IS NOT NULL))
 AND (receipt_scope<>'result_history' OR (new_result IN ('passed','conditional_passed','failed') AND new_result IS NOT NULL AND result_version IS NOT NULL AND result_version>0 AND event_id IS NOT NULL AND old_result IS DISTINCT FROM new_result)));
 END IF;
END $$;

CREATE UNIQUE INDEX IF NOT EXISTS idx_acceptance_notice_task_identity ON public.product_acceptance_action_receipts((response->>'mission_id'),(response->>'event_key'),(response->>'recipient_id')) WHERE receipt_scope='notification' AND response->>'kind'='task';
CREATE UNIQUE INDEX IF NOT EXISTS idx_acceptance_notice_alert_identity ON public.product_acceptance_action_receipts((response->>'environment'),(response->>'policy_key'),(response->>'recipient_id'),(response->>'version')) WHERE receipt_scope='notification' AND response->>'kind'='alert';
CREATE UNIQUE INDEX IF NOT EXISTS idx_acceptance_notice_alert_state ON public.product_acceptance_action_receipts((response->>'environment'),(response->>'policy_key'),(response->>'recipient_id')) WHERE receipt_scope='notification' AND response->>'kind'='alert_state';
CREATE INDEX IF NOT EXISTS idx_acceptance_notice_ready ON public.product_acceptance_action_receipts((response->>'kind'),(response->>'state'),created_at,id) WHERE receipt_scope='notification';
ALTER TABLE public.product_acceptance_action_receipts DROP CONSTRAINT IF EXISTS chk_acceptance_notice;
ALTER TABLE public.product_acceptance_action_receipts ADD CONSTRAINT chk_acceptance_notice CHECK(receipt_scope<>'notification' OR COALESCE((scope_id=id AND response->>'recipient_id' IS NOT NULL AND response->'payload' IS NOT NULL AND response->>'kind' IN ('task','alert','alert_state') AND response->>'state' IN ('pending','sending','sent','error','skipped','digest') AND ((response->>'kind'='alert_state')=(response->>'state'='digest')) AND (response->>'kind'<>'task' OR (response->>'mission_id' IS NOT NULL AND response->>'event_key' IS NOT NULL)) AND (response->>'kind'='task' OR (response->>'environment' IS NOT NULL AND response->>'policy_key' IS NOT NULL AND (response->>'version')::bigint>0))),false));
DO $$ BEGIN
 IF to_regclass('public.product_acceptance_deliveries') IS NOT NULL THEN
  LOCK TABLE public.product_acceptance_deliveries IN ACCESS EXCLUSIVE MODE;
  INSERT INTO public.product_acceptance_action_receipts(id,receipt_scope,scope_id,idempotency_key,request_fingerprint,actor_id,action,response,created_at)
  SELECT d.id,'notification',d.id,d.id::text,md5(d.payload::text),d.recipient_id,'operational_notice',to_jsonb(d)-'id'-'created_at',d.created_at
  FROM public.product_acceptance_deliveries d;
  DROP TABLE public.product_acceptance_deliveries;
 END IF;
END $$;
COMMIT;
