-- REQ-6493: source edits update only an existing Task; retain immutable before/after audit.
ALTER TABLE lark_abee_group_todo_runs ADD COLUMN IF NOT EXISTS source_edit_message_id varchar(128) NOT NULL DEFAULT '';
CREATE TABLE IF NOT EXISTS lark_abee_group_todo_edits (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 item_id uuid NOT NULL REFERENCES lark_abee_group_todos(id),
 run_id uuid NOT NULL REFERENCES lark_abee_group_todo_runs(id),
 environment varchar(32) NOT NULL,
 app_id varchar(128) NOT NULL,
 chat_id varchar(128) NOT NULL,
 source_message_id varchar(128) NOT NULL,
 source_version varchar(128) NOT NULL,
 membership_generation integer NOT NULL CHECK(membership_generation>0),
 evidence_digest char(64) NOT NULL CHECK(evidence_digest ~ '^[0-9a-f]{64}$'),
 review_digest char(64) NOT NULL CHECK(review_digest ~ '^[0-9a-f]{64}$'),
 before_value jsonb NOT NULL CHECK(jsonb_typeof(before_value)='object'),
 after_value jsonb NOT NULL CHECK(jsonb_typeof(after_value)='object'),
 status varchar(24) NOT NULL DEFAULT 'PREPARED' CHECK(status IN ('PREPARED','PRECHECKING','PATCH_UNKNOWN','APPLIED','DEFERRED')),
 item_revision bigint NOT NULL,
 source_check_revision bigint NOT NULL,
 lease_id uuid,
 locked_until timestamptz,
 last_error_code varchar(64) NOT NULL DEFAULT '',
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(item_id,source_version)
);
CREATE UNIQUE INDEX IF NOT EXISTS uk_lark_abee_todo_active_edit ON lark_abee_group_todo_edits(item_id) WHERE status IN ('PREPARED','PRECHECKING','PATCH_UNKNOWN');
CREATE INDEX IF NOT EXISTS idx_lark_abee_todo_edit_scope ON lark_abee_group_todo_edits(environment,app_id,chat_id,source_message_id,status);
COMMENT ON TABLE lark_abee_group_todo_edits IS 'REQ-6493 same-item source edits; PATCH_UNKNOWN is read-only reconciliation, never blind retry';
