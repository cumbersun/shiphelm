-- TEST ENVIRONMENT ONLY. Keep acceptance writes/workers stopped during the switch.
-- Requires a verified backup and explicit session opt-in:
-- SET codrive.allow_test_acceptance_alignment = 'on';
-- Execute in ONE transaction with the trigger cleanup and REQ-12387 migration.
-- This file intentionally has no BEGIN/COMMIT; the caller owns atomicity.
DO $$ BEGIN
    IF current_setting('codrive.allow_test_acceptance_alignment',true) IS DISTINCT FROM 'on' THEN
        RAISE EXCEPTION 'test-only alignment requires explicit session opt-in';
    END IF;
    IF to_regclass('public.mission_acceptance_result_history') IS NULL
       OR EXISTS (SELECT 1 FROM pg_attribute WHERE attrelid='public.product_acceptance_action_receipts'::regclass AND attname='receipt_scope' AND NOT attisdropped)
       OR EXISTS (SELECT 1 FROM pg_namespace WHERE nspname='acceptance_legacy_20261120_req12387') THEN
        RAISE EXCEPTION 'unexpected baseline or alignment already applied; do not repeat';
    END IF;
END $$;

CREATE SCHEMA acceptance_legacy_20261120_req12387;

-- Keep a complete immutable-by-convention copy of the old command journal.
CREATE TABLE acceptance_legacy_20261120_req12387.product_acceptance_action_receipts
    AS TABLE public.product_acceptance_action_receipts;

ALTER TABLE public.product_acceptance_action_receipts
    ADD COLUMN id uuid NOT NULL DEFAULT gen_random_uuid(),
    ADD COLUMN receipt_scope text NOT NULL DEFAULT 'mission',
    ADD COLUMN scope_id uuid,
    ADD COLUMN requirement_id uuid,
    ADD COLUMN selection_id uuid,
    ADD COLUMN reviewer_id uuid,
    ADD COLUMN assignment_version bigint,
    ADD COLUMN old_result text,
    ADD COLUMN new_result text,
    ADD COLUMN result_version bigint,
    ADD COLUMN event_id uuid,
    ADD COLUMN explanation text NOT NULL DEFAULT '';
UPDATE public.product_acceptance_action_receipts SET scope_id=mission_id;
ALTER TABLE public.product_acceptance_action_receipts
    ALTER COLUMN scope_id SET NOT NULL,
    ALTER COLUMN response SET DEFAULT '{}',
    ALTER COLUMN receipt_scope DROP DEFAULT,
    DROP CONSTRAINT product_acceptance_action_receipts_pkey;
ALTER TABLE public.product_acceptance_action_receipts
    ALTER COLUMN mission_id DROP NOT NULL,
    ADD PRIMARY KEY(id),
    ADD CONSTRAINT uq_acceptance_receipt_scope UNIQUE(receipt_scope,scope_id,idempotency_key);

INSERT INTO public.product_acceptance_action_receipts
    (id,receipt_scope,scope_id,mission_id,idempotency_key,request_fingerprint,old_result,new_result,result_version,actor_id,event_id,created_at,explanation,action)
SELECT id,'result_history',mission_id,mission_id,idempotency_key,request_fingerprint,old_result,new_result,result_version,actor_id,event_id,created_at,explanation,'result_history'
FROM public.mission_acceptance_result_history;

INSERT INTO public.product_acceptance_action_receipts
    (receipt_scope,scope_id,actor_id,idempotency_key,request_fingerprint,action,requirement_id,selection_id,reason,response,created_at)
SELECT 'management',actor_id,actor_id,idempotency_key,request_fingerprint,action,requirement_id,selection_id,reason,response,created_at
FROM public.product_acceptance_management_receipts;

INSERT INTO public.product_acceptance_action_receipts
    (id,receipt_scope,scope_id,idempotency_key,selection_id,assignment_version,reviewer_id,actor_id,reason,created_at,action,request_fingerprint)
SELECT id,'assignment',selection_id,version::text,selection_id,version,reviewer_id,actor_id,reason,created_at,'override_assignment','legacy-assignment'
FROM public.product_acceptance_assignment_overrides;

INSERT INTO public.product_acceptance_action_receipts
    (id,receipt_scope,scope_id,idempotency_key,request_fingerprint,actor_id,action,response,created_at)
SELECT d.id,'notification',d.id,d.id::text,md5(d.payload::text),d.recipient_id,'operational_notice',
       (to_jsonb(d)-'id'-'created_at') || jsonb_build_object('kind','task'),d.created_at
FROM public.product_acceptance_deliveries d;

INSERT INTO public.product_acceptance_action_receipts
    (id,receipt_scope,scope_id,idempotency_key,request_fingerprint,actor_id,action,response,created_at)
SELECT d.id,'notification',d.id,d.id::text,md5(d.payload::text),d.recipient_id,'operational_notice',
       (to_jsonb(d)-'id'-'created_at') || jsonb_build_object('kind','alert','updated_at',COALESCE(d.sent_at,d.created_at)),d.created_at
FROM public.product_acceptance_alert_deliveries d;

WITH states AS MATERIALIZED (
    SELECT s.*,gen_random_uuid() AS migrated_id FROM public.product_acceptance_alert_states s
)
INSERT INTO public.product_acceptance_action_receipts
    (id,receipt_scope,scope_id,idempotency_key,request_fingerprint,actor_id,action,response,created_at)
SELECT migrated_id,'notification',migrated_id,migrated_id::text,s.fingerprint,s.recipient_id,'operational_notice',
       (to_jsonb(s)-'migrated_id') || jsonb_build_object('kind','alert_state','state','digest'),s.updated_at
FROM states s;

CREATE UNIQUE INDEX idx_acceptance_receipt_result_version ON public.product_acceptance_action_receipts(mission_id,result_version) WHERE receipt_scope='result_history';
CREATE UNIQUE INDEX idx_acceptance_receipt_result_event ON public.product_acceptance_action_receipts(event_id) WHERE receipt_scope='result_history';
CREATE UNIQUE INDEX idx_acceptance_receipt_assignment_version ON public.product_acceptance_action_receipts(selection_id,assignment_version) WHERE receipt_scope='assignment';
CREATE INDEX idx_acceptance_receipt_assignment_load ON public.product_acceptance_action_receipts(reviewer_id,created_at) WHERE receipt_scope='assignment';
CREATE INDEX idx_acceptance_receipt_selection ON public.product_acceptance_action_receipts(selection_id);
CREATE UNIQUE INDEX idx_acceptance_notice_task_identity ON public.product_acceptance_action_receipts((response->>'mission_id'),(response->>'event_key'),(response->>'recipient_id')) WHERE receipt_scope='notification' AND response->>'kind'='task';
CREATE UNIQUE INDEX idx_acceptance_notice_alert_identity ON public.product_acceptance_action_receipts((response->>'environment'),(response->>'policy_key'),(response->>'recipient_id'),(response->>'version')) WHERE receipt_scope='notification' AND response->>'kind'='alert';
CREATE UNIQUE INDEX idx_acceptance_notice_alert_state ON public.product_acceptance_action_receipts((response->>'environment'),(response->>'policy_key'),(response->>'recipient_id')) WHERE receipt_scope='notification' AND response->>'kind'='alert_state';
CREATE INDEX idx_acceptance_notice_ready ON public.product_acceptance_action_receipts((response->>'kind'),(response->>'state'),created_at,id) WHERE receipt_scope='notification';
ALTER TABLE public.product_acceptance_action_receipts ADD CONSTRAINT chk_acceptance_notice CHECK(receipt_scope<>'notification' OR COALESCE((scope_id=id AND response->>'recipient_id' IS NOT NULL AND response->'payload' IS NOT NULL AND response->>'kind' IN ('task','alert','alert_state') AND response->>'state' IN ('pending','sending','sent','error','skipped','digest') AND ((response->>'kind'='alert_state')=(response->>'state'='digest')) AND (response->>'kind'<>'task' OR (response->>'mission_id' IS NOT NULL AND response->>'event_key' IS NOT NULL)) AND (response->>'kind'='task' OR (response->>'environment' IS NOT NULL AND response->>'policy_key' IS NOT NULL AND (response->>'version')::bigint>0))),false));

-- Archive retired tables rather than delete their business/audit rows.
DO $$
DECLARE item record;
BEGIN
    FOR item IN SELECT tablename FROM pg_tables
        WHERE schemaname='public'
          AND (tablename LIKE 'product\_acceptance\_%' ESCAPE '\' OR tablename LIKE 'mission\_acceptance\_%' ESCAPE '\')
          AND tablename NOT IN ('product_acceptance_runs','product_acceptance_run_candidates','product_acceptance_claims','product_acceptance_snapshots','product_acceptance_selections','mission_acceptance_records','product_acceptance_action_receipts')
    LOOP
        EXECUTE format('ALTER TABLE public.%I SET SCHEMA acceptance_legacy_20261120_req12387',item.tablename);
    END LOOP;
    -- Archived evidence retains its IDs without blocking later normal test-run cleanup.
    -- Keep archive-to-archive relations; detach only archive-to-live foreign keys.
    FOR item IN
        SELECT c.conname,cl.relname
        FROM pg_constraint c JOIN pg_class cl ON cl.oid=c.conrelid
        JOIN pg_namespace n ON n.oid=cl.relnamespace
        JOIN pg_class target ON target.oid=c.confrelid JOIN pg_namespace tn ON tn.oid=target.relnamespace
        WHERE c.contype='f' AND n.nspname='acceptance_legacy_20261120_req12387' AND tn.nspname='public'
    LOOP
        EXECUTE format('ALTER TABLE acceptance_legacy_20261120_req12387.%I DROP CONSTRAINT %I',item.relname,item.conname);
    END LOOP;
END $$;
