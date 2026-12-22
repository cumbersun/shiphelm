-- Cosignal PKCE authorization. Deploy before enabling COSIGNAL_OAUTH_ISSUER.
BEGIN;
CREATE TABLE IF NOT EXISTS cosignal_authorizations (
    id varchar(64) PRIMARY KEY,
    user_id text NOT NULL,
    client_id text NOT NULL,
    redirect_uri text NOT NULL,
    state text NOT NULL,
    challenge text NOT NULL,
    scope text NOT NULL,
    code_hash varchar(64) UNIQUE,
    expires_at timestamptz NOT NULL,
    consented boolean NOT NULL DEFAULT false,
    consumed boolean NOT NULL DEFAULT false
);
CREATE TABLE IF NOT EXISTS cosignal_grants (
    id varchar(64) PRIMARY KEY,
    user_id text NOT NULL,
    client_id text NOT NULL,
    scope text NOT NULL,
    access_hash varchar(64) NOT NULL UNIQUE,
    refresh_hash varchar(64) NOT NULL UNIQUE,
    access_expires_at timestamptz NOT NULL,
    refresh_expires_at timestamptz NOT NULL,
    revoked boolean NOT NULL DEFAULT false
);
COMMIT;
