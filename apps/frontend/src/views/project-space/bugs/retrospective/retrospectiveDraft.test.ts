/**
 * @file src/views/project-space/bugs/retrospective/retrospectiveDraft.test.ts
 * @module bugs/retrospective
 * @description 复盘批量 PATCH 输出、清空语义、未改字段保留与字数边界。
 * @owner Steve-Tools-FE
 */
import assert from 'node:assert/strict';
import test from 'node:test';
import type { BugDetail } from '@/types/bug';
import { buildRetrospectiveSubmission, isRetrospectiveDraftOverLimit } from './retrospectiveDraft';

const bug = {
    note: '旧根因',
    resolution: { reason: 'fixed' },
    retrospective: { missedReport: true, missedTest: false, notMissedTestReason: 'legacy_6m', impactScope: '<p>旧范围</p>', codeReviewerIds: ['u1'] },
} as BugDetail;

test('根因、解决结果和多项复盘一次组装，保留 false 和清空语义', () => {
    assert.deepEqual(buildRetrospectiveSubmission(bug, {
        note: '  新根因  ', resolutionReason: '',
        retrospective: { missedReport: false, missedTest: true, notMissedTestReason: null, codeReviewerIds: [], solution: '<p>方案</p>' },
    }), {
        note: '新根因', resolutionReason: '',
        retrospective: { missedReport: false, missedTest: true, notMissedTestReason: null, codeReviewerIds: [], solution: '<p>方案</p>' },
    });
});

test('未改动或改回原值不发送冗余字段，不覆盖其他字段', () => {
    assert.deepEqual(buildRetrospectiveSubmission(bug, {}), {});
    assert.deepEqual(buildRetrospectiveSubmission(bug, { note: '  旧根因 ', resolutionReason: 'fixed', retrospective: { missedTest: false, codeReviewerIds: ['u1'] } }), {});
    assert.deepEqual(buildRetrospectiveSubmission(bug, { retrospective: { solution: '<p>方案</p>', impactScope: '<p>旧范围</p>' } }), { retrospective: { solution: '<p>方案</p>' } });
});

test('已有空值与清空后的空值等价，已填字段允许清空', () => {
    assert.deepEqual(buildRetrospectiveSubmission({ ...bug, retrospective: null }, { retrospective: { missedReport: null, impactScope: null, codeReviewerIds: [] } }), {});
    assert.deepEqual(buildRetrospectiveSubmission(bug, { note: '', retrospective: { impactScope: null } }), { note: '', retrospective: { impactScope: null } });
});

test('根因与各富文本提交时校验 2000 字边界，HTML 标签不计入字数', () => {
    assert.equal(isRetrospectiveDraftOverLimit({ note: '甲'.repeat(2000), retrospective: { improvement: `<p>${'乙'.repeat(2000)}</p>` } }), false);
    assert.equal(isRetrospectiveDraftOverLimit({ note: '甲'.repeat(2001) }), true);
    for (const key of ['impactScope', 'codeImages', 'occurrence', 'solution', 'improvement']) {
        assert.equal(isRetrospectiveDraftOverLimit({ retrospective: { [key]: `<p>${'乙'.repeat(2001)}</p>` } }), true);
    }
});
