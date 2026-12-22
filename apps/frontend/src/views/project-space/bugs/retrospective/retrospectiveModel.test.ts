import assert from 'node:assert/strict';
import test from 'node:test';
import {
    RETROSPECTIVE_FIELDS,
    buildMissedTestPatch,
    formatRetrospectiveHintLines,
    getVisibleRetrospectiveFields,
    isRetrospectiveVisible,
    normalizeRetrospective,
} from './retrospectiveModel.js';

test('复盘区在灰度和生产阶段展示', () => {
    assert.equal(isRetrospectiveVisible({ discoveryPhase: 'prod' }), true);
    assert.equal(isRetrospectiveVisible({ discoveryPhase: 'canary' }), true);
    for (const phase of ['smoke', 'regress', 'test', 'staging', 'self', '']) {
        assert.equal(isRetrospectiveVisible({ discoveryPhase: phase }), false, phase);
    }
});

test('P0/P1 完整 11 项，非 P0/P1 精简 8 项（无 CR 人、发生过程、解决结果）', () => {
    assert.equal(RETROSPECTIVE_FIELDS.length, 11);
    const retro = { missedTest: false };
    for (const severity of ['blocker', 'critical'] as const) {
        assert.equal(getVisibleRetrospectiveFields({ discoveryPhase: 'prod', severity, retrospective: retro }).length, 11, severity);
    }
    for (const severity of ['major', 'minor', 'trivial'] as const) {
        const keys = getVisibleRetrospectiveFields({ discoveryPhase: 'prod', severity, retrospective: retro }).map((f) => f.key);
        assert.equal(keys.length, 8, severity);
        assert.ok(!keys.includes('codeReviewerIds') && !keys.includes('occurrence') && !keys.includes('resolutionReason'));
    }
});

test('「不属于漏测的原因」仅在漏测 = 否 时展示', () => {
    const keysWith = (missedTest: boolean | null | undefined) => getVisibleRetrospectiveFields({
        discoveryPhase: 'prod', severity: 'blocker', retrospective: { missedTest },
    }).map((f) => f.key);
    assert.ok(keysWith(false).includes('notMissedTestReason'));
    assert.ok(!keysWith(true).includes('notMissedTestReason'));
    assert.ok(!keysWith(null).includes('notMissedTestReason'));
    assert.ok(!keysWith(undefined).includes('notMissedTestReason'));
});

test('漏测改「是」或清空时同一请求里把原因清空', () => {
    assert.deepEqual(buildMissedTestPatch(true), { missedTest: true, notMissedTestReason: null });
    assert.deepEqual(buildMissedTestPatch(null), { missedTest: null, notMissedTestReason: null });
    assert.deepEqual(buildMissedTestPatch(false), { missedTest: false });
});

test('normalizeRetrospective 对缺省 / null / 脏数据都兜底成安全对象', () => {
    for (const bad of [undefined, null, 'x', 1, [1], { missedTest: 'yes', impactScope: 3, codeReviewerIds: 'u1' }]) {
        const out = normalizeRetrospective(bad);
        assert.equal(out.missedTest, null);
        assert.equal(out.impactScope, '');
        assert.deepEqual(out.codeReviewerIds, []);
    }
    const ok = normalizeRetrospective({ missedTest: false, impactScope: '<p>x</p>', codeReviewerIds: ['u1', '', 2] });
    assert.equal(ok.missedTest, false);
    assert.equal(ok.impactScope, '<p>x</p>');
    assert.deepEqual(ok.codeReviewerIds, ['u1']);
});

test('复盘提示按分号拆成 Figma 列表行，不改原文', () => {
    assert.deepEqual(
        formatRetrospectiveHintLines('未通知 QC 私改现网；复杂逻辑未同步测试；回归范围未覆盖改动'),
        ['未通知 QC 私改现网', '复杂逻辑未同步测试', '回归范围未覆盖改动'],
    );
});
