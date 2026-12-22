-- ============================================================================================
-- 用例管理平台 · 回滚 case-management-cex-modules.sql（数据变更，DML）
-- ============================================================================================
-- 作用：把 case-management-cex-modules.sql 建的模块软删（写 deleted_at）。
-- 范围：「CEX&DEX&LDT」空间下、名字等于所属业务线名的一级模块，并且同时满足：
--       没有创建人（页面上建的模块都有创建人，不会被删）、不是系统「未分类」模块、里面没有集合、下面没有子模块。
--       已经用起来的模块会留下；确实要删的，先在页面上移走集合和子模块，再在页面上删。
-- 执行：① 审核平台：本文件作为上线工单提交（一条 UPDATE）。
--       ② psql：psql "$DSN" -v ON_ERROR_STOP=1 -f case-management-cex-modules-rollback.sql
-- ============================================================================================

UPDATE public.case_modules m SET deleted_at = now(), updated_at = now()
FROM public.spaces s, public.business b
WHERE s.id = m.space_id AND s.name = 'CEX&DEX&LDT' AND s.deleted_at IS NULL
  AND b.id = m.business_id AND m.name = left(btrim(b.name), 60)
  AND m.parent_id IS NULL AND m.created_by IS NULL AND m.is_system = false AND m.deleted_at IS NULL
  AND NOT EXISTS (SELECT 1 FROM public.case_sets cs WHERE cs.module_id = m.id AND cs.deleted_at IS NULL)
  AND NOT EXISTS (SELECT 1 FROM public.case_modules c WHERE c.parent_id = m.id AND c.deleted_at IS NULL);
