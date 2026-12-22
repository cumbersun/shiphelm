-- requirements 增加发布时间（由「需求发布」节点 work item 计划结束日汇总维护）
ALTER TABLE public.requirements
ADD COLUMN IF NOT EXISTS released_date date NULL;

COMMENT ON COLUMN public.requirements.released_date IS
'需求发布时间（由 title=需求发布 的节点下 work item 计划结束日汇总维护）';

CREATE INDEX IF NOT EXISTS idx_requirements_released_date
ON public.requirements (released_date)
WHERE deleted_at IS NULL AND released_date IS NOT NULL;
