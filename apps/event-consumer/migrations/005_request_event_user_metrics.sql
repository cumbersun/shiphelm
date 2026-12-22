-- Keep the authenticated actor captured by the backend request-event middleware.
-- Existing rows remain anonymous unless they already contain user_id.
ALTER TABLE request_events
    ADD COLUMN IF NOT EXISTS user_id UUID,
    ADD COLUMN IF NOT EXISTS username TEXT;

CREATE INDEX IF NOT EXISTS idx_request_events_user_metrics
    ON request_events (completed_at, user_id)
    WHERE user_id IS NOT NULL
      AND status = 'completed'
      AND status_code >= 200 AND status_code < 300
      AND method IN ('POST', 'PUT', 'PATCH', 'DELETE');
