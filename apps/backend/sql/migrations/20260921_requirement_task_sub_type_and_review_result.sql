-- Merged from 20260921_requirement_task_sub_type.sql, 20260921_requirement_task_sub_type_default.sql
-- and 20260921_work_item_review_result.sql into a single ordered migration.
-- Idempotent: safe to re-run on databases that already applied any subset of the originals.
-- Run after 20260915_requirement_template_task_rules.sql; transaction is fine (no CONCURRENTLY).
BEGIN;
-- Operation task subtypes generated from template default task rules.
-- task_sub_type: NULL / default / review / release.
ALTER TABLE public.work_items ADD COLUMN IF NOT EXISTS task_sub_type varchar(16);
ALTER TABLE public.work_items DROP CONSTRAINT IF EXISTS work_items_task_sub_type_check;
ALTER TABLE public.work_items ADD CONSTRAINT work_items_task_sub_type_check CHECK (task_sub_type IS NULL OR task_sub_type IN ('default','review','release'));
-- Record a pass/fail result only for review-subtype work items.
ALTER TABLE public.work_items ADD COLUMN IF NOT EXISTS review_result varchar(16);
ALTER TABLE public.work_items DROP CONSTRAINT IF EXISTS work_items_review_result_check;
ALTER TABLE public.work_items ADD CONSTRAINT work_items_review_result_check CHECK (
    review_result IS NULL OR (
        task_sub_type IS NOT DISTINCT FROM 'review'
        AND review_result IN ('passed', 'failed')
    )
);
COMMIT;
