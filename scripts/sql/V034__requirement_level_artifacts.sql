BEGIN;

ALTER TABLE public.task_artifacts
    ADD COLUMN IF NOT EXISTS requirement_id UUID REFERENCES public.requirements(id);

ALTER TABLE public.task_artifacts
    ALTER COLUMN requirement_node_id DROP NOT NULL;

CREATE INDEX IF NOT EXISTS idx_task_artifacts_requirement_documents
    ON public.task_artifacts(requirement_id, created_at)
    WHERE requirement_node_id IS NULL AND work_item_id IS NULL AND deleted_at IS NULL;

COMMENT ON COLUMN public.task_artifacts.requirement_id IS
    'Owning requirement; node-free FINAL artifacts are requirement-level documents.';

COMMIT;
