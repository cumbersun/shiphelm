-- REQ-6493: completion before Task creation is distinct from remote completion.
BEGIN;
ALTER TABLE lark_abee_group_todos ADD COLUMN IF NOT EXISTS fulfilled_at timestamptz;
ALTER TABLE lark_abee_group_todos DROP CONSTRAINT IF EXISTS ck_lark_abee_group_todo_status;
ALTER TABLE lark_abee_group_todos ADD CONSTRAINT ck_lark_abee_group_todo_status CHECK (status IN (
 'PENDING','PRECHECKING','CREATING','PRECHECK_BLOCKED','CREATE_UNKNOWN','CREATED',
 'COMPLETED','FULFILLED','CANCEL_PENDING','DELETING','DELETE_UNKNOWN','CANCELLED'));
ALTER TABLE lark_abee_group_todos DROP CONSTRAINT IF EXISTS ck_lark_abee_group_todo_guid;
ALTER TABLE lark_abee_group_todos ADD CONSTRAINT ck_lark_abee_group_todo_guid CHECK (
 (status IN ('PRECHECKING','PRECHECK_BLOCKED','FULFILLED') AND task_guid IS NULL) OR
 (status IN ('DELETING','DELETE_UNKNOWN','CREATED','COMPLETED') AND task_guid IS NOT NULL) OR
 status IN ('PENDING','CREATING','CREATE_UNKNOWN','CANCEL_PENDING','CANCELLED'));
ALTER TABLE lark_abee_group_todos DROP CONSTRAINT IF EXISTS ck_lark_abee_group_todo_fulfilled;
ALTER TABLE lark_abee_group_todos ADD CONSTRAINT ck_lark_abee_group_todo_fulfilled CHECK (
 (status <> 'FULFILLED' OR (fulfilled_at IS NOT NULL AND completed_at IS NULL)) AND
 (fulfilled_at IS NULL OR status IN ('FULFILLED','CANCELLED')));
CREATE TABLE IF NOT EXISTS lark_abee_group_todo_done_evidence (
 todo_id uuid PRIMARY KEY REFERENCES lark_abee_group_todos(id),
 source_version text NOT NULL CHECK (source_version<>''),
 actor_open_id varchar(128) NOT NULL CHECK (actor_open_id<>''),
 reaction_id varchar(128) NOT NULL CHECK (reaction_id<>''),
 action_time_ms bigint NOT NULL CHECK (action_time_ms>0),
 snapshot_version varchar(64) NOT NULL CHECK (snapshot_version~'^[a-f0-9]{64}$'),
 reaction_generation bigint NOT NULL CHECK (reaction_generation>0),
 recorded_at timestamptz NOT NULL DEFAULT now()
);
COMMENT ON TABLE lark_abee_group_todo_done_evidence IS 'Verified pre-create Done evidence, not a remote Task completion receipt';
COMMIT;
