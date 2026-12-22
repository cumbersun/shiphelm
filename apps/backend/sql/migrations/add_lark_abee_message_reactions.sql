-- REQ-6493: scoped reaction receipts and coalesced reconciliation queue.
-- No message body, credentials or inferred task state is stored here.
CREATE TABLE IF NOT EXISTS lark_abee_message_reaction_events (
 environment varchar(32) NOT NULL,
 app_id varchar(128) NOT NULL,
 event_id varchar(128) NOT NULL,
 chat_id varchar(128) NOT NULL,
 message_id varchar(128) NOT NULL,
 operator_id varchar(128) NOT NULL,
 operator_type varchar(16) NOT NULL CHECK (operator_type IN ('user','app')),
 emoji_type varchar(128) NOT NULL,
 action_time timestamptz NOT NULL,
 removed boolean NOT NULL,
 received_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(environment,app_id,event_id),
 CHECK(environment<>'' AND app_id<>'' AND event_id<>'' AND chat_id<>'' AND message_id<>'' AND operator_id<>'' AND emoji_type<>'')
);
CREATE TABLE IF NOT EXISTS lark_abee_message_reaction_sources (
 environment varchar(32) NOT NULL,
 app_id varchar(128) NOT NULL,
 chat_id varchar(128) NOT NULL,
 message_id varchar(128) NOT NULL,
 generation bigint NOT NULL DEFAULT 1 CHECK(generation>0),
 applied_generation bigint NOT NULL DEFAULT 0 CHECK(applied_generation>=0 AND applied_generation<=generation),
 lease_id uuid,
 locked_until timestamptz,
 available_at timestamptz NOT NULL DEFAULT now(),
 snapshot jsonb NOT NULL DEFAULT '[]'::jsonb CHECK(jsonb_typeof(snapshot)='array'),
 snapshot_version varchar(64) NOT NULL DEFAULT '' CHECK(snapshot_version='' OR snapshot_version~'^[a-f0-9]{64}$'),
 checked_at timestamptz,
 last_error_code varchar(64) NOT NULL DEFAULT '' CHECK(last_error_code~'^[A-Z0-9_]{0,64}$'),
 updated_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(environment,app_id,chat_id,message_id),
 CHECK(environment<>'' AND app_id<>'' AND chat_id<>'' AND message_id<>''),
 CHECK((lease_id IS NULL)=(locked_until IS NULL))
);
CREATE INDEX IF NOT EXISTS idx_lark_abee_reaction_pending
 ON lark_abee_message_reaction_sources(environment,app_id,available_at)
 WHERE generation>applied_generation;
CREATE INDEX IF NOT EXISTS idx_lark_abee_reaction_receipt_source
 ON lark_abee_message_reaction_events(environment,app_id,chat_id,message_id,received_at);
COMMENT ON TABLE lark_abee_message_reaction_events IS 'Reaction notification receipts; not task completion commands';
COMMENT ON COLUMN lark_abee_message_reaction_sources.generation IS 'Dirty generation; newer notifications invalidate in-flight reconciliation';
