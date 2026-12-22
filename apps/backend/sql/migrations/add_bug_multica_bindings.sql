-- REQ-24478. Apply after add_mission_multica_bindings.sql, before deploying the backend.
BEGIN;
ALTER TABLE work_item_multica_bindings ADD COLUMN IF NOT EXISTS bug_id UUID;
ALTER TABLE work_item_multica_bindings DROP CONSTRAINT IF EXISTS multica_binding_target_check;
ALTER TABLE work_item_multica_bindings ADD CONSTRAINT multica_binding_target_check CHECK (
    num_nonnulls(work_item_id, mission_id, bug_id) = 1
    AND (work_item_id IS NULL) = (requirement_node_id IS NULL)
);
CREATE UNIQUE INDEX IF NOT EXISTS work_item_multica_bindings_bug_idx
    ON work_item_multica_bindings(bug_id) WHERE bug_id IS NOT NULL;
COMMIT;
