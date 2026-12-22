-- REQ-5210：草稿与提交快照分离。完成的验收任务只能展示最后一次提交的报告内容。
BEGIN;

ALTER TABLE public.work_item_acceptance_reports
    ADD COLUMN IF NOT EXISTS last_submitted_content JSONB;

-- 历史数据未保存独立的提交快照，保留迁移时的现有内容作为可展示的最近快照。
UPDATE public.work_item_acceptance_reports
SET last_submitted_content = content
WHERE submission_count > 0
  AND last_submitted_at IS NOT NULL
  AND last_submitted_content IS NULL;

ALTER TABLE public.work_item_acceptance_reports
    DROP CONSTRAINT IF EXISTS work_item_acceptance_reports_last_submitted_content_check;

ALTER TABLE public.work_item_acceptance_reports
    ADD CONSTRAINT work_item_acceptance_reports_last_submitted_content_check
    CHECK (last_submitted_content IS NULL OR jsonb_typeof(last_submitted_content) = 'object');

COMMIT;
