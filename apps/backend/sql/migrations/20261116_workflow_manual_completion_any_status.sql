-- Run after 20261109_allow_restore_deleted_workflow_task.sql, before deploying the backend.
-- Authorized manual completion ignores task state and cancelled execution history.
-- No business rows are updated. Safe to reapply.
BEGIN;
CREATE OR REPLACE FUNCTION close_cancelled_task_workflow() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE reopening boolean; unfinished_transition boolean; manual_completion boolean;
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
 manual_completion := NEW.deleted_at IS NULL AND NEW.status='completed'
  AND COALESCE(current_setting('app.workflow_manual_completion',true),'')=NEW.id::text
  AND EXISTS (SELECT 1 FROM workflow_manual_completions m
   WHERE m.work_item_id=NEW.id AND m.publication_id=NEW.workflow_publication_id);
 IF NEW.status IS DISTINCT FROM OLD.status AND NOT reopening AND NOT unfinished_transition AND NOT manual_completion AND (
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
COMMIT;
