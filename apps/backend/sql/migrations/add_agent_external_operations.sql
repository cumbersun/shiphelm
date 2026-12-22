-- REQ-6943: durable intents for Mongo/Nexus writes, not a distributed transaction.
-- Additive, no business backfill. Keep rows on rollback to prevent duplicate remote writes.
BEGIN;
CREATE TABLE IF NOT EXISTS public.agent_external_operations (
 operation_id uuid PRIMARY KEY,
 actor_id text NOT NULL,
 tool text NOT NULL,
 target_key text NOT NULL,
 dedupe_key text NOT NULL,
 fingerprint text NOT NULL,
 state text NOT NULL CHECK(state IN ('prepared','succeeded','failed','processing','unknown')),
 attempt integer NOT NULL DEFAULT 1 CHECK(attempt > 0),
 result jsonb NOT NULL DEFAULT '{}'::jsonb,
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(actor_id,tool,target_key,dedupe_key)
);
COMMENT ON TABLE public.agent_external_operations IS 'Agent external write intents and receipts; unknown/prepared must reconcile, never blindly retry';
COMMIT;
