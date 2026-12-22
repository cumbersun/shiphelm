-- REQ-6493: one remote attempt per stable Done declaration, not per set hash.
CREATE TABLE IF NOT EXISTS lark_abee_group_todo_completion_intents (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 todo_id uuid NOT NULL REFERENCES lark_abee_group_todos(id),
 source_version text NOT NULL CHECK(source_version<>''),
 actor_open_id varchar(128) NOT NULL CHECK(actor_open_id<>''),
 reaction_id varchar(128) NOT NULL CHECK(reaction_id<>''),
 action_time_ms bigint NOT NULL CHECK(action_time_ms>0),
 snapshot_version varchar(64) NOT NULL CHECK(snapshot_version~'^[a-f0-9]{64}$'),
 reaction_generation bigint NOT NULL CHECK(reaction_generation>0),
 task_guid varchar(128) NOT NULL CHECK(task_guid<>''),
 item_revision bigint NOT NULL CHECK(item_revision>=0),
 task_updated_at timestamptz NOT NULL,
 activation_at timestamptz NOT NULL,
 attempted_at timestamptz NOT NULL,
 observed_done_before_attempt boolean NOT NULL DEFAULT false,
 status varchar(24) NOT NULL DEFAULT 'EXECUTING' CHECK(status IN ('EXECUTING','UNKNOWN','VERIFIED','OBSERVED_DONE','INVALIDATED')),
 remote_completed_at timestamptz,
 verified_at timestamptz,
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(todo_id,source_version,actor_open_id,reaction_id,action_time_ms),
 CHECK((status IN ('VERIFIED','OBSERVED_DONE'))=(remote_completed_at IS NOT NULL AND verified_at IS NOT NULL)),
 CHECK(action_time_ms>extract(epoch FROM activation_at)*1000)
);
CREATE INDEX IF NOT EXISTS idx_lark_abee_todo_completion_reconcile
 ON lark_abee_group_todo_completion_intents(updated_at,id) WHERE status IN ('EXECUTING','UNKNOWN');
COMMENT ON TABLE lark_abee_group_todo_completion_intents IS 'Durable single-attempt Task completion receipts; UNKNOWN never authorizes another PATCH';
