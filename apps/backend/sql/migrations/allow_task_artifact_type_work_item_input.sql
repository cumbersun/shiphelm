BEGIN;

-- Requirement task pages upload input materials as WORK_ITEM_INPUT.
-- Older 八期 DDL only allowed DRAFT/FINAL, which rejects those inserts.
ALTER TABLE public.task_artifacts
    ALTER COLUMN artifact_type TYPE VARCHAR(32),
    ALTER COLUMN artifact_type SET DEFAULT 'DRAFT',
    ALTER COLUMN artifact_type SET NOT NULL;

ALTER TABLE public.task_artifacts
    DROP CONSTRAINT IF EXISTS task_artifacts_artifact_type_check;

ALTER TABLE public.task_artifacts
    ADD CONSTRAINT task_artifacts_artifact_type_check
    CHECK (artifact_type IN ('WORK_ITEM_INPUT', 'DRAFT', 'FINAL'));

COMMENT ON COLUMN public.task_artifacts.artifact_type IS
    '产物类型: WORK_ITEM_INPUT=任务输入物料, DRAFT=临时稿, FINAL=终稿';

COMMIT;
