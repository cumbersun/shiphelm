ALTER TABLE request_events
    ADD COLUMN IF NOT EXISTS user_id TEXT,
    ADD COLUMN IF NOT EXISTS username TEXT,
    ADD COLUMN IF NOT EXISTS operation_id TEXT;

CREATE INDEX IF NOT EXISTS idx_request_events_operation_id
    ON request_events (operation_id)
    WHERE operation_id IS NOT NULL AND operation_id <> '';
