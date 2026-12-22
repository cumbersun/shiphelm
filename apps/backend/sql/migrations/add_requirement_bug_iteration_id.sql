-- requirements / bugs 关联平台迭代
-- Spec: docs/product/迭代管理/技术方案.md §九

ALTER TABLE public.requirements
    ADD COLUMN IF NOT EXISTS iteration_id uuid NULL;

ALTER TABLE public.bugs
    ADD COLUMN IF NOT EXISTS iteration_id uuid NULL;

CREATE INDEX IF NOT EXISTS idx_requirements_iteration_id
    ON public.requirements (iteration_id)
    WHERE iteration_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_bugs_iteration_id
    ON public.bugs (iteration_id)
    WHERE iteration_id IS NOT NULL;
