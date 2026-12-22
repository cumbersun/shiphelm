-- iterations / iteration_calendars 增加 created_by（创建人 UUID）
-- Spec: docs/product/迭代管理/技术方案.md

ALTER TABLE public.iterations
    ADD COLUMN IF NOT EXISTS created_by uuid NULL;

ALTER TABLE public.iteration_calendars
    ADD COLUMN IF NOT EXISTS created_by uuid NULL;

CREATE INDEX IF NOT EXISTS idx_iterations_created_by
    ON public.iterations (created_by)
    WHERE deleted_at IS NULL AND created_by IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_iteration_calendars_created_by
    ON public.iteration_calendars (created_by)
    WHERE deleted_at IS NULL AND created_by IS NOT NULL;
