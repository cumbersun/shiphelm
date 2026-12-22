-- Pin every execution round before enabling latest-version restart.
-- Apply after 20261021_workflow_reprocess.sql. Idempotent, no document/conversation deletion.
BEGIN;
ALTER TABLE workflow_execution_instances ADD COLUMN IF NOT EXISTS publication_id uuid REFERENCES workflow_publications(id) ON DELETE RESTRICT;
UPDATE workflow_execution_instances i SET publication_id=w.workflow_publication_id FROM work_items w WHERE w.id=i.work_item_id AND i.publication_id IS NULL;
ALTER TABLE workflow_execution_instances DROP CONSTRAINT IF EXISTS workflow_execution_instances_status_check;
ALTER TABLE workflow_execution_instances ADD CONSTRAINT workflow_execution_instances_status_check CHECK(status IN ('NOT_STARTED','ACTIVE','COMPLETED','CANCELLED','SUPERSEDED'));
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
  ) THEN RAISE EXCEPTION 'confirm workflow steps before completing task'; END IF;
  RETURN NEW;
 END IF;
 IF TG_OP='UPDATE' AND (NEW.graph IS DISTINCT FROM OLD.graph OR NEW.workflow_id IS DISTINCT FROM OLD.workflow_id OR NEW.version IS DISTINCT FROM OLD.version) THEN RAISE EXCEPTION 'workflow publication is immutable'; END IF;
 RETURN NEW;
END $$;
CREATE OR REPLACE FUNCTION protect_workflow_round_publication() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF OLD.publication_id IS NOT NULL AND NEW.publication_id IS DISTINCT FROM OLD.publication_id THEN RAISE EXCEPTION 'execution round publication is immutable'; END IF;
 IF OLD.status='SUPERSEDED' AND NEW.status<>'SUPERSEDED' THEN RAISE EXCEPTION 'historical execution is read only'; END IF;
 RETURN NEW;
END $$;
DROP TRIGGER IF EXISTS protect_workflow_round_publication ON workflow_execution_instances;
CREATE TRIGGER protect_workflow_round_publication BEFORE UPDATE ON workflow_execution_instances FOR EACH ROW EXECUTE FUNCTION protect_workflow_round_publication();
COMMIT;
