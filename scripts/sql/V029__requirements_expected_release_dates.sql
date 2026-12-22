-- 需求按端期望发布日期：新环境直接建列；已按旧名建列的环境改为 RENAME。
-- 口径：各端「需求发布」子任务 planned_end_at 的 MAX（date）。
-- 与 expected_release_at（人工填写的整体期望上线时间）、released_date / released_at（整体发布日）区分。

DO $$
DECLARE
    rec record;
BEGIN
    FOR rec IN
        SELECT *
        FROM (
            VALUES
                ('fe_released_date', 'fe_expected_release_date'),
                ('app_released_date', 'app_expected_release_date'),
                ('server_released_date', 'server_expected_release_date')
        ) AS mapping(old_name, new_name)
    LOOP
        IF EXISTS (
            SELECT 1
            FROM information_schema.columns
            WHERE table_schema = 'public'
              AND table_name = 'requirements'
              AND column_name = rec.old_name
        ) AND NOT EXISTS (
            SELECT 1
            FROM information_schema.columns
            WHERE table_schema = 'public'
              AND table_name = 'requirements'
              AND column_name = rec.new_name
        ) THEN
            EXECUTE format(
                'ALTER TABLE public.requirements RENAME COLUMN %I TO %I',
                rec.old_name,
                rec.new_name
            );
        END IF;
    END LOOP;
END $$;

ALTER TABLE public.requirements
ADD COLUMN IF NOT EXISTS fe_expected_release_date date NULL,
ADD COLUMN IF NOT EXISTS app_expected_release_date date NULL,
ADD COLUMN IF NOT EXISTS server_expected_release_date date NULL;

COMMENT ON COLUMN public.requirements.fe_expected_release_date IS
'FE 期望发布日期（由 title=需求发布 且 release_tag=FE 的 work item 计划结束日汇总维护）';

COMMENT ON COLUMN public.requirements.app_expected_release_date IS
'APP 期望发布日期（由 title=需求发布 且 release_tag=APP 的 work item 计划结束日汇总维护）';

COMMENT ON COLUMN public.requirements.server_expected_release_date IS
'服务端期望发布日期（由 title=需求发布 且 release_tag=SERVER 的 work item 计划结束日汇总维护）';
