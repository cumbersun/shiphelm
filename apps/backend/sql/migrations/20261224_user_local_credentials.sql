-- ShipHelm self-hosted local password credentials (explicit opt-in -> public.users)
-- Compatible with scripts/sql/shiphelm/migrate.py single-transaction runner.

CREATE TABLE IF NOT EXISTS public.user_local_credentials (
    id            uuid         PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       uuid         NOT NULL REFERENCES public.users (id) ON DELETE CASCADE,
    username      varchar(64)  NOT NULL,
    password_hash text         NOT NULL,
    created_at    timestamptz  NOT NULL DEFAULT now(),
    updated_at    timestamptz  NOT NULL DEFAULT now(),
    CONSTRAINT uk_user_local_credentials_username UNIQUE (username),
    CONSTRAINT uk_user_local_credentials_user_id UNIQUE (user_id)
);

CREATE INDEX IF NOT EXISTS idx_user_local_credentials_user_id
    ON public.user_local_credentials (user_id);
