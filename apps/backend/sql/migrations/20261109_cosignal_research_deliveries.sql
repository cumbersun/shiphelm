BEGIN;
CREATE TABLE IF NOT EXISTS workflow_research_deliveries (
    id varchar(64) PRIMARY KEY,
    user_id text NOT NULL,
    instance_id text NOT NULL,
    step_id text NOT NULL,
    request_hash text NOT NULL,
    idempotency_hash varchar(64) NOT NULL UNIQUE,
    response jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS workflow_research_deliveries_step ON workflow_research_deliveries(instance_id,step_id,user_id);
COMMIT;
