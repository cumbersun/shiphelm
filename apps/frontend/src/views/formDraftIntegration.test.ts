import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const bugCreateSource = readFileSync(new URL('./project-space/bugs/BugCreateModal.tsx', import.meta.url), 'utf8');
const requirementCreateSource = readFileSync(new URL('./requirement-create/CreateRequirementPage.tsx', import.meta.url), 'utf8');
const taskPanelSource = readFileSync(new URL('./requirement-lifecycle/TaskManagementPanelV5.tsx', import.meta.url), 'utf8');

test('new bug form saves, restores and clears its draft', () => {
    assert.match(bugCreateSource, /onValuesChange=\{persistDraft\}/);
    // 关抽屉时补写：只靠防抖的话「输入完立刻关」这一下永远存不进去
    assert.match(bugCreateSource, /useEffect\(\(\) => flushDraft, \[flushDraft\]\);/);
    assert.match(bugCreateSource, /isBugCreateDraftSnapshot\(stored\)/);
    // 经办人 / 关联需求的候选列表是分页拉的，草稿要连展示信息一起存回缓存
    assert.match(bugCreateSource, /setAssigneeOptionCache\(\(prev\) => \(\{ \.\.\.restoredAssignees, \.\.\.prev \}\)\);/);
    assert.match(bugCreateSource, /const restoredRequirements = stored\.requirementOptions \?\? \[\];/);
    // 恢复要幂等：StrictMode 的二次挂载会清空 Form store，只恢复一次会留下空表单
    assert.match(bugCreateSource, /const current = form\.getFieldsValue\(\);\s*\n\s*if \(hasDraftChanges\(current, initialFormValues\)\) return;/);
    // 枚举没回来时 Form.Item 还没挂载，写值会被 preserve={false} 丢掉
    assert.match(bugCreateSource, /if \(enumsPending\) return;/);
    assert.match(bugCreateSource, /cancelPendingDraftWrite\(\);\s*\n\s*clearFormDraft\(draftStorageKey\);/);
    assert.match(bugCreateSource, /buildFormDraftKey\('bug-create', \[spaceId, fixedRequirement\?\.id\]\)/);
    // 与新建需求同一套语义：右上角 × 收起（留草稿），底部「取消」放弃（清草稿）
    assert.match(bugCreateSource, /const handleDiscard = \(\) => \{[\s\S]*?clearFormDraft\(draftStorageKey\);[\s\S]*?handleClose\(\);/);
    assert.match(bugCreateSource, /onClick=\{handleDiscard\}>\s*\n\s*取消/);
    assert.match(bugCreateSource, /<DrawerClose ariaLabel="关闭新建 BUG"[^>]*onClick=\{handleClose\}/);
});

test('new requirement form saves, restores and clears its draft', () => {
    assert.match(requirementCreateSource, /onValuesChange=\{\(_changed, allValues\) => persistDraft\(allValues\)\}/);
    assert.match(requirementCreateSource, /useEffect\(\(\) => flushDraft, \[flushDraft\]\);/);
    assert.match(requirementCreateSource, /isRequirementCreateDraftSnapshot\(stored\)/);
    // 草稿是否值得恢复：相对静态默认有实质内容，且标题或描述至少填了一个
    assert.match(requirementCreateSource, /isRequirementCreateDraftRestorable\(stored\.values, draftBaseline\.values\)/);
    assert.match(requirementCreateSource, /cancelPendingDraftWrite\(\);\s*\n\s*if \(draftEnabled\) clearFormDraft\(draftStorageKey\);/);
    // 复制需求复用同一个表单且自带预填，不能和普通新建共用草稿
    assert.match(requirementCreateSource, /const draftEnabled = !initialValues;/);
    // 复制需求把标题和描述也带过来，它们同样走 copy 这一档
    assert.match(requirementCreateSource, /put\('title', initialValues\.title\);/);
    assert.match(requirementCreateSource, /put\('description', initialValues\.description\);/);
    assert.match(requirementCreateSource, /const stored = draftEnabled \? readFormDraft<unknown>\(draftStorageKey\) : null;/);
    // 「值不值得恢复」两处判定必须同源：决定要不要请求默认值的那处，和 seed 时决定草稿参不参与的那处。
    // 只改一处会错位成「不请求默认值又不用草稿」，表单直接空着。
    assert.equal(
        requirementCreateSource.match(/isRequirementCreateDraftRestorable\(stored\.values, draftBaseline\.values\)/g)?.length,
        2,
    );
    // 标题和描述都空的草稿不恢复，让位给默认值；草稿本身保留，按 7 天过期自然清掉
    assert.doesNotMatch(
        requirementCreateSource,
        /isRequirementCreateDraftSnapshot\(stored\)\s*\n\s*&& hasDraftChanges\(stored\.values, draftBaseline\.values\)/,
    );
    assert.match(requirementCreateSource, /if \(draftEnabled\) clearFormDraft\(draftStorageKey\);/);
    // 右上角 × 只是收起（草稿留着），底部「取消」是明确放弃（草稿清掉）
    assert.match(requirementCreateSource, /const handleCancel = closeForm;/);
    assert.match(requirementCreateSource, /const handleDiscard = \(\) => \{[\s\S]*?clearFormDraft\(draftStorageKey\);[\s\S]*?closeForm\(\);/);
    assert.match(requirementCreateSource, /onClick=\{handleDiscard\}>\s*\n\s*取消/);
    // 迭代候选没拉回来时不能判定「该迭代不存在」
    assert.match(requirementCreateSource, /if \(!shouldSelectIteration \|\| !iterationsData\) return;/);
    // 初值来源仲裁：复制 > 草稿 > 默认值，一次解析一次写入
    assert.match(requirementCreateSource, /resolveRequirementCreateInitialValues\(\{\s*\n\s*copy: copySeedValues,\s*\n\s*draft: draftSnapshot\?\.values,\s*\n\s*defaults: seedDefaults,/);
    assert.match(requirementCreateSource, /const \[formSeeded, setFormSeeded\] = useState\(false\);/);
    // 有复制值或可恢复的草稿时，默认值那一档根本用不上，连请求都不发
    assert.match(requirementCreateSource, /const needsDefaultValueSources = !initialValues && !hasRestorableDraft;/);
    assert.match(requirementCreateSource, /useRecentRequirementSelectionQuery\(currentSpaceId, \{ enabled: needsDefaultValueSources \}\)/);
    // 就绪判断用 isFetching：最近使用那个接口报错时也要放行，否则默认值永远填不上
    assert.match(requirementCreateSource, /\(!needsDefaultValueSources \|\| !isRecentLeadBusinessFetching\);/);
    // 任何一个来源迟迟不回，也要超时兜底把表单填上，不能让用户对着空表单干等
    assert.match(requirementCreateSource, /const initialValueSourcesReady = Boolean\(currentSpaceId\)\s*\n\s*&& \(allInitialValueSourcesSettled \|\| seedDeadlineReached\);/);
    // 联动清空只在初值落位之后生效
    // 业务线那条要在 seed 之前完全不参与：早一步记下「业务线是空的」，
    // seed 写入复制/草稿的业务线时就会被判成用户改动，把迭代顺手清掉
    assert.match(requirementCreateSource, /if \(isBusinessLinesLoading \|\| !formSeeded\) return;/);
    // 基线从 Form store 读，useWatch 比 seed 慢一拍
    assert.match(requirementCreateSource, /previousPrimaryBusinessIdRef\.current = resolveBusinessLineSelection\(\s*\n\s*businessLines,\s*\n\s*form\.getFieldValue\('leadBusinessId'\)/);
    for (const guard of [
        /if \(!formSeeded \|\| isProjectsLoading\) return;/,
        /if \(!formSeeded \|\| !showSpaceSelector\) return;/,
    ]) {
        assert.match(requirementCreateSource, guard);
    }
    // 这些补丁被统一模型取代，不该再出现
    assert.doesNotMatch(requirementCreateSource, /skipIterationResetRef/);
    assert.doesNotMatch(requirementCreateSource, /draftRestoreSettled/);
    assert.doesNotMatch(requirementCreateSource, /pdDefaultAppliedRef/);
});

test('inline task draft survives editor resets but not an explicit cancel', () => {
    assert.match(taskPanelSource, /const closeTaskEditors = \(\) => \{\s*\n[^}]*persistDraftTask\(draftTaskRef\.current\);/);
    assert.match(taskPanelSource, /const resetCreateForm = \(\) => \{\s*\n\s*clearFormDraft\(draftStorageKey\);/);
    // 草稿行收起时不能顺手清 storage，否则收起后再卸载会把刚存的内容删掉
    assert.match(taskPanelSource, /if \(!draft\) return;\s*\n\s*const shouldKeep = hasInlineTaskDraftContent/);
    assert.match(taskPanelSource, /buildFormDraftKey\('work-item-create', \[reqId, selectedCardId\]\)/);
});
