-- ============================================================================================
-- 用例管理平台 · 发布后核对查询（只读，单条 SELECT）
-- 生成自代码版本 1374d3bbb，与 case-management-release.sql 配套
-- ============================================================================================
-- 用法：case-management-release.sql 执行完后，在审核平台「SQL 查询」里运行本文件（平台的上线工单不接受查询语句），
--       或 psql "$DSN" -f case-management-verify.sql。
-- 期望：case 表 31；CASE 权限键 10；AGENT_CASE 目录行 4；用例域审计规则不少于 12；
--       「已分配 CASE 键的权限组」在业务分配权限组之前为 0，分配之后应大于 0。
-- ============================================================================================
SELECT 'case 表' AS item, count(1)::text AS value
FROM information_schema.tables WHERE table_schema='public' AND (table_name LIKE 'case\_%' OR table_name = 'cases')
UNION ALL SELECT 'CASE 权限键', count(1)::text FROM public.permission_items WHERE deleted_at IS NULL AND item_key IN ('CASE_VIEW','CASE_EDIT','CASE_IMPORT','CASE_REVIEW_INITIATE','CASE_REVIEW_PARTICIPATE','CASE_REVIEW_CLOSE','CASE_BASELINE_MANAGE','CASE_TRANSFER','CASE_PROPOSAL_DECIDE','CASE_CONFIG')
UNION ALL SELECT 'AGENT_CASE 目录行', count(1)::text FROM public.permission_items WHERE deleted_at IS NULL AND item_key IN ('AGENT_CASE_SET_SAVE','AGENT_CASE_SET_GET','AGENT_CASE_WRITE_REQUEST_GET','AGENT_CASE_FIELD_RULE_LIST')
UNION ALL SELECT '用例域审计规则', count(1)::text FROM public.audit_rules WHERE resource_type = 'CASE'
UNION ALL SELECT '已分配 CASE 键的权限组', count(DISTINCT pgi.group_id)::text
    FROM public.permission_group_items pgi JOIN public.permission_items pi ON pi.id = pgi.permission_item_id
    WHERE pgi.deleted_at IS NULL AND pi.deleted_at IS NULL AND pi.item_key LIKE 'CASE\_%';
