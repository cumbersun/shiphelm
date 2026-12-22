-- Durable dispatch backoff; retain the immutable run/request/payload identity.
ALTER TABLE local_conversation_runs ADD COLUMN IF NOT EXISTS dispatch_retry_count integer NOT NULL DEFAULT 0;
ALTER TABLE local_conversation_runs ADD COLUMN IF NOT EXISTS next_dispatch_at timestamptz;
CREATE INDEX IF NOT EXISTS idx_local_runs_dispatch_retry ON local_conversation_runs(gateway_id,next_dispatch_at) WHERE status='dispatched' AND accepted_at IS NULL;
ALTER TABLE local_conversation_run_events DROP CONSTRAINT IF EXISTS ck_local_run_event_type;
ALTER TABLE local_conversation_run_events ADD CONSTRAINT ck_local_run_event_type CHECK (event_type IN ('lifecycle','provider_session','text','thinking','tool_use','tool_result','usage','error','diagnostic','result'));
