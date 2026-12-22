-- Local CLI Conversation v1: PostgreSQL is the sole platform fact store.
-- Frozen by docs/plans/2026-09-28-local-cli-conversation-development-contracts-v1.md.

CREATE TABLE IF NOT EXISTS local_gateway_devices (
    id UUID PRIMARY KEY,
    user_id UUID NOT NULL,
    device_name VARCHAR(128) NOT NULL DEFAULT 'My Mac',
    platform VARCHAR(16) NOT NULL CHECK (platform = 'darwin'),
    arch VARCHAR(16) NOT NULL CHECK (arch IN ('arm64', 'amd64')),
    device_token_hash BYTEA NOT NULL,
    gateway_version VARCHAR(64),
    protocol_version INTEGER,
    capabilities JSONB NOT NULL DEFAULT '[]'::jsonb,
    provider_capabilities JSONB NOT NULL DEFAULT '[]'::jsonb,
    last_boot_id UUID,
    last_connection_id UUID,
    last_seen_at TIMESTAMPTZ,
    bound_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    revoked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_local_gateway_devices_active_user
    ON local_gateway_devices(user_id) WHERE revoked_at IS NULL;
CREATE UNIQUE INDEX IF NOT EXISTS uq_local_gateway_devices_token_hash
    ON local_gateway_devices(device_token_hash);

CREATE TABLE IF NOT EXISTS local_conversations (
    id UUID PRIMARY KEY,
    user_id UUID NOT NULL,
    requirement_id UUID,
    work_item_id UUID,
    gateway_id UUID,
    title VARCHAR(255) NOT NULL,
    provider VARCHAR(16) CHECK (provider IN ('codex', 'cursor', 'claude')),
    provider_locked_at TIMESTAMPTZ,
    current_provider_session_id TEXT,
    workspace_ref VARCHAR(128),
    last_model VARCHAR(255),
    status VARCHAR(16) NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'archived')),
    state_version BIGINT NOT NULL DEFAULT 1,
    archived_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT fk_local_conversation_gateway FOREIGN KEY (gateway_id) REFERENCES local_gateway_devices(id)
);

CREATE INDEX IF NOT EXISTS idx_local_conversations_user_status_updated
    ON local_conversations(user_id, status, updated_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_local_conversations_user_requirement_updated
    ON local_conversations(user_id, requirement_id, updated_at DESC) WHERE requirement_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_local_conversations_user_work_item_updated
    ON local_conversations(user_id, work_item_id, updated_at DESC) WHERE work_item_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS local_conversation_messages (
    id UUID PRIMARY KEY,
    conversation_id UUID NOT NULL REFERENCES local_conversations(id),
    run_id UUID,
    reply_to_message_id UUID,
    role VARCHAR(16) NOT NULL CHECK (role IN ('user', 'assistant', 'system')),
    content TEXT NOT NULL,
    content_meta JSONB NOT NULL DEFAULT '{}'::jsonb,
    client_request_id UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT fk_local_message_reply FOREIGN KEY (reply_to_message_id) REFERENCES local_conversation_messages(id)
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_local_messages_client_request
    ON local_conversation_messages(conversation_id, client_request_id)
    WHERE client_request_id IS NOT NULL AND role = 'user';
CREATE INDEX IF NOT EXISTS idx_local_messages_conversation_created
    ON local_conversation_messages(conversation_id, created_at ASC, id ASC);

CREATE TABLE IF NOT EXISTS local_conversation_runs (
    id UUID PRIMARY KEY,
    conversation_id UUID NOT NULL REFERENCES local_conversations(id),
    user_id UUID NOT NULL,
    user_message_id UUID NOT NULL REFERENCES local_conversation_messages(id),
    assistant_message_id UUID,
    gateway_id UUID REFERENCES local_gateway_devices(id),
    provider VARCHAR(16) NOT NULL CHECK (provider IN ('codex', 'cursor', 'claude')),
    model VARCHAR(255),
    provider_session_id_before TEXT,
    provider_session_id_after TEXT,
    workspace_ref VARCHAR(128),
    agent_snapshot JSONB NOT NULL DEFAULT '{}'::jsonb,
    skill_refs JSONB NOT NULL DEFAULT '[]'::jsonb,
    local_skill_refs JSONB NOT NULL DEFAULT '[]'::jsonb,
    file_refs JSONB NOT NULL DEFAULT '[]'::jsonb,
    prompt_snapshot TEXT NOT NULL,
    status VARCHAR(32) NOT NULL,
    status_reason_code VARCHAR(128),
    status_reason_message TEXT,
    dispatch_version INTEGER NOT NULL DEFAULT 1,
    dispatch_request_id UUID,
    accepted_boot_id UUID,
    state_version BIGINT NOT NULL DEFAULT 1,
    persisted_through_seq BIGINT NOT NULL DEFAULT 0,
    final_text TEXT,
    usage JSONB NOT NULL DEFAULT '{}'::jsonb,
    exit_code INTEGER,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    dispatched_at TIMESTAMPTZ,
    accepted_at TIMESTAMPTZ,
    started_at TIMESTAMPTZ,
    stopping_at TIMESTAMPTZ,
    unconfirmed_at TIMESTAMPTZ,
    finished_at TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT ck_local_run_status CHECK (status IN (
        'queued', 'dispatched', 'running', 'running_unconfirmed', 'stopping',
        'completed', 'failed', 'stopped', 'cancelled', 'interrupted'
    )),
    CONSTRAINT uq_local_run_user_message UNIQUE (user_message_id),
    CONSTRAINT fk_local_run_assistant_message FOREIGN KEY (assistant_message_id) REFERENCES local_conversation_messages(id)
);

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM pg_constraint
        WHERE conname = 'fk_local_message_run'
          AND connamespace = current_schema()::regnamespace
    ) THEN
        ALTER TABLE local_conversation_messages
            ADD CONSTRAINT fk_local_message_run FOREIGN KEY (run_id) REFERENCES local_conversation_runs(id);
    END IF;
END $$;

CREATE UNIQUE INDEX IF NOT EXISTS uq_local_messages_run_assistant
    ON local_conversation_messages(run_id) WHERE run_id IS NOT NULL AND role = 'assistant';
CREATE UNIQUE INDEX IF NOT EXISTS uq_local_runs_one_active_per_conversation
    ON local_conversation_runs(conversation_id)
    WHERE status IN ('dispatched', 'running', 'running_unconfirmed', 'stopping');
CREATE INDEX IF NOT EXISTS idx_local_runs_conversation_created
    ON local_conversation_runs(conversation_id, created_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_local_runs_gateway_dispatch
    ON local_conversation_runs(gateway_id, status, created_at ASC)
    WHERE status IN ('queued', 'dispatched');
CREATE INDEX IF NOT EXISTS idx_local_runs_gateway_active
    ON local_conversation_runs(gateway_id, status)
    WHERE status IN ('running', 'running_unconfirmed', 'stopping');

CREATE TABLE IF NOT EXISTS local_conversation_run_events (
    run_id UUID NOT NULL REFERENCES local_conversation_runs(id),
    seq BIGINT NOT NULL CHECK (seq > 0),
    conversation_id UUID NOT NULL REFERENCES local_conversations(id),
    event_type VARCHAR(32) NOT NULL,
    event_name VARCHAR(64) NOT NULL,
    execution_boot_id UUID NOT NULL,
    data JSONB NOT NULL DEFAULT '{}'::jsonb,
    raw_payload JSONB,
    payload_sha256 BYTEA NOT NULL,
    emitted_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at TIMESTAMPTZ NOT NULL DEFAULT (now() + INTERVAL '90 days'),
    PRIMARY KEY (run_id, seq),
    CONSTRAINT ck_local_run_event_type CHECK (event_type IN (
        'lifecycle', 'provider_session', 'text', 'thinking', 'tool_use',
        'tool_result', 'usage', 'error', 'diagnostic'
    ))
);

CREATE INDEX IF NOT EXISTS idx_local_run_events_conversation_created
    ON local_conversation_run_events(conversation_id, created_at ASC);
CREATE INDEX IF NOT EXISTS idx_local_run_events_expiry
    ON local_conversation_run_events(expires_at);
