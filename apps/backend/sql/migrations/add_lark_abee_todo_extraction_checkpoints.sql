-- Validated extraction only; independent review and Task submission still mandatory.
CREATE TABLE IF NOT EXISTS lark_abee_todo_extraction_checkpoints (
 environment text NOT NULL,
 app_id text NOT NULL,
 chat_id text NOT NULL,
 membership_generation integer NOT NULL CHECK(membership_generation>0),
 run_kind text NOT NULL,
 debug_run_id text NOT NULL,
 contract_digest char(64) NOT NULL CHECK(contract_digest ~ '^[0-9a-f]{64}$'),
 manifest_digest char(64) NOT NULL CHECK(manifest_digest ~ '^[0-9a-f]{64}$'),
 original_run_id uuid NOT NULL REFERENCES lark_abee_group_todo_runs(id),
 extraction jsonb NOT NULL CHECK(jsonb_typeof(extraction)='object'),
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(environment,app_id,chat_id,membership_generation,run_kind,debug_run_id,contract_digest,manifest_digest),
 CHECK((run_kind='daily' AND debug_run_id='') OR (run_kind='debug' AND environment='test' AND debug_run_id<>''))
);
COMMENT ON TABLE lark_abee_todo_extraction_checkpoints IS 'Unreviewed typed proposal bound to exact expert input; no raw transcript, thinking, review receipt or delivery authority';
