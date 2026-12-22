-- Explicit node reprocessing may reopen completed, manually completed, cancelled or skipped tasks.
-- Run after 20261023_workflow_manual_completion.sql. No column type changes.
BEGIN;
-- Compatibility only: undo the abandoned manual-completion status if the earlier script was applied.
ALTER TABLE workflow_execution_instances DROP CONSTRAINT IF EXISTS workflow_execution_instances_status_check;
UPDATE workflow_execution_instances SET status='CANCELLED', completed_at=NULL,
 state_version=state_version+1, updated_at=now()
 WHERE status IN ('MANUALLY_COMPLETED','MANUAL_COMPLETED');
ALTER TABLE workflow_execution_instances ADD CONSTRAINT workflow_execution_instances_status_check
 CHECK(status IN ('NOT_STARTED','ACTIVE','COMPLETED','CANCELLED','SUPERSEDED'));

CREATE OR REPLACE FUNCTION close_cancelled_task_workflow() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE reopening boolean;
BEGIN
 IF NEW.workflow_publication_id IS NULL THEN RETURN NEW; END IF;
 reopening := NEW.status='in_progress' AND NEW.deleted_at IS NULL
  AND COALESCE(current_setting('app.workflow_reopen',true),'')=NEW.id::text
  AND EXISTS (
   SELECT 1 FROM workflow_execution_instances i JOIN workflow_execution_steps s ON s.id=i.current_step_id AND s.instance_id=i.id
   WHERE i.work_item_id=NEW.id AND i.status='ACTIVE' AND s.status='READY'
    AND i.round_no=(SELECT max(r.round_no) FROM workflow_execution_instances r WHERE r.work_item_id=NEW.id)
  );
 IF OLD.deleted_at IS NOT NULL AND NEW.deleted_at IS NULL THEN
  RAISE EXCEPTION 'deleted workflow task cannot be reopened';
 END IF;
 IF NEW.status IS DISTINCT FROM OLD.status AND NOT reopening AND (
  lower(trim(OLD.status)) IN ('cancelled','skipped') OR EXISTS (
   SELECT 1 FROM workflow_execution_instances WHERE work_item_id=NEW.id AND status='CANCELLED'
  )
 ) THEN RAISE EXCEPTION 'reopen a workflow node before reopening task'; END IF;
 IF lower(trim(NEW.status)) IN ('cancelled','skipped') OR NEW.deleted_at IS NOT NULL THEN
  UPDATE workflow_execution_instances SET status='CANCELLED', current_step_id=NULL,
   state_version=state_version+1, updated_at=now()
   WHERE work_item_id=NEW.id AND status IN ('NOT_STARTED','ACTIVE');
 END IF;
 RETURN NEW;
END $$;
DROP TRIGGER IF EXISTS close_cancelled_task_workflow ON work_items;
CREATE TRIGGER close_cancelled_task_workflow AFTER UPDATE OF status,deleted_at ON work_items
 FOR EACH ROW EXECUTE FUNCTION close_cancelled_task_workflow();
-- Restore the original queue rule if the abandoned script changed it.
DO $$ BEGIN
 IF to_regprocedure('cancel_workflow_step_queue()') IS NOT NULL THEN
  DROP TRIGGER IF EXISTS cancel_workflow_instance_queue ON workflow_execution_instances;
  CREATE TRIGGER cancel_workflow_instance_queue AFTER UPDATE OF status ON workflow_execution_instances
   FOR EACH ROW WHEN (NEW.status='CANCELLED') EXECUTE FUNCTION cancel_workflow_step_queue();
 END IF;
END $$;
COMMIT;
