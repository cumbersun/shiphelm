-- Minimal Backend-owned competitor report snapshots and durable notification intents.
-- Deployment must apply this migration before enabling CompetitorMonitor.
BEGIN;
CREATE TABLE IF NOT EXISTS competitor_monitor_reports (
 id TEXT PRIMARY KEY,
 monitor_id UUID NOT NULL,
 run_id VARCHAR(128) NOT NULL,
 body TEXT NOT NULL,
 digest VARCHAR(64) NOT NULL,
 prepared BOOLEAN NOT NULL DEFAULT FALSE,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 UNIQUE (monitor_id, run_id)
);
CREATE TABLE IF NOT EXISTS competitor_monitor_deliveries (
 id TEXT PRIMARY KEY,
 report_id TEXT NOT NULL REFERENCES competitor_monitor_reports(id),
 kind TEXT NOT NULL CHECK (kind IN ('summary','detail')),
 parent_id TEXT NOT NULL DEFAULT '',
 chat_id TEXT NOT NULL,
 tenant_id TEXT NOT NULL,
 item_ids TEXT NOT NULL,
 payload TEXT NOT NULL DEFAULT '',
 state TEXT NOT NULL CHECK (state IN ('pending','sending','sent','failed','unknown','split')),
 attempts INTEGER NOT NULL DEFAULT 0,
 claim_id TEXT NOT NULL DEFAULT '',
 lease_until TIMESTAMPTZ,
 first_attempt_at TIMESTAMPTZ,
 next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 message_id TEXT NOT NULL DEFAULT '',
 last_error TEXT NOT NULL DEFAULT '',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
-- The notification worker no longer carries a tenant ID on its delivery model.
ALTER TABLE competitor_monitor_deliveries ALTER COLUMN tenant_id SET DEFAULT '';
CREATE INDEX IF NOT EXISTS competitor_monitor_pending ON competitor_monitor_deliveries(state,next_attempt_at);
CREATE INDEX IF NOT EXISTS competitor_monitor_preparation ON competitor_monitor_reports(prepared,created_at);
CREATE UNIQUE INDEX IF NOT EXISTS competitor_monitor_detail_once ON competitor_monitor_deliveries(parent_id,item_ids) WHERE kind='detail';
CREATE TABLE IF NOT EXISTS competitor_monitor_item_claims (
 dedupe_key VARCHAR(64) PRIMARY KEY,
 delivery_id TEXT NOT NULL REFERENCES competitor_monitor_deliveries(id) DEFERRABLE INITIALLY DEFERRED,
 item_id VARCHAR(128) NOT NULL
);
COMMIT;
