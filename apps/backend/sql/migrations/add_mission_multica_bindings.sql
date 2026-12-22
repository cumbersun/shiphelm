-- REQ-11304. Apply after add_multica_integration.sql, before the new backend.
BEGIN;
ALTER TABLE work_item_multica_bindings
    ADD COLUMN IF NOT EXISTS mission_id UUID,
    ALTER COLUMN work_item_id DROP NOT NULL,
    ALTER COLUMN requirement_node_id DROP NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS work_item_multica_bindings_mission_idx
    ON work_item_multica_bindings(mission_id);
DO $$ BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint
        WHERE conname = 'multica_binding_target_check'
          AND conrelid = 'work_item_multica_bindings'::regclass) THEN
        ALTER TABLE work_item_multica_bindings ADD CONSTRAINT multica_binding_target_check CHECK (
            (work_item_id IS NOT NULL AND requirement_node_id IS NOT NULL AND mission_id IS NULL)
            OR (mission_id IS NOT NULL AND work_item_id IS NULL AND requirement_node_id IS NULL)
        );
    END IF;
END $$;
COMMIT;
