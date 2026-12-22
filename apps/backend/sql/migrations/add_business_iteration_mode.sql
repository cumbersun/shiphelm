-- business.iteration_mode：业务线迭代节奏（week / biweek / none）
-- Spec: docs/product/迭代管理/技术方案.md §十

ALTER TABLE public.business
    ADD COLUMN IF NOT EXISTS iteration_mode varchar(16) NOT NULL DEFAULT 'none';

ALTER TABLE public.business
    DROP CONSTRAINT IF EXISTS business_iteration_mode_check;

ALTER TABLE public.business
    ADD CONSTRAINT business_iteration_mode_check
    CHECK (iteration_mode IN ('week', 'biweek', 'none'));
