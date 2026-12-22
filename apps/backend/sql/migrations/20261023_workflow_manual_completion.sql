-- Apply after workflow_restart_latest; preserve normal workflow completion guards.
BEGIN;
CREATE TABLE IF NOT EXISTS workflow_manual_completions (
 id uuid PRIMARY KEY, work_item_id uuid NOT NULL REFERENCES work_items(id),
 publication_id uuid NOT NULL REFERENCES workflow_publications(id), actor_id uuid NOT NULL REFERENCES users(id),
 idempotency_key uuid NOT NULL, request_hash text NOT NULL, snapshot jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(), UNIQUE(work_item_id,idempotency_key)
);
CREATE OR REPLACE FUNCTION protect_task_workflow_publication() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_TABLE_NAME='work_items' THEN
  IF OLD.workflow_publication_id IS NOT NULL AND NEW.workflow_publication_id IS DISTINCT FROM OLD.workflow_publication_id AND NOT EXISTS (
   SELECT 1 FROM workflow_execution_instances i JOIN workflow_publications p ON p.id=i.publication_id JOIN workflow_publications oldp ON oldp.id=OLD.workflow_publication_id
   WHERE i.work_item_id=NEW.id AND i.publication_id=NEW.workflow_publication_id AND i.status='ACTIVE' AND p.workflow_id=oldp.workflow_id AND p.version>oldp.version
    AND i.round_no=(SELECT max(round_no) FROM workflow_execution_instances WHERE work_item_id=NEW.id)
  ) THEN RAISE EXCEPTION 'restart workflow before switching publication'; END IF;
  IF OLD.workflow_publication_id IS NOT NULL AND OLD.status='completed' AND NEW.status IS DISTINCT FROM OLD.status AND NOT (
   NEW.status='in_progress' AND EXISTS(SELECT 1 FROM workflow_execution_instances i JOIN workflow_execution_steps s ON s.instance_id=i.id WHERE i.work_item_id=NEW.id AND i.status='ACTIVE' AND s.status='READY')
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
COMMIT;
