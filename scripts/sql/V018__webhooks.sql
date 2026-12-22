CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE IF NOT EXISTS webhook_subscriptions (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  name TEXT NOT NULL,
  scope_type TEXT NOT NULL,
  scope_id TEXT NOT NULL DEFAULT '',
  preset TEXT NOT NULL DEFAULT '',
  url TEXT NOT NULL,
  method TEXT NOT NULL DEFAULT 'POST',
  timeout_seconds INT NOT NULL DEFAULT 10,
  events JSONB NOT NULL DEFAULT '[]',
  filters JSONB NOT NULL DEFAULT '{}',
  headers JSONB NOT NULL DEFAULT '{}',
  secret_ref TEXT NOT NULL DEFAULT '',
  secret_ciphertext TEXT NOT NULL DEFAULT '',
  signature_algo TEXT NOT NULL DEFAULT 'hmac-sha256',
  signature_header TEXT NOT NULL DEFAULT 'X-Codrive-Signature',
  payload_mode TEXT NOT NULL DEFAULT 'standard',
  payload_template JSONB NOT NULL DEFAULT '{}',
  max_concurrency INT NOT NULL DEFAULT 0,
  max_requests_per_minute INT NOT NULL DEFAULT 0,
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  paused_by_system BOOLEAN NOT NULL DEFAULT FALSE,
  paused_reason TEXT NOT NULL DEFAULT '',
  consecutive_failures INT NOT NULL DEFAULT 0,
  created_by TEXT NOT NULL DEFAULT '',
  updated_by TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS webhook_events (
  id BIGSERIAL PRIMARY KEY,
  event_id UUID NOT NULL UNIQUE,
  event_type TEXT NOT NULL,
  aggregate_type TEXT NOT NULL,
  aggregate_id TEXT NOT NULL,
  object_type TEXT NOT NULL DEFAULT '',
  object_id TEXT NOT NULL DEFAULT '',
  aggregate_version BIGINT NOT NULL DEFAULT 0,
  scope_type TEXT NOT NULL DEFAULT '',
  scope_id TEXT NOT NULL DEFAULT '',
  payload JSONB NOT NULL,
  payload_hash TEXT NOT NULL DEFAULT '',
  actor_user_id TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'pending',
  lane TEXT NOT NULL DEFAULT 'default',
  trace_id TEXT NOT NULL DEFAULT '',
  correlation_id TEXT NOT NULL DEFAULT '',
  causation_id TEXT NOT NULL DEFAULT '',
  occurred_at TIMESTAMPTZ NOT NULL,
  available_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS webhook_deliveries (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  subscription_id UUID NOT NULL REFERENCES webhook_subscriptions(id),
  event_id TEXT NOT NULL,
  event_type TEXT NOT NULL,
  object_type TEXT NOT NULL DEFAULT '',
  object_id TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL,
  attempt_count INT NOT NULL DEFAULT 0,
  next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  request_hash TEXT NOT NULL DEFAULT '',
  response_status INT NOT NULL DEFAULT 0,
  response_body_hash TEXT NOT NULL DEFAULT '',
  error_message TEXT NOT NULL DEFAULT '',
  trace_id TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  UNIQUE(subscription_id, event_id)
);

CREATE TABLE IF NOT EXISTS webhook_delivery_attempts (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  delivery_id UUID NOT NULL REFERENCES webhook_deliveries(id),
  attempt_no INT NOT NULL,
  request_hash TEXT NOT NULL DEFAULT '',
  response_status INT NOT NULL DEFAULT 0,
  response_body_hash TEXT NOT NULL DEFAULT '',
  error_message TEXT NOT NULL DEFAULT '',
  trace_id TEXT NOT NULL DEFAULT '',
  started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  finished_at TIMESTAMPTZ,
  UNIQUE(delivery_id, attempt_no)
);

CREATE TABLE IF NOT EXISTS nexus_integration_connections (
  space_id UUID PRIMARY KEY REFERENCES spaces(id),
  provider TEXT NOT NULL DEFAULT 'Codrive',
  connection_id TEXT NOT NULL,
  external_base_url TEXT NOT NULL DEFAULT '',
  config JSONB NOT NULL DEFAULT '{}',
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_nexus_integration_connections_connection
  ON nexus_integration_connections(connection_id);

CREATE INDEX IF NOT EXISTS idx_webhook_events_dispatch
  ON webhook_events(status, lane, available_at, id);

CREATE INDEX IF NOT EXISTS idx_webhook_events_aggregate
  ON webhook_events(aggregate_type, aggregate_id, aggregate_version);

DROP INDEX IF EXISTS idx_webhook_events_natural_key;
CREATE UNIQUE INDEX IF NOT EXISTS idx_webhook_events_natural_key
  ON webhook_events(event_type, aggregate_type, aggregate_id, aggregate_version, lane, payload_hash);

CREATE INDEX IF NOT EXISTS idx_webhook_deliveries_retry
  ON webhook_deliveries(status, next_attempt_at, id);

CREATE INDEX IF NOT EXISTS idx_webhook_deliveries_object
  ON webhook_deliveries(object_type, object_id, status);

CREATE INDEX IF NOT EXISTS idx_webhook_delivery_attempts_delivery
  ON webhook_delivery_attempts(delivery_id, attempt_no);

ALTER TABLE webhook_subscriptions ADD COLUMN IF NOT EXISTS paused_by_system BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE webhook_subscriptions ADD COLUMN IF NOT EXISTS secret_ciphertext TEXT NOT NULL DEFAULT '';
ALTER TABLE webhook_subscriptions ADD COLUMN IF NOT EXISTS signature_header TEXT NOT NULL DEFAULT 'X-Codrive-Signature';
ALTER TABLE webhook_subscriptions ADD COLUMN IF NOT EXISTS paused_reason TEXT NOT NULL DEFAULT '';
ALTER TABLE webhook_subscriptions ADD COLUMN IF NOT EXISTS consecutive_failures INT NOT NULL DEFAULT 0;
ALTER TABLE webhook_subscriptions ADD COLUMN IF NOT EXISTS max_concurrency INT NOT NULL DEFAULT 0;
ALTER TABLE webhook_subscriptions ADD COLUMN IF NOT EXISTS max_requests_per_minute INT NOT NULL DEFAULT 0;
ALTER TABLE webhook_events ADD COLUMN IF NOT EXISTS trace_id TEXT NOT NULL DEFAULT '';
ALTER TABLE webhook_delivery_attempts ADD COLUMN IF NOT EXISTS trace_id TEXT NOT NULL DEFAULT '';

DO $$
BEGIN
  IF NOT EXISTS (
    SELECT 1 FROM pg_constraint WHERE conname = 'chk_webhook_subscriptions_payload_mode'
  ) THEN
    ALTER TABLE webhook_subscriptions
      ADD CONSTRAINT chk_webhook_subscriptions_payload_mode
      CHECK (payload_mode IN ('standard', 'transformed')) NOT VALID;
  END IF;

  IF NOT EXISTS (
    SELECT 1 FROM pg_constraint WHERE conname = 'chk_webhook_events_status'
  ) THEN
    ALTER TABLE webhook_events
      ADD CONSTRAINT chk_webhook_events_status
      CHECK (status IN ('pending', 'dispatched')) NOT VALID;
  END IF;

  IF NOT EXISTS (
    SELECT 1 FROM pg_constraint WHERE conname = 'chk_webhook_deliveries_status'
  ) THEN
    ALTER TABLE webhook_deliveries
      ADD CONSTRAINT chk_webhook_deliveries_status
      CHECK (status IN ('pending', 'sending', 'succeeded', 'retry_wait', 'failed_final')) NOT VALID;
  END IF;
END $$;
