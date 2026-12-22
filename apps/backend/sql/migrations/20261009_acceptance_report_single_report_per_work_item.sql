-- REQ-5210：每个验收工作项只能保留一份报告。
-- 旧版本曾按创建人允许同一工作项多份草稿；本迁移保留每个工作项最新的一份，
-- 并移除其余报告及其 Bug 关联，随后建立 work_item_id 唯一约束。
BEGIN;

WITH ranked_reports AS (
    SELECT id,
           row_number() OVER (
               PARTITION BY work_item_id
               ORDER BY last_submitted_at DESC NULLS LAST, updated_at DESC, created_at DESC, id DESC
           ) AS row_number
    FROM public.work_item_acceptance_reports
), removed_reports AS (
    SELECT id FROM ranked_reports WHERE row_number > 1
)
DELETE FROM public.work_item_acceptance_report_bugs
WHERE report_id IN (SELECT id FROM removed_reports);

WITH ranked_reports AS (
    SELECT id,
           row_number() OVER (
               PARTITION BY work_item_id
               ORDER BY last_submitted_at DESC NULLS LAST, updated_at DESC, created_at DESC, id DESC
           ) AS row_number
    FROM public.work_item_acceptance_reports
)
DELETE FROM public.work_item_acceptance_reports
WHERE id IN (SELECT id FROM ranked_reports WHERE row_number > 1);

ALTER TABLE public.work_item_acceptance_reports
    DROP CONSTRAINT IF EXISTS work_item_acceptance_reports_work_item_owner_key;

ALTER TABLE public.work_item_acceptance_reports
    DROP CONSTRAINT IF EXISTS work_item_acceptance_reports_work_item_key;

DROP INDEX IF EXISTS public.ux_work_item_acceptance_reports_work_item_owner;

ALTER TABLE public.work_item_acceptance_reports
    DROP CONSTRAINT IF EXISTS work_item_acceptance_reports_source_check;

ALTER TABLE public.work_item_acceptance_reports
    ADD CONSTRAINT work_item_acceptance_reports_work_item_key UNIQUE (work_item_id),
    ADD CONSTRAINT work_item_acceptance_reports_source_check CHECK (
        (environment = 'test' AND source_work_item_id IS NULL AND source_report_version IS NULL)
        OR (
            environment IN ('pre_release', 'production')
            AND (
                (source_work_item_id IS NULL AND source_report_version IS NULL)
                OR (source_work_item_id IS NOT NULL AND source_report_version IS NOT NULL)
            )
        )
    );

COMMIT;
