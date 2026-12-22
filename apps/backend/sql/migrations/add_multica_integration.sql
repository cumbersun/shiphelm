-- REQ-1490 Codrive -> Mutica integration. No foreign keys: the remote
-- service and historical work items may outlive either local record.
CREATE TABLE IF NOT EXISTS user_integration_credentials (
    id UUID PRIMARY KEY,
    user_id UUID NOT NULL,
    provider VARCHAR(32) NOT NULL,
    endpoint_profile VARCHAR(128) NOT NULL,
    secret_ciphertext TEXT,
    token_fingerprint VARCHAR(64) NOT NULL,
    status VARCHAR(32) NOT NULL,
    last_verified_at TIMESTAMPTZ,
    last_error_code VARCHAR(128),
    aicp_mcp_credential_id UUID,
    aicp_mcp_credential_name VARCHAR(128),
    aicp_mcp_credential_user_id UUID,
    aicp_mcp_credential TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    revoked_at TIMESTAMPTZ
);
CREATE UNIQUE INDEX IF NOT EXISTS user_integration_credentials_current_idx
    ON user_integration_credentials(user_id, provider, endpoint_profile);
ALTER TABLE user_integration_credentials
    ADD COLUMN IF NOT EXISTS aicp_mcp_credential_id UUID,
    ADD COLUMN IF NOT EXISTS aicp_mcp_credential_name VARCHAR(128),
    ADD COLUMN IF NOT EXISTS aicp_mcp_credential_user_id UUID,
    ADD COLUMN IF NOT EXISTS aicp_mcp_credential TEXT;

CREATE TABLE IF NOT EXISTS work_item_multica_bindings (
    id UUID PRIMARY KEY,
    work_item_id UUID NOT NULL UNIQUE,
    requirement_node_id UUID NOT NULL,
    endpoint_profile VARCHAR(128) NOT NULL,
    workspace_id UUID NOT NULL,
    workspace_slug VARCHAR(255) NOT NULL,
    project_id UUID,
    agent_id UUID NOT NULL,
    remote_issue_id UUID,
    remote_identifier VARCHAR(128),
    remote_issue_url TEXT,
    initial_status VARCHAR(32) NOT NULL,
    state VARCHAR(32) NOT NULL,
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    request_id UUID NOT NULL,
    last_error_code VARCHAR(128),
    created_by UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
ALTER TABLE work_item_multica_bindings
    ADD COLUMN IF NOT EXISTS metadata JSONB NOT NULL DEFAULT '{}'::jsonb;
CREATE UNIQUE INDEX IF NOT EXISTS work_item_multica_bindings_remote_idx
    ON work_item_multica_bindings(endpoint_profile, remote_issue_id)
    WHERE remote_issue_id IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS work_item_multica_bindings_webhook_idx
    ON work_item_multica_bindings(endpoint_profile, workspace_id, remote_identifier)
    WHERE remote_identifier IS NOT NULL AND state = 'bound';
