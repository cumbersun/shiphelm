-- ============================================================================================
-- 用例管理平台 · 给「CEX&DEX&LDT」空间的一级业务线各建一个模块（数据变更，DML）
-- 2026-11-20，须在 case-management-release.sql 执行完之后执行
-- ============================================================================================
-- 作用：给「CEX&DEX&LDT」空间下每条启用的一级业务线，在「需求用例」分类建一个一级模块，模块名等于业务线名
--       （去掉前后空格；模块名最多 60 个字，业务线名更长的取前 60 个字）。子线、停用和已删的业务线不建。
-- 幂等：业务线下已有同名一级模块（不区分大小写）就跳过，可以重复执行。
-- 执行：① 审核平台：本文件作为上线工单提交，共两条语句。
--          第 1 条检查空间存在且不重名，不满足就报错停下，第 2 条不会执行——多半是空间名和生产上写得不一样；
--          第 2 条建模块，影响行数 = 该空间启用的一级业务线数 − 已有同名一级模块的条数。
--       ② psql：psql "$DSN" -v ON_ERROR_STOP=1 -f case-management-cex-modules.sql
-- 回滚：同目录 case-management-cex-modules-rollback.sql。
-- 说明：新模块没有创建人（created_by 为空），排在已有模块后面。
-- ============================================================================================

DO $$
BEGIN
    IF (SELECT count(1) FROM public.spaces WHERE name = 'CEX&DEX&LDT' AND deleted_at IS NULL) <> 1 THEN
        RAISE EXCEPTION '空间 CEX&DEX&LDT 不存在或有重名，未建模块';
    END IF;
END $$;

INSERT INTO public.case_modules (space_id, business_id, catalog_type, name)
SELECT sb.space_id, b.id, c.catalog_type, left(btrim(b.name), 60)
FROM public.spaces s
JOIN public.space_business sb ON sb.space_id = s.id AND sb.deleted_at IS NULL
JOIN public.business b ON b.id = sb.business_id
CROSS JOIN (VALUES ('REQUIREMENT')) AS c(catalog_type)
WHERE s.name = 'CEX&DEX&LDT' AND s.deleted_at IS NULL
  AND b.parent_id IS NULL AND b.status = 'ACTIVE' AND b.deleted_at IS NULL
  AND NOT EXISTS (
      SELECT 1 FROM public.case_modules m
      WHERE m.space_id = sb.space_id AND m.business_id = b.id AND m.catalog_type = c.catalog_type
        AND m.parent_id IS NULL AND m.deleted_at IS NULL AND lower(m.name) = lower(left(btrim(b.name), 60)));
