-- Persist the exact card payload and send key before contacting Lark so an
-- uncertain HTTP outcome can be reconciled without regenerating the summary.
CREATE TABLE IF NOT EXISTS lark_abee_daily_summary_send_intents (
    job_id       uuid PRIMARY KEY REFERENCES lark_abee_daily_summary_jobs(id),
    chat_id      varchar(128) NOT NULL,
    intent_id    varchar(128) NOT NULL UNIQUE,
    content      text NOT NULL,
    content_hash char(64) NOT NULL,
    status       varchar(16) NOT NULL DEFAULT 'PREPARED'
                 CHECK (status IN ('PREPARED', 'SEND_UNKNOWN', 'SENT')),
    message_id   varchar(128),
    sent_at      timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT ck_lark_abee_daily_summary_send_result CHECK (
      (status = 'SENT' AND message_id IS NOT NULL AND sent_at IS NOT NULL)
      OR (status <> 'SENT' AND message_id IS NULL AND sent_at IS NULL)
    )
);
