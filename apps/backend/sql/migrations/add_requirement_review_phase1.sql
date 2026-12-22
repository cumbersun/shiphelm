BEGIN;

-- 信息审查仍是一需求一条；质量审查由后续迁移改为一普通任务一条，
-- 不能再使用 requirement_id + reviewType 的通用唯一约束。
DROP INDEX IF EXISTS public.uk_work_items_requirement_review_type;

CREATE UNIQUE INDEX IF NOT EXISTS uk_work_items_requirement_info_review
ON public.work_items (requirement_id)
WHERE work_item_type = 'review'
  AND deleted_at IS NULL
  AND extra #>> '{review,reviewType}' = 'REQUIREMENT_INFO_REVIEW';

COMMIT;
