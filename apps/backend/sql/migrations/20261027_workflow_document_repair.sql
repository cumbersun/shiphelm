BEGIN;
-- Keep per-run registration and single repair state on the existing execution row.
-- NULL issues means no document registration receipt (including FORM runs).
ALTER TABLE local_conversation_runs
 ADD COLUMN IF NOT EXISTS workflow_projection_issues jsonb,
 ADD COLUMN IF NOT EXISTS workflow_saved_output_ids jsonb NOT NULL DEFAULT '[]'::jsonb,
 ADD COLUMN IF NOT EXISTS workflow_repair_state varchar(24) NOT NULL DEFAULT 'NONE'
 CHECK (workflow_repair_state IN ('NONE','PENDING','QUEUED','SKIPPED','FAILED')),
 ADD COLUMN IF NOT EXISTS workflow_repair_run_id uuid REFERENCES local_conversation_runs(id) ON DELETE SET NULL,
 ADD COLUMN IF NOT EXISTS workflow_repair_message text NOT NULL DEFAULT '';
CREATE UNIQUE INDEX IF NOT EXISTS ux_local_runs_workflow_repair_run
 ON local_conversation_runs(workflow_repair_run_id) WHERE workflow_repair_run_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS ix_local_runs_workflow_repair_pending
 ON local_conversation_runs(created_at,id) WHERE workflow_repair_state='PENDING';
COMMIT;
