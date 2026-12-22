-- Historical PostgreSQL launch credential schema; superseded by Redis. Do not execute for new deployments.
BEGIN;
CREATE TABLE IF NOT EXISTS workflow_research_launches (
    id varchar(64) PRIMARY KEY,
    ticket_hash varchar(64) NOT NULL UNIQUE,
    user_id text NOT NULL,
    instance_id text NOT NULL,
    step_id text NOT NULL,
    work_item_id text NOT NULL,
    input_revision bigint NOT NULL,
    binding_key varchar(64) NOT NULL,
    expires_at timestamptz NOT NULL,
    redeemed_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS workflow_research_launches_expiry ON workflow_research_launches(expires_at);
COMMIT;
