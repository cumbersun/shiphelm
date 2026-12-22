import assert from 'node:assert/strict';
import test from 'node:test';
import {
    applyFieldEdit,
    applyStepOp,
    caseStatusName,
    deriveMdCaseData,
    fieldValue,
    newCaseBody,
    normalizePriority,
    ONLY_ONE_STEP,
    parseFields,
    parseSteps,
    removeField,
    stripMarks,
    writeStatusLine,
} from './markdownFields.js';

const UI_RAW = [
    '**用例编号**: TC_M01_001',
    '**优先级**: P1',
    '**前置条件**: 已登录',
    '**测试步骤**:',
    '1. 打开闪兑页',
    '2. 查找旧文案',
    '   续行说明',
    '',
    '**预期结果**:',
    '1. 页面正常打开',
    '2. 找不到旧文案 <!-- AS01 -->',
    '',
    '**用例来源**: PRD方向性',
    '**覆盖维度**: 正常流程',
].join('\n');

test('parseFields：粗体/短横字段头、续行并入、同名合并、带括注的键归一', () => {
    const fields = parseFields(UI_RAW);
    assert.deepEqual(fields.map((f) => f.key), ['用例编号', '优先级', '前置条件', '测试步骤', '预期结果', '用例来源', '覆盖维度']);
    assert.equal(fieldValue(fields, '测试步骤'), '1. 打开闪兑页\n2. 查找旧文案\n续行说明');
    const dash = parseFields('- 类型：正向\n- 预期（=yaml**）：\n  1. 200\n- 预期：\n  2. 有 body');
    assert.deepEqual(dash.map((f) => [f.key, f.value]), [['类型', '正向'], ['预期', '1. 200'], ['预期', '2. 有 body']]);
    assert.equal(fieldValue(dash, '预期'), '1. 200\n2. 有 body');
});

test('parseSteps：分列形态按位配对，多余预期进总预期', () => {
    const det = parseSteps(UI_RAW);
    assert.equal(det.split, true);
    assert.equal(det.pre, '已登录');
    assert.deepEqual(det.rows, [
        { n: '1', action: '打开闪兑页', expect: '页面正常打开' },
        { n: '2', action: '查找旧文案\n续行说明', expect: '找不到旧文案 <!-- AS01 -->' },
    ]);
    assert.equal(det.stepKey, '测试步骤');
    assert.equal(det.expectKey, '预期结果');
    const extra = parseSteps('**步骤**:\n1. a\n**预期**:\n1. x\n2. y');
    assert.equal(extra.overallExpect, '2. y');
});

test('parseSteps：箭头形态与单接口形态', () => {
    const arrow = parseSteps('**步骤**:\n1. 登录 → 预期：200\n2. 对账：余额一致\n**预期**:\n总预期');
    assert.equal(arrow.split, false);
    assert.deepEqual(arrow.rows, [{ n: '1', action: '登录', expect: '200' }, { n: '2', action: '对账', expect: '余额一致' }]);
    assert.equal(arrow.overallExpect, '总预期');
    const single = parseSteps('**入参**: a=1\n**预期**: 200');
    assert.equal(single.multi, false);
    assert.deepEqual(single.rows, [{ n: '1', action: 'a=1', expect: '200' }]);
});

test('applyStepOp：分列两列同动、重排编号、保底与缺字段', () => {
    const inserted = applyStepOp(UI_RAW, 'insert', 0, 0) as string;
    const det = parseSteps(inserted);
    assert.deepEqual(det.rows.map((r) => r.action), ['打开闪兑页', '（新步骤）', '查找旧文案\n续行说明']);
    assert.deepEqual(det.rows.map((r) => r.expect), ['页面正常打开', '（预期结果）', '找不到旧文案 <!-- AS01 -->']);
    assert.ok(inserted.includes('\n3. 查找旧文案\n   续行说明\n'), '续行缩进与块外行原样');
    assert.ok(inserted.includes('**用例来源**: PRD方向性'));

    const moved = applyStepOp(UI_RAW, 'move', 1, -1) as string;
    assert.deepEqual(parseSteps(moved).rows.map((r) => r.expect), ['找不到旧文案 <!-- AS01 -->', '页面正常打开']);
    assert.equal(applyStepOp(UI_RAW, 'move', 0, -1), null);

    const deleted = applyStepOp(UI_RAW, 'delete', 0, 0) as string;
    assert.equal(parseSteps(deleted).rows.length, 1);
    assert.equal(applyStepOp(deleted, 'delete', 0, 0), ONLY_ONE_STEP);
    assert.equal(applyStepOp('**入参**: a\n**预期**: b', 'insert', null, 0), null, '单接口用例不分步');

    const skeleton = applyStepOp('**步骤**:\n**预期**:', 'insert', null, 0) as string;
    assert.equal(skeleton, '**步骤**:\n1. （新步骤）\n**预期**:\n1. （预期结果）');
});

test('applyFieldEdit：行坐标改步骤/预期、整字段改前置、箭头形态分部位、锚点补回', () => {
    const row = applyFieldEdit(UI_RAW, { field: '测试步骤', stepIndex: 1, part: 'row' }, '查找新文案');
    assert.deepEqual(parseSteps(row).rows.map((r) => r.action), ['打开闪兑页', '查找新文案']);
    const expect = applyFieldEdit(UI_RAW, { field: '预期结果', stepIndex: 1, part: 'row' }, '找不到旧文案了');
    assert.ok(expect.includes('2. 找不到旧文案了 <!-- AS01 -->'), '剥掉展示的锚点在写盘时按行序补回');
    assert.equal(stripMarks('x <!-- AS01 -->'), 'x');

    const pre = applyFieldEdit(UI_RAW, { field: '前置条件' }, '已登录\n已有资产');
    assert.equal(pre.split('\n').slice(2, 5).join('|'), '**前置条件**:|已登录|已有资产');
    const added = applyFieldEdit('**类型**: 正向', { field: '用例状态' }, '✅ 通过');
    assert.equal(added, '**类型**: 正向\n**用例状态**: ✅ 通过');

    const arrowBody = '**步骤**:\n1. 登录 → 预期：200\n**预期**:\n总';
    assert.equal(applyFieldEdit(arrowBody, { field: '步骤', stepIndex: 0, part: 'expect' }, '201').split('\n')[1], '1. 登录 → 预期：201');
    assert.equal(applyFieldEdit(arrowBody, { field: '步骤', stepIndex: 0, part: 'action' }, '登出').split('\n')[1], '1. 登出 → 预期：200');
});

test('writeStatusLine：紧跟类型行、覆盖旧状态、短横形态、跳过围栏、清除', () => {
    const body = '**类型**: 正向\n**优先级**: P1\n```\n- 类型：示例\n```';
    const marked = writeStatusLine(body, { name: '通过', icon: '✅', color: '' });
    assert.equal(marked.split('\n')[1], '**用例状态**: ✅ 通过');
    const remarked = writeStatusLine(marked, { name: '不通过', icon: '❌', color: '' });
    assert.equal(remarked.split('\n').filter((l) => l.includes('用例状态')).length, 1);
    assert.equal(remarked.split('\n')[1], '**用例状态**: ❌ 不通过');
    assert.equal(writeStatusLine(remarked, null), body);
    const dash = writeStatusLine('- 类型：正向\n- 步骤：\n  1. a', { name: '挂起', icon: '⏸️', color: '' });
    assert.equal(dash.split('\n')[1], '- 用例状态：⏸️ 挂起');
    assert.equal(writeStatusLine('**优先级**: P1', { name: '存疑', icon: '❓', color: '' }), '**用例状态**: ❓ 存疑\n**优先级**: P1', '没有类型行落首行');
});

test('removeField 与 newCaseBody', () => {
    assert.equal(removeField('**优先级**: P1\n**类型**: 正向', '优先级'), '**类型**: 正向');
    assert.equal(removeField('**类型**: 正向', '优先级'), '**类型**: 正向');
    assert.equal(newCaseBody(['**类型**: 正向\n**步骤**:\n1. a', '**类型**: 异常\n**预期**:\n1. b']), '**类型**: \n**步骤**: \n**预期**: ');
    assert.equal(newCaseBody(['- 类型：正向']), '- 类型：');
    assert.equal(newCaseBody([]), '');
});

test('状态与优先级归一（与后端同规则）', () => {
    assert.equal(caseStatusName('✅ 通过'), '通过');
    assert.equal(caseStatusName('⏸️ 挂起'), '挂起');
    assert.equal(caseStatusName('通过（原判不通过）'), '');
    assert.equal(normalizePriority('P0（闪兑页首屏就靠它）'), 'P0');
    assert.equal(normalizePriority('p1 高'), 'P1');
    assert.equal(normalizePriority('PO'), 'P0');
    assert.equal(normalizePriority('Ｐ２'), 'P2');
    assert.equal(normalizePriority('高'), '');
    assert.equal(normalizePriority('P10'), '');
});

test('deriveMdCaseData：正文变化后刷新结构化字段', () => {
    const base = { title: 'T', precondition: '', test_object: 'UI', test_type: '', level: '', steps: [], custom_fields: {}, tags: ['x'] };
    const data = deriveMdCaseData(base, writeStatusLine(UI_RAW, { name: '通过', icon: '✅', color: '' }));
    assert.equal(data.level, 'P1');
    assert.equal(data.precondition, '已登录');
    assert.equal(data.test_type, '正常流程');
    assert.equal(data.steps.length, 2);
    assert.equal(data.steps[1].expected, '找不到旧文案 <!-- AS01 -->');
    assert.equal(data.custom_fields['用例状态'], '✅ 通过');
    assert.equal(data.custom_fields['用例编号'], 'TC_M01_001');
    assert.equal(data.custom_fields['覆盖维度'], '正常流程');
    assert.equal(data.test_object, 'UI');
});
