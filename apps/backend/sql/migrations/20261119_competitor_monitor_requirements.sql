-- Apply after 20261117_competitor_monitor_notifications.sql before enabling the entry.
BEGIN;
CREATE TABLE IF NOT EXISTS competitor_monitor_requirements (
 delivery_id TEXT NOT NULL REFERENCES competitor_monitor_deliveries(id),
 item_id TEXT NOT NULL,
 requirement_id UUID NOT NULL REFERENCES requirements(id),
 created_by UUID NOT NULL REFERENCES users(id),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 PRIMARY KEY(delivery_id,item_id)
);
ALTER TABLE competitor_monitor_deliveries DROP CONSTRAINT IF EXISTS competitor_monitor_deliveries_kind_check;
ALTER TABLE competitor_monitor_deliveries ADD CONSTRAINT competitor_monitor_deliveries_kind_check CHECK (kind IN ('summary','detail','requirement'));
COMMIT;
