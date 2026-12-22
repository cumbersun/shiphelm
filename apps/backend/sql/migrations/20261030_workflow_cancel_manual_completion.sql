-- Run after 20261028_workflow_manual_reopen.sql.
-- Undo task completion without restarting the unfinished Workflow.
BEGIN;
CREATE OR REPLACE FUNCTION workflow_task_is_unfinished(task_id uuid)
RETURNS boolean LANGUAGE sql STABLE AS $$
 SELECT NOT EXISTS (
  SELECT 1 FROM workflow_execution_instances i
  WHERE i.work_item_id=task_id AND i.status='COMPLETED'
   AND i.round_no=(SELECT max(r.round_no) FROM workflow_execution_instances r WHERE r.work_item_id=task_id)
 );
$$;
CREATE OR REPLACE FUNCTION protect_task_workflow_publication() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_TABLE_NAME='work_items' THEN
  IF OLD.workflow_publication_id IS NOT NULL AND NEW.workflow_publication_id IS DISTINCT FROM OLD.workflow_publication_id AND NOT EXISTS (
   SELECT 1 FROM workflow_execution_instances i JOIN workflow_publications p ON p.id=i.publication_id JOIN workflow_publications oldp ON oldp.id=OLD.workflow_publication_id
   WHERE i.work_item_id=NEW.id AND i.publication_id=NEW.workflow_publication_id AND i.status='ACTIVE' AND p.workflow_id=oldp.workflow_id AND p.version>oldp.version
    AND i.round_no=(SELECT max(round_no) FROM workflow_execution_instances WHERE work_item_id=NEW.id)
  ) THEN RAISE EXCEPTION 'restart workflow before switching publication'; END IF;
  IF OLD.workflow_publication_id IS NOT NULL AND OLD.status='completed' AND NEW.status IS DISTINCT FROM OLD.status AND NOT (
   NEW.status='in_progress' AND (workflow_task_is_unfinished(OLD.id) OR EXISTS(SELECT 1 FROM workflow_execution_instances i JOIN workflow_execution_steps s ON s.instance_id=i.id WHERE i.work_item_id=NEW.id AND i.status='ACTIVE' AND s.status='READY'))
  ) THEN RAISE EXCEPTION 'reopen a workflow node before reopening task'; END IF;
  IF NEW.workflow_publication_id IS NOT NULL AND NEW.status='completed' AND NEW.status IS DISTINCT FROM OLD.status AND NOT EXISTS (
   SELECT 1 FROM workflow_execution_instances i WHERE i.work_item_id=NEW.id AND i.status='COMPLETED'
    AND i.round_no=(SELECT max(round_no) FROM workflow_execution_instances WHERE work_item_id=NEW.id)
    AND NOT EXISTS(SELECT 1 FROM workflow_execution_steps s WHERE s.instance_id=i.id AND s.status<>'CONFIRMED')
  ) AND NOT (COALESCE(current_setting('app.workflow_manual_completion',true),'')=NEW.id::text AND EXISTS(SELECT 1 FROM workflow_manual_completions m WHERE m.work_item_id=NEW.id AND m.publication_id=NEW.workflow_publication_id)) THEN RAISE EXCEPTION 'confirm workflow steps before completing task'; END IF;
  RETURN NEW;
 END IF;
 IF TG_OP='UPDATE' AND (NEW.graph IS DISTINCT FROM OLD.graph OR NEW.workflow_id IS DISTINCT FROM OLD.workflow_id OR NEW.version IS DISTINCT FROM OLD.version) THEN RAISE EXCEPTION 'workflow publication is immutable'; END IF;
 RETURN NEW;
END $$;
CREATE OR REPLACE FUNCTION close_cancelled_task_workflow() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE reopening boolean; unfinished_transition boolean;
BEGIN
 IF NEW.workflow_publication_id IS NULL THEN RETURN NEW; END IF;
 reopening := NEW.status='in_progress' AND NEW.deleted_at IS NULL
  AND COALESCE(current_setting('app.workflow_reopen',true),'')=NEW.id::text
  AND EXISTS (
   SELECT 1 FROM workflow_execution_instances i JOIN workflow_execution_steps s ON s.id=i.current_step_id AND s.instance_id=i.id
   WHERE i.work_item_id=NEW.id AND i.status='ACTIVE' AND s.status='READY'
    AND i.round_no=(SELECT max(r.round_no) FROM workflow_execution_instances r WHERE r.work_item_id=NEW.id)
  );
 unfinished_transition := NEW.deleted_at IS NULL
  AND workflow_task_is_unfinished(OLD.id)
  AND ((OLD.status='completed' AND NEW.status='in_progress')
   OR (OLD.status='in_progress' AND NEW.status='completed'
    AND COALESCE(current_setting('app.workflow_manual_completion',true),'')=NEW.id::text));
 IF OLD.deleted_at IS NOT NULL AND NEW.deleted_at IS NULL THEN
  RAISE EXCEPTION 'deleted workflow task cannot be reopened';
 END IF;
 IF NEW.status IS DISTINCT FROM OLD.status AND NOT reopening AND NOT unfinished_transition AND (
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
COMMIT;
