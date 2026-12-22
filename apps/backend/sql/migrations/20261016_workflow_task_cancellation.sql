-- Apply after 20261016_workflow_manual_execution.sql.
-- Use the task update transaction for every caller, including member removal.
BEGIN;
CREATE OR REPLACE FUNCTION close_cancelled_task_workflow() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.workflow_publication_id IS NULL THEN RETURN NEW; END IF;
 IF (lower(trim(OLD.status)) IN ('completed','cancelled','skipped') AND NEW.status IS DISTINCT FROM OLD.status)
    OR (OLD.deleted_at IS NOT NULL AND NEW.deleted_at IS NULL)
    OR (NEW.status IS DISTINCT FROM OLD.status AND EXISTS (
      SELECT 1 FROM workflow_execution_instances WHERE work_item_id=NEW.id AND status='CANCELLED'
    )) THEN
  RAISE EXCEPTION 'workflow task reopening is not supported yet';
 END IF;
 IF lower(trim(NEW.status)) IN ('cancelled','skipped') OR NEW.deleted_at IS NOT NULL THEN
  UPDATE workflow_execution_instances
   SET status='CANCELLED', current_step_id=NULL, state_version=state_version+1, updated_at=now()
   WHERE work_item_id=NEW.id AND status IN ('NOT_STARTED','ACTIVE');
 END IF;
 RETURN NEW;
END $$;
DROP TRIGGER IF EXISTS close_cancelled_task_workflow ON work_items;
CREATE TRIGGER close_cancelled_task_workflow AFTER UPDATE OF status,deleted_at ON work_items
 FOR EACH ROW EXECUTE FUNCTION close_cancelled_task_workflow();
COMMIT;
