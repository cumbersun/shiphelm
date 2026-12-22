-- REQ-5210：草稿按「工作项 + 创建人」隔离。责任人变更后，新责任人不会读取旧责任人的草稿。
BEGIN;

ALTER TABLE public.work_item_acceptance_reports
    DROP CONSTRAINT IF EXISTS work_item_acceptance_reports_work_item_key;

ALTER TABLE public.work_item_acceptance_reports
    DROP CONSTRAINT IF EXISTS work_item_acceptance_reports_work_item_owner_key;

CREATE UNIQUE INDEX IF NOT EXISTS ux_work_item_acceptance_reports_work_item_owner
    ON public.work_item_acceptance_reports (work_item_id, created_by);

COMMIT;
