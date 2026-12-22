-- After the manual runtime and existing local-conversation migrations.
BEGIN;
ALTER TABLE workflow_execution_instances ADD COLUMN IF NOT EXISTS resource_snapshot jsonb NOT NULL DEFAULT '{}';
ALTER TABLE workflow_execution_outputs
 ADD COLUMN IF NOT EXISTS ai_suggestions jsonb NOT NULL DEFAULT '{}',
 ADD COLUMN IF NOT EXISTS suggestion_version bigint NOT NULL DEFAULT 1,
 ADD COLUMN IF NOT EXISTS source_run_id uuid,
 ADD COLUMN IF NOT EXISTS source_request_sequence bigint NOT NULL DEFAULT 0;
ALTER TABLE local_conversations ADD COLUMN IF NOT EXISTS workflow_step_id uuid REFERENCES workflow_execution_steps(id) ON DELETE RESTRICT;
CREATE UNIQUE INDEX IF NOT EXISTS ux_conversation_workflow_user ON local_conversations(workflow_step_id,user_id) WHERE workflow_step_id IS NOT NULL;
ALTER TABLE local_conversation_runs
 ADD COLUMN IF NOT EXISTS workflow_input_revision bigint,
 ADD COLUMN IF NOT EXISTS workflow_request_sequence bigint,
 ADD COLUMN IF NOT EXISTS workflow_projection_status varchar(16),
 ADD COLUMN IF NOT EXISTS workflow_projection_error text,
 ADD COLUMN IF NOT EXISTS workflow_projection_retry_at timestamptz;
DO $$ BEGIN
 IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname='ck_local_run_workflow_context' AND conrelid='local_conversation_runs'::regclass) THEN
  ALTER TABLE local_conversation_runs ADD CONSTRAINT ck_local_run_workflow_context CHECK (
   (workflow_input_revision IS NULL AND workflow_request_sequence IS NULL AND workflow_projection_status IS NULL)
   OR (workflow_input_revision IS NOT NULL AND workflow_input_revision >= 1 AND workflow_request_sequence IS NOT NULL AND workflow_request_sequence >= 1 AND workflow_projection_status IS NOT NULL AND workflow_projection_status IN ('PENDING','SUCCEEDED','NO_OUTPUT','FAILED','STALE'))
  );
 END IF;
END $$;
CREATE INDEX IF NOT EXISTS ix_workflow_run_projection ON local_conversation_runs(workflow_projection_retry_at,id) WHERE status='completed' AND workflow_projection_status='PENDING';
-- Queued cancellation competes with dispatch on the existing Run row lock.
-- Dispatched/running work continues; no conversation lock inversion is added.
CREATE OR REPLACE FUNCTION cancel_workflow_step_queue() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.status IS DISTINCT FROM OLD.status THEN
  UPDATE local_conversation_runs r SET status='cancelled',finished_at=now(),updated_at=now(),state_version=r.state_version+1,
   status_reason_code='workflow_step_closed',status_reason_message='Workflow 步骤已关闭'
  FROM local_conversations c WHERE r.conversation_id=c.id AND r.status='queued'
   AND ((TG_TABLE_NAME='workflow_execution_steps' AND c.workflow_step_id=NEW.id)
    OR (TG_TABLE_NAME='workflow_execution_instances' AND c.workflow_step_id IN (SELECT id FROM workflow_execution_steps WHERE instance_id=NEW.id)));
 END IF;
 RETURN NEW;
END $$;
DROP TRIGGER IF EXISTS cancel_workflow_step_queue ON workflow_execution_steps;
CREATE TRIGGER cancel_workflow_step_queue AFTER UPDATE OF status ON workflow_execution_steps FOR EACH ROW WHEN (NEW.status='CONFIRMED') EXECUTE FUNCTION cancel_workflow_step_queue();
DROP TRIGGER IF EXISTS cancel_workflow_instance_queue ON workflow_execution_instances;
CREATE TRIGGER cancel_workflow_instance_queue AFTER UPDATE OF status ON workflow_execution_instances FOR EACH ROW WHEN (NEW.status='CANCELLED') EXECUTE FUNCTION cancel_workflow_step_queue();
COMMIT;
