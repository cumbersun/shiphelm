ALTER TABLE nexus_outbox
    ADD COLUMN IF NOT EXISTS request_event_id BIGINT;

UPDATE nexus_outbox AS outbox
SET request_event_id = request_event.id
FROM request_events AS request_event
WHERE outbox.request_event_id IS NULL
  AND outbox.correlation_id = request_event.request_id::text;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM pg_constraint
        WHERE conname = 'fk_nexus_outbox_request_event'
          AND conrelid = 'nexus_outbox'::regclass
    ) THEN
        ALTER TABLE nexus_outbox
            ADD CONSTRAINT fk_nexus_outbox_request_event
            FOREIGN KEY (request_event_id)
            REFERENCES request_events(id)
            ON DELETE SET NULL;
    END IF;
END
$$;

CREATE INDEX IF NOT EXISTS idx_nexus_outbox_request_event
    ON nexus_outbox (request_event_id);
