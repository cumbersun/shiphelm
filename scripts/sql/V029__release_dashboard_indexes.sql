-- 发布看板只按预期发布时间、需求状态和所属空间读取数据，不依赖发布节点或模板映射。
-- 兼容已执行过旧版 V029 的环境：移除不再使用的 released_date 看板专用索引。
DROP INDEX IF EXISTS public.idx_requirements_dashboard_date;

CREATE INDEX IF NOT EXISTS idx_requirements_dashboard_expected_release_at
    ON public.requirements(expected_release_at, priority, requirement_no)
    WHERE deleted_at IS NULL
      AND UPPER(COALESCE(status, '')) NOT IN ('TERMINATED', 'CANCELLED', 'ARCHIVED')
      AND expected_release_at IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_projects_dashboard_space
    ON public.projects(space_id, id)
    WHERE deleted_at IS NULL;
