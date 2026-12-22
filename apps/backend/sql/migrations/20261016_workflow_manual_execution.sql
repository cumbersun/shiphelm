-- Manual FORM runtime. Apply after add_workflows.sql and default task rules migration.
-- No backfill: existing requirements/tasks retain their original review behavior.
BEGIN;
ALTER TABLE work_items ADD COLUMN IF NOT EXISTS workflow_publication_id uuid REFERENCES workflow_publications(id) ON DELETE RESTRICT;
CREATE INDEX IF NOT EXISTS ix_work_items_workflow_publication ON work_items(workflow_publication_id) WHERE workflow_publication_id IS NOT NULL;
CREATE TABLE IF NOT EXISTS workflow_execution_instances (
 id uuid PRIMARY KEY, work_item_id uuid NOT NULL REFERENCES work_items(id) ON DELETE RESTRICT,
 creation_request_id uuid NOT NULL, creation_request_hash char(64) NOT NULL, creation_receipt jsonb NOT NULL DEFAULT '{}',
 round_no integer NOT NULL DEFAULT 1 CHECK(round_no > 0), status varchar(16) NOT NULL DEFAULT 'ACTIVE' CHECK(status IN ('NOT_STARTED','ACTIVE','COMPLETED','CANCELLED')),
 current_step_id uuid, state_version bigint NOT NULL DEFAULT 1,
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), started_at timestamptz, completed_at timestamptz,
 UNIQUE(work_item_id,round_no), UNIQUE(work_item_id,creation_request_id)
);
CREATE UNIQUE INDEX IF NOT EXISTS ux_workflow_execution_active ON workflow_execution_instances(work_item_id) WHERE status IN ('NOT_STARTED','ACTIVE');
CREATE TABLE IF NOT EXISTS workflow_execution_steps (
 id uuid PRIMARY KEY, instance_id uuid NOT NULL REFERENCES workflow_execution_instances(id) ON DELETE RESTRICT,
 node_key text NOT NULL, step_order integer NOT NULL CHECK(step_order > 0),
 status varchar(16) NOT NULL CHECK(status IN ('LOCKED','READY','CONFIRMED')),
 input_revision bigint NOT NULL DEFAULT 1, state_version bigint NOT NULL DEFAULT 1,
 input_snapshot jsonb NOT NULL DEFAULT '{}',
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(instance_id,node_key), UNIQUE(instance_id,step_order), UNIQUE(instance_id,id)
);
DO $$ BEGIN
 IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname='fk_workflow_execution_current_step' AND conrelid='workflow_execution_instances'::regclass) THEN
 ALTER TABLE workflow_execution_instances ADD CONSTRAINT fk_workflow_execution_current_step FOREIGN KEY(id,current_step_id) REFERENCES workflow_execution_steps(instance_id,id) ON DELETE RESTRICT;
 END IF;
END $$;
CREATE TABLE IF NOT EXISTS workflow_execution_outputs (
 id uuid PRIMARY KEY, step_id uuid NOT NULL REFERENCES workflow_execution_steps(id) ON DELETE RESTRICT,
 output_id varchar(64) NOT NULL, input_revision bigint NOT NULL DEFAULT 1,
 ai_suggestions jsonb NOT NULL DEFAULT '{}', suggestion_version bigint NOT NULL DEFAULT 1, source_run_id uuid, source_request_sequence bigint NOT NULL DEFAULT 0,
 base_values jsonb NOT NULL DEFAULT '{}', draft_values jsonb NOT NULL DEFAULT '{}', field_sources jsonb NOT NULL DEFAULT '{}',
 draft_version bigint NOT NULL DEFAULT 1, draft_updated_by uuid REFERENCES users(id) ON DELETE RESTRICT,
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), UNIQUE(step_id,output_id)
);
CREATE TABLE IF NOT EXISTS workflow_execution_confirmations (
 id uuid PRIMARY KEY, instance_id uuid NOT NULL REFERENCES workflow_execution_instances(id) ON DELETE RESTRICT, step_id uuid NOT NULL,
 input_revision bigint NOT NULL, actor_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
 idempotency_key uuid NOT NULL, request_hash char(64) NOT NULL, action varchar(32) NOT NULL,
 values_snapshot jsonb NOT NULL, resolved_form_schema_snapshot jsonb NOT NULL, response_snapshot jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 FOREIGN KEY(instance_id,step_id) REFERENCES workflow_execution_steps(instance_id,id) ON DELETE RESTRICT,
 UNIQUE(instance_id,idempotency_key), UNIQUE(step_id,input_revision)
);
-- Published graphs are the sole configuration snapshot. Prevent mutation and
-- removal of a publication referenced by a task or requirement rule snapshot.
CREATE OR REPLACE FUNCTION protect_task_workflow_publication() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_TABLE_NAME='work_items' THEN
  IF OLD.workflow_publication_id IS NOT NULL AND NEW.workflow_publication_id IS DISTINCT FROM OLD.workflow_publication_id THEN RAISE EXCEPTION 'task workflow publication is immutable'; END IF;
  IF OLD.workflow_publication_id IS NOT NULL AND OLD.status='completed' AND NEW.status IS DISTINCT FROM OLD.status THEN RAISE EXCEPTION 'workflow task reopening is not supported yet'; END IF;
  IF NEW.workflow_publication_id IS NOT NULL AND NEW.status='completed' AND NEW.status IS DISTINCT FROM OLD.status AND NOT EXISTS (
   SELECT 1 FROM workflow_execution_instances i WHERE i.work_item_id=NEW.id AND i.status='COMPLETED'
    AND NOT EXISTS (SELECT 1 FROM workflow_execution_steps s WHERE s.instance_id=i.id AND s.status<>'CONFIRMED')
  ) THEN RAISE EXCEPTION 'confirm workflow steps before completing task'; END IF;
  RETURN NEW;
 END IF;
 IF TG_OP='UPDATE' AND (NEW.graph IS DISTINCT FROM OLD.graph OR NEW.workflow_id IS DISTINCT FROM OLD.workflow_id OR NEW.version IS DISTINCT FROM OLD.version) THEN RAISE EXCEPTION 'workflow publication is immutable'; END IF;
 RETURN NEW;
END $$;
DROP TRIGGER IF EXISTS protect_task_workflow_publication ON work_items;
CREATE TRIGGER protect_task_workflow_publication BEFORE UPDATE OF workflow_publication_id, status ON work_items FOR EACH ROW EXECUTE FUNCTION protect_task_workflow_publication();
DROP TRIGGER IF EXISTS protect_workflow_publication_content ON workflow_publications;
CREATE TRIGGER protect_workflow_publication_content BEFORE UPDATE ON workflow_publications FOR EACH ROW EXECUTE FUNCTION protect_task_workflow_publication();
-- A role may have no members yet: its pinned rule must protect the publication
-- even before work_items exists. Includes soft-deleted nodes to retain history.
CREATE OR REPLACE FUNCTION protect_requirement_rule_publication() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF EXISTS (SELECT 1 FROM requirement_nodes n
   WHERE n.default_task_rules::jsonb @> jsonb_build_array(jsonb_build_object('workflowPublicationId', OLD.id::text))) THEN
  RAISE EXCEPTION 'publication is referenced by requirement task rules' USING ERRCODE='23503';
 END IF;
 RETURN OLD;
END $$;
DROP TRIGGER IF EXISTS protect_requirement_rule_publication ON workflow_publications;
CREATE TRIGGER protect_requirement_rule_publication BEFORE DELETE ON workflow_publications
 FOR EACH ROW EXECUTE FUNCTION protect_requirement_rule_publication();
COMMIT;
