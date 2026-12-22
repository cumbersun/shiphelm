-- T17（2026-08-17）：Abee 批量创建 Bug / 批量创建需求的批级来源标记。
--
-- 用途：批量端点（POST /api/agent/bugs:batch，见 agent_mcp_bug_batch_logic.go）会给每条
-- Bug 写 auto_source = 'abee_batch_import'。这个值必须存在于 enum_configs 且 active = true，
-- 否则前端 Bug 详情/列表把它显示成未知选项，codrive.enum.list 也不会返回它
-- （枚举查询带 `active = true` 过滤，见 agent_mcp_enum_logic.go）。
--
-- enum_configs 是全局表（无 space 维度），执行一次全环境生效。
--
-- 幂等：ON CONFLICT 指定 (entity_type, field_key, item_key) 冲突键并 DO UPDATE，
-- 重复执行安全，且能把已存在但字段不对（比如被置为 active=false）的行纠正回来。
-- 写法与 update_bug_type_enums.sql 保持一致。
--
-- 注意：active 显式写 true，不依赖列默认值——本文件会交由管理员在生产库执行，
-- 生产库的列默认值无法在此预先核实，显式赋值可消除这个不确定性。
-- （test 库实测：该行插入后 /api/enums?entityType=bug 的 autoSource 中可见「Abee批量导入」。）

INSERT INTO public.enum_configs (
    entity_type,
    field_key,
    item_key,
    cn_value,
    en_value,
    sort_order,
    active
) VALUES
    ('bug', 'autoSource', 'abee_batch_import', 'Abee批量导入', 'Abee Batch Import', 6, true)
ON CONFLICT (entity_type, field_key, item_key) DO UPDATE SET
    cn_value   = EXCLUDED.cn_value,
    en_value   = EXCLUDED.en_value,
    sort_order = EXCLUDED.sort_order,
    active     = EXCLUDED.active;
