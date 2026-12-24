-- ShipHelm self-hosted external identity mappings (e.g. GitHub OAuth -> public.users)
-- Compatible with scripts/sql/shiphelm/migrate.py single-transaction runner.

CREATE TABLE IF NOT EXISTS public.user_identities (
    id               uuid         PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id          uuid         NOT NULL REFERENCES public.users (id) ON DELETE CASCADE,
    provider         varchar(32)  NOT NULL,
    provider_user_id varchar(128) NOT NULL,
    provider_login   varchar(128) NOT NULL DEFAULT '',
    email            varchar(255) NOT NULL DEFAULT '',
    avatar_url       text         NOT NULL DEFAULT '',
    created_at       timestamptz  NOT NULL DEFAULT now(),
    updated_at       timestamptz  NOT NULL DEFAULT now(),
    CONSTRAINT uk_user_identities_provider_user UNIQUE (provider, provider_user_id)
);

CREATE INDEX IF NOT EXISTS idx_user_identities_user_id
    ON public.user_identities (user_id);

CREATE INDEX IF NOT EXISTS idx_user_identities_provider_login
    ON public.user_identities (provider, provider_login);
