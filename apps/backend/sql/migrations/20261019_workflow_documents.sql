-- INLINE document generation, adoption and immutable confirmation metadata.
-- Apply after 20261016_workflow_manual_execution.sql and 20261016_workflow_form_ai.sql.
BEGIN;
ALTER TABLE workflow_execution_outputs ADD COLUMN IF NOT EXISTS materials jsonb NOT NULL DEFAULT '[]';
ALTER TABLE workflow_execution_outputs ADD COLUMN IF NOT EXISTS material_version bigint NOT NULL DEFAULT 1;
ALTER TABLE workflow_execution_confirmations ADD COLUMN IF NOT EXISTS material_snapshot jsonb NOT NULL DEFAULT '[]';
-- Run.final_text is the only document body. Existing runtime cleanup retains Runs.
COMMIT;
