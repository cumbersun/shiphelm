-- ShipHelm personal MCP tokens for Inner /internal/v1/* tool authentication (TD-05 / S3-1)
-- Compatible with scripts/sql/shiphelm/migrate.py single-transaction runner.

CREATE TABLE IF NOT EXISTS public.mcp_personal_tokens (
    id              uuid         PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id         uuid         NOT NULL REFERENCES public.users (id) ON DELETE CASCADE,
    name            varchar(64)  NOT NULL,
    token_hash      char(64)     NOT NULL,
    token_prefix    varchar(32)  NOT NULL,
    space_ids       jsonb        NOT NULL DEFAULT '[]'::jsonb,
    status          varchar(16)  NOT NULL DEFAULT 'active',
    rotated_from_id uuid         NULL REFERENCES public.mcp_personal_tokens (id) ON DELETE SET NULL,
    expires_at      timestamptz  NULL,
    revoked_at      timestamptz  NULL,
    last_used_at    timestamptz  NULL,
    created_at      timestamptz  NOT NULL DEFAULT now(),
    updated_at      timestamptz  NOT NULL DEFAULT now(),
    CONSTRAINT mcp_personal_tokens_status_check CHECK (status IN ('active', 'revoked')),
    CONSTRAINT uk_mcp_personal_tokens_hash UNIQUE (token_hash)
);

CREATE INDEX IF NOT EXISTS idx_mcp_personal_tokens_user_created
    ON public.mcp_personal_tokens (user_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_mcp_personal_tokens_active_lookup
    ON public.mcp_personal_tokens (id)
    WHERE status = 'active' AND revoked_at IS NULL;
