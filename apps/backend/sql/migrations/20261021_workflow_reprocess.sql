-- @file sql/migrations/20261021_workflow_reprocess.sql
-- @module workflowexecution
-- @description Reconfirm nodes while preserving task cancellation protections and results.
-- @owner beckham-be
BEGIN;
ALTER TABLE workflow_execution_confirmations DROP CONSTRAINT IF EXISTS workflow_execution_confirmations_step_id_input_revision_key;
CREATE OR REPLACE FUNCTION protect_task_workflow_publication() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_TABLE_NAME='work_items' THEN
  IF OLD.workflow_publication_id IS NOT NULL AND NEW.workflow_publication_id IS DISTINCT FROM OLD.workflow_publication_id THEN RAISE EXCEPTION 'task workflow publication is immutable'; END IF;
  IF OLD.workflow_publication_id IS NOT NULL AND OLD.status='completed' AND NEW.status IS DISTINCT FROM OLD.status AND NOT (
   NEW.status='in_progress' AND EXISTS(SELECT 1 FROM workflow_execution_instances i JOIN workflow_execution_steps s ON s.instance_id=i.id WHERE i.work_item_id=NEW.id AND i.status='ACTIVE' AND s.status='READY')
  ) THEN RAISE EXCEPTION 'reopen a workflow node before reopening task'; END IF;
  IF NEW.workflow_publication_id IS NOT NULL AND NEW.status='completed' AND NEW.status IS DISTINCT FROM OLD.status AND NOT EXISTS (
   SELECT 1 FROM workflow_execution_instances i WHERE i.work_item_id=NEW.id AND i.status='COMPLETED'
    AND NOT EXISTS (SELECT 1 FROM workflow_execution_steps s WHERE s.instance_id=i.id AND s.status<>'CONFIRMED')
  ) THEN RAISE EXCEPTION 'confirm workflow steps before completing task'; END IF;
  RETURN NEW;
 END IF;
 IF TG_OP='UPDATE' AND (NEW.graph IS DISTINCT FROM OLD.graph OR NEW.workflow_id IS DISTINCT FROM OLD.workflow_id OR NEW.version IS DISTINCT FROM OLD.version) THEN RAISE EXCEPTION 'workflow publication is immutable'; END IF;
 RETURN NEW;
END $$;
-- Completed-task reopening is guarded above; cancellation remains irreversible here.
CREATE OR REPLACE FUNCTION close_cancelled_task_workflow() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.workflow_publication_id IS NULL THEN RETURN NEW; END IF;
 IF (lower(trim(OLD.status)) IN ('cancelled','skipped') AND NEW.status IS DISTINCT FROM OLD.status)
    OR (OLD.deleted_at IS NOT NULL AND NEW.deleted_at IS NULL)
    OR (NEW.status IS DISTINCT FROM OLD.status AND EXISTS (
      SELECT 1 FROM workflow_execution_instances WHERE work_item_id=NEW.id AND status='CANCELLED'
    )) THEN
  RAISE EXCEPTION 'cancelled workflow task cannot be reopened';
 END IF;
 IF lower(trim(NEW.status)) IN ('cancelled','skipped') OR NEW.deleted_at IS NOT NULL THEN
  UPDATE workflow_execution_instances
   SET status='CANCELLED', current_step_id=NULL, state_version=state_version+1, updated_at=now()
   WHERE work_item_id=NEW.id AND status IN ('NOT_STARTED','ACTIVE');
 END IF;
 RETURN NEW;
END $$;
COMMIT;
