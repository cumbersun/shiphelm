import assert from 'node:assert/strict';
import test from 'node:test';
import type { CaseGraphCase, CaseGraphGroup } from '../../api/testCase.js';
import { collectCaseFilterOptions, collectSubtreeGroupIds, emptyCaseFilters, filterCaseIds, NONE_FILTER_VALUE } from './caseFilters.js';

function makeCase(id: string, overrides: Partial<CaseGraphCase> & { level?: string; type?: string; status?: string } = {}): CaseGraphCase {
    const { level = '', type = '', status, ...rest } = overrides;
    return {
        id,
        group_id: 'g1',
        display_no: 1,
        data: { title: id, precondition: '', test_object: '', test_type: type, level, steps: [], custom_fields: status ? { 用例状态: status } : {}, tags: [] },
        lifecycle: 'ACTIVE',
        review_state: '',
        effective_review_state: '',
        case_version: 1,
        content_hash: '',
        sort_key: id,
        ...rest,
    };
}

const groups: CaseGraphGroup[] = [
    { id: 'g1', name: 'M01', sort_key: '1' },
    { id: 'g1-1', name: '子', parent_id: 'g1', sort_key: '1' },
    { id: 'g2', name: 'M02', sort_key: '2' },
];
const cases = [
    makeCase('a', { level: 'P0（核心）', type: '正向', status: '✅ 通过', updated_at: '2026-11-02T10:00:00+08:00' }),
    makeCase('b', { level: 'P2', type: '异常', group_id: 'g1-1', updated_at: '2026-11-01T10:00:00+08:00' }),
    makeCase('c', { level: '高', group_id: 'g2', status: '❌ 不通过' }),
    makeCase('tmp', { display_no: 0, lifecycle: 'DRAFT', group_id: 'g2' }),
];

test('无条件全放行；模块筛选含子孙；临时用例始终放行', () => {
    assert.equal(filterCaseIds(cases, groups, emptyCaseFilters()), null);
    assert.deepEqual([...collectSubtreeGroupIds(groups, 'g1')].sort(), ['g1', 'g1-1']);
    const f = emptyCaseFilters();
    f.module.add('g1');
    assert.deepEqual([...filterCaseIds(cases, groups, f) ?? []].sort(), ['a', 'b', 'tmp']);
});

test('重要性 / 类型 / 状态 / 日期 按档筛，未标走 __none__', () => {
    const prio = emptyCaseFilters();
    prio.prio.add('P0');
    assert.deepEqual([...filterCaseIds(cases, groups, prio) ?? []], ['a', 'tmp']);
    prio.prio.add(NONE_FILTER_VALUE);
    assert.deepEqual([...filterCaseIds(cases, groups, prio) ?? []], ['a', 'c', 'tmp']);
    const status = emptyCaseFilters();
    status.status.add('不通过');
    assert.deepEqual([...filterCaseIds(cases, groups, status) ?? []], ['c', 'tmp']);
    const type = emptyCaseFilters();
    type.type.add('异常');
    assert.deepEqual([...filterCaseIds(cases, groups, type) ?? []], ['b', 'tmp']);
    const date = emptyCaseFilters();
    date.date = '2026-11-02';
    assert.deepEqual([...filterCaseIds(cases, groups, date) ?? []], ['a', 'tmp']);
});

test('各档计数：四档常驻、未标按需、状态只列出现过的、日期倒序', () => {
    const options = collectCaseFilterOptions(cases);
    assert.deepEqual(options.prio.map((o) => [o.value, o.count]), [['P0', 1], ['P1', 0], ['P2', 1], ['P3', 0], [NONE_FILTER_VALUE, 2]]);
    assert.deepEqual(options.status.map((o) => [o.value, o.count]), [['通过', 1], ['不通过', 1], [NONE_FILTER_VALUE, 2]]);
    assert.deepEqual(options.type.map((o) => o.value), ['异常', '正向', NONE_FILTER_VALUE]);
    assert.deepEqual(options.date.map((o) => o.value), ['2026-11-02', '2026-11-01']);
});
