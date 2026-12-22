BEGIN;

ALTER TABLE public.task_artifacts
    ALTER COLUMN task_id DROP NOT NULL;

COMMENT ON COLUMN public.task_artifacts.task_id IS
    'Optional producer task; human work-item/node uploads may not have a requirement task.';

COMMIT;
