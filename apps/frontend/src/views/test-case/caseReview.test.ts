import assert from 'node:assert/strict';
import test from 'node:test';
import type { CaseGraphCase, CaseReviewScopeItem } from '../../api/testCase.js';
import { applyCloseDecisionPreset, buildCloseDecisionRows, buildCloseDecisions, dateInputValue, filterScopeItemsByMark, isDueDateBeforeToday, nextUnmarkedCaseId, reviewRequiresParticipants } from './caseReview.js';

function scopeItem(caseId: string, overrides: Partial<CaseReviewScopeItem> = {}): CaseReviewScopeItem {
    return {
        case_id: caseId,
        anchored_case_version: 1,
        anchored_content_hash: 'h',
        deprecated_flag: false,
        current_hash_matches: true,
        mark_state: 'NONE',
        blocking: false,
        ...overrides,
    };
}

function caseOf(id: string, lifecycle: CaseGraphCase['lifecycle']): CaseGraphCase {
    return {
        id,
        display_no: 1,
        data: { title: id, precondition: '', test_object: '', test_type: '', level: '', steps: [], custom_fields: {}, tags: [] },
        lifecycle,
        review_state: 'NONE',
        effective_review_state: 'NONE',
        case_version: 1,
        content_hash: 'h',
        sort_key: 'a',
    };
}

test('close decision defaults: valid PASS → PASS; stale PASS / no PASS → KEEP; DRAFT/deprecated excluded', () => {
    const casesById = new Map<string, CaseGraphCase>([
        ['a', caseOf('a', 'ACTIVE')],
        ['b', caseOf('b', 'ACTIVE')],
        ['c', caseOf('c', 'ACTIVE')],
        ['d', caseOf('d', 'DRAFT')],
        ['e', caseOf('e', 'DEPRECATED')],
    ]);
    const rows = buildCloseDecisionRows([
        scopeItem('a', { mark_state: 'PASS' }),
        scopeItem('b', { mark_state: 'PASS', current_hash_matches: false }),
        scopeItem('c', { mark_state: 'NEED_FIX' }),
        scopeItem('d'),
        scopeItem('e', { deprecated_flag: true }),
        scopeItem('ghost'),
    ], casesById);

    const byId = new Map(rows.map((row) => [row.caseId, row]));
    assert.equal(byId.get('a')?.defaultDecision, 'PASS');
    assert.equal(byId.get('b')?.defaultDecision, 'KEEP', '已变更的 PASS 失效，默认 KEEP');
    assert.equal(byId.get('c')?.defaultDecision, 'KEEP');
    assert.equal(byId.get('d')?.excluded, true, 'DRAFT 单列');
    assert.equal(byId.get('e')?.excluded, true, '废弃单列');
    assert.equal(byId.get('ghost')?.excluded, false, '图上找不到时按锚定快照参与裁决');

    const decisions = buildCloseDecisions(rows);
    assert.deepEqual(Object.keys(decisions).sort(), ['a', 'b', 'c', 'ghost']);
    assert.equal(decisions.a, 'PASS');
    assert.equal(decisions.c, 'KEEP');
});

test('reviewRequiresParticipants: REQUIRED_ALL needs at least one; OWNER_DECIDE optional (TC_M07_002, §5.4)', () => {
    assert.equal(reviewRequiresParticipants('REQUIRED_ALL'), true);
    assert.equal(reviewRequiresParticipants('OWNER_DECIDE'), false);
});

test('截止日期：早于今天拦截，今天与之后放行，空值不校验', () => {
    const now = new Date(2026, 10, 16, 9, 30); // 本地 2026-11-16
    assert.equal(dateInputValue(now), '2026-11-16');
    assert.equal(isDueDateBeforeToday('2026-11-15', now), true);
    assert.equal(isDueDateBeforeToday('2026-11-16', now), false, '选今天可以发起');
    assert.equal(isDueDateBeforeToday('2026-11-17', now), false);
    assert.equal(isDueDateBeforeToday('', now), false);
    assert.equal(isDueDateBeforeToday('2025-12-31', now), true);
});

test('评审范围按标记筛选：全部不过滤，其余只留对应标记', () => {
    const items = [scopeItem('a', { mark_state: 'PASS' }), scopeItem('b', { mark_state: 'NEED_FIX' }), scopeItem('c', { mark_state: 'QUESTION' }), scopeItem('d')];
    assert.equal(filterScopeItemsByMark(items, 'ALL').length, 4);
    assert.deepEqual(filterScopeItemsByMark(items, 'NEED_FIX').map((item) => item.case_id), ['b']);
    assert.deepEqual(filterScopeItemsByMark(items, 'QUESTION').map((item) => item.case_id), ['c']);
    assert.deepEqual(filterScopeItemsByMark(items, 'NONE').map((item) => item.case_id), ['d']);
});

test('收尾快捷裁决：未标记的全部通过 / 全部通过 / 全部保留，单列行不动', () => {
    const rows = [
        { caseId: 'a', decision: 'PASS' as const, defaultDecision: 'PASS' as const, excluded: false, markState: 'PASS' as const, hashMatches: true },
        { caseId: 'b', decision: 'KEEP' as const, defaultDecision: 'KEEP' as const, excluded: false, markState: 'NONE' as const, hashMatches: true },
        { caseId: 'c', decision: 'KEEP' as const, defaultDecision: 'KEEP' as const, excluded: false, markState: 'NEED_FIX' as const, hashMatches: true },
        { caseId: 'd', decision: 'KEEP' as const, defaultDecision: 'KEEP' as const, excluded: true, markState: 'NONE' as const, hashMatches: true },
    ];
    assert.deepEqual(applyCloseDecisionPreset(rows, 'PASS_UNMARKED').map((row) => row.decision), ['PASS', 'PASS', 'KEEP', 'KEEP'], '只把未标记的改成通过');
    assert.deepEqual(applyCloseDecisionPreset(rows, 'PASS_ALL').map((row) => row.decision), ['PASS', 'PASS', 'PASS', 'KEEP'], '单列的草稿 / 废弃不参与');
    assert.deepEqual(applyCloseDecisionPreset(rows, 'KEEP_ALL').map((row) => row.decision), ['KEEP', 'KEEP', 'KEEP', 'KEEP']);
});

test('打完自动跳下一条未标记：按顺序、回绕、排除刚标的那条，全标完返回 undefined', () => {
    const items = [scopeItem('a'), scopeItem('b', { mark_state: 'PASS' }), scopeItem('c'), scopeItem('d')];
    assert.equal(nextUnmarkedCaseId(items, 'a'), 'c', '跳过已标的 b');
    assert.equal(nextUnmarkedCaseId(items, 'd'), 'a', '末尾回绕到开头（a 刷新前仍是未标记）');
    assert.equal(nextUnmarkedCaseId(items, 'c', 'c'), 'd');
    assert.equal(nextUnmarkedCaseId(items, 'nope'), 'a', '当前条不在列表里从头找');
    assert.equal(nextUnmarkedCaseId([scopeItem('only')], 'only'), undefined, '只剩刚标的这条');
    assert.equal(nextUnmarkedCaseId([], 'a'), undefined);
});
