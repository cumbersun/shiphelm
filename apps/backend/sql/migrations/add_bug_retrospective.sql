-- REQ-4550 Bug 流程优化：线上问题复盘（bugs.retrospective）+「不属于漏测的原因」枚举。
--
-- 执行方式：psql "<连接串>" -v ON_ERROR_STOP=1 -f 本文件
-- 两段都是幂等的（IF NOT EXISTS / ON CONFLICT），中途失败可直接重跑。
-- 加可空列是纯元数据操作，不重写表；lock_timeout 防止 DDL 排队时把 bugs 表卡住，拿不到锁重跑即可。
SET lock_timeout = '3s';

-- 复盘字段整体存 JSONB，列可空：非生产阶段的 Bug 永远不会有值，后端解析失败一律当作未填。
-- 键名与后端 types.BugRetrospective 一致：
--   missedReport / missedTest (bool) · notMissedTestReason (enum key) · impactScope / codeImages /
--   occurrence / solution / improvement (HTML) · codeReviewerIds (uuid[])
-- 缺陷根因复用 bugs.note，解决结果复用 bugs.resolution->>'reason'，不在此重复存。
ALTER TABLE public.bugs
    ADD COLUMN IF NOT EXISTS retrospective jsonb;

COMMENT ON COLUMN public.bugs.retrospective IS
    'Production incident retrospective (REQ-4550); nullable, keys mirror types.BugRetrospective';

-- 「不属于漏测的原因」枚举，item_key 与后端 types.BugNotMissedTestReasonOptions 一致。
INSERT INTO public.enum_configs (
    entity_type,
    field_key,
    item_key,
    cn_value,
    en_value,
    sort_order,
    active
) VALUES
    ('bug', 'notMissedTestReason', 'found_on_release',         '上线过程中发现并解决，未造成生产影响', 'Found and fixed during release, no production impact', 0, true),
    ('bug', 'notMissedTestReason', 'internal_found_no_impact', 'RD 或 QC 发现的线上问题，未造成影响',   'Found by RD/QC in production, no impact',             1, true),
    ('bug', 'notMissedTestReason', 'agreed_prod_test',         '多方同意在生产环境测试',               'Agreed to test in production',                        2, true),
    ('bug', 'notMissedTestReason', 'hidden_design_defect',     '隐藏设计缺陷（用例评审未发现）',       'Hidden design defect missed in case review',          3, true),
    ('bug', 'notMissedTestReason', 'rare_condition',           '低概率条件组合才出现（代码耦合）',     'Rare condition combination (code coupling)',          4, true),
    ('bug', 'notMissedTestReason', 'legacy_6m',                '6 个月前代码变更的历史问题',           'Legacy issue from code changed 6+ months ago',        5, true),
    ('bug', 'notMissedTestReason', 'compat_not_required',      '兼容性测试策略未要求覆盖',             'Not covered by compatibility test strategy',          6, true),
    ('bug', 'notMissedTestReason', 'no_prod_impact',           '未对生产造成影响',                     'No production impact',                                7, true),
    ('bug', 'notMissedTestReason', 'phase_one_minor',          '一期项目，生产影响轻微',               'Phase-one project, minor production impact',          8, true),
    ('bug', 'notMissedTestReason', 'efficiency_over_quality',  '战略上以效率换质量',                   'Strategic trade-off: efficiency over quality',        9, true)
ON CONFLICT (entity_type, field_key, item_key) DO UPDATE SET
    cn_value = EXCLUDED.cn_value,
    en_value = EXCLUDED.en_value,
    sort_order = EXCLUDED.sort_order,
    active = EXCLUDED.active;
