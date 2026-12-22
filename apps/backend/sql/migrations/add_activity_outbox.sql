CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE IF NOT EXISTS public.activity_outbox (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    operation_id VARCHAR(128) NOT NULL,
    event_payload JSONB NOT NULL,

    status VARCHAR(32) NOT NULL DEFAULT 'pending',
    retry_count INT NOT NULL DEFAULT 0,
    next_retry_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_error TEXT NULL,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_activity_outbox_status_retry ON public.activity_outbox (status, next_retry_at);
CREATE INDEX IF NOT EXISTS idx_activity_outbox_operation ON public.activity_outbox (operation_id);
