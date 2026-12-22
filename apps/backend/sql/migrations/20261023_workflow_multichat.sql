BEGIN;
DROP INDEX IF EXISTS ux_conversation_workflow_user;
CREATE INDEX IF NOT EXISTS ix_conversation_workflow_user_status ON local_conversations(workflow_step_id,user_id,status,updated_at DESC,id DESC) WHERE workflow_step_id IS NOT NULL;
CREATE TABLE IF NOT EXISTS workflow_conversation_operations (
 user_id uuid NOT NULL,
 client_request_id uuid NOT NULL,
 step_id uuid NOT NULL REFERENCES workflow_execution_steps(id),
 request_hash text NOT NULL,
 conversation_id uuid NOT NULL REFERENCES local_conversations(id),
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(user_id,client_request_id)
);
-- Node confirmation does not cancel already submitted work. Keep the separate
-- instance CANCELLED trigger and its function intact.
DROP TRIGGER IF EXISTS cancel_workflow_step_queue ON workflow_execution_steps;
COMMIT;
