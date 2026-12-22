-- requirements 增加实际发布时间
-- 当 title=需求发布 的节点下全部未删除 work item 均为 completed 时，由运行时写入当前时间戳
ALTER TABLE public.requirements
ADD COLUMN IF NOT EXISTS released_at timestamptz NULL;

COMMENT ON COLUMN public.requirements.released_at IS
'实际发布时间：当 title=需求发布 的节点下全部未删除 work item 均为 completed 时，写入最后一条完成时的当前时间戳';

CREATE INDEX IF NOT EXISTS idx_requirements_released_at
ON public.requirements (released_at)
WHERE deleted_at IS NULL AND released_at IS NOT NULL;
