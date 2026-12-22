BEGIN;

DROP INDEX IF EXISTS public.uk_work_items_quality_review_source;

CREATE UNIQUE INDEX IF NOT EXISTS uk_work_items_quality_review_source
ON public.work_items (source_work_item_id)
WHERE work_item_type = 'review'
  AND deleted_at IS NULL
  AND source_work_item_id IS NOT NULL
  AND extra #>> '{review,reviewType}' = 'REQUIREMENT_QUALITY_REVIEW';

CREATE UNIQUE INDEX IF NOT EXISTS uk_work_items_collaboration_assessment_source
ON public.work_items (source_work_item_id)
WHERE work_item_type = 'review'
  AND deleted_at IS NULL
  AND source_work_item_id IS NOT NULL
  AND extra #>> '{review,reviewType}' = 'REQUIREMENT_COLLABORATION_ASSESSMENT';

COMMIT;
