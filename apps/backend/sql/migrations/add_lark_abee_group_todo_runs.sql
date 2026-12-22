-- REQ-6493: durable inference receipt. It records hashes and coordinates only;
-- it is not a task queue or evidence-body store.
CREATE TABLE IF NOT EXISTS lark_abee_group_todo_runs (
    id                    uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    environment           varchar(32)  NOT NULL,
    app_id                varchar(128) NOT NULL,
    chat_id               varchar(128) NOT NULL,
    membership_generation integer      NOT NULL,
    run_kind              varchar(16)  NOT NULL,
    debug_run_id          varchar(128) NOT NULL DEFAULT '',
    resource_partition jsonb NOT NULL DEFAULT '{}'::jsonb,
    source_edit_message_id varchar(128) NOT NULL DEFAULT '',
    window_start          timestamptz  NOT NULL,
    window_end            timestamptz  NOT NULL,
    evidence_digest       char(64)     NOT NULL,
    contract_digest       char(64)     NOT NULL,
    review_digest         char(64),
    review_disposition    varchar(16),
    frozen_at             timestamptz  NOT NULL DEFAULT now(),
    reviewed_at           timestamptz,
    submitted_at          timestamptz,
    CONSTRAINT ck_lark_abee_group_todo_run_scope CHECK (
        environment <> '' AND app_id <> '' AND chat_id <> '' AND
        membership_generation > 0 AND window_start < window_end
    ),
    CONSTRAINT ck_lark_abee_group_todo_run_kind CHECK (
        (run_kind = 'daily' AND debug_run_id = '') OR
        (run_kind = 'debug' AND environment = 'test' AND debug_run_id <> '')
    ),
    CONSTRAINT ck_lark_abee_group_todo_run_digests CHECK (
        evidence_digest ~ '^[0-9a-f]{64}$' AND
        contract_digest ~ '^[0-9a-f]{64}$' AND
        (review_digest IS NULL OR review_digest ~ '^[0-9a-f]{64}$')
    ),
    CONSTRAINT ck_lark_abee_group_todo_run_review CHECK (
        (review_digest IS NULL AND review_disposition IS NULL AND reviewed_at IS NULL AND submitted_at IS NULL) OR
        (review_digest IS NOT NULL AND review_disposition IN ('deferred', 'no_todo') AND reviewed_at IS NOT NULL AND submitted_at IS NULL) OR
        (review_digest IS NOT NULL AND review_disposition = 'ready' AND reviewed_at IS NOT NULL AND submitted_at IS NOT NULL)
    ),
    CONSTRAINT uk_lark_abee_group_todo_run_revision UNIQUE (
        environment, app_id, chat_id, membership_generation,
        run_kind, debug_run_id, window_start, window_end,
        evidence_digest, contract_digest
    )
);

COMMENT ON TABLE lark_abee_group_todo_runs IS 'REQ-6493 immutable evidence window and review receipts; no Lark side effect implied';

ALTER TABLE lark_abee_group_todo_runs ADD COLUMN IF NOT EXISTS inference_attempt_count integer NOT NULL DEFAULT 0;
