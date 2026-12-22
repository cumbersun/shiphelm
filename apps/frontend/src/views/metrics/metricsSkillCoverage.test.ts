import assert from 'node:assert/strict';
import test from 'node:test';
import { coveragePercent, coverageDifference } from './metricsSkillCoverage.ts';
test('coverage counts tasks, success counts runs, and empty denominators stay unavailable', () => {
    assert.equal(coveragePercent(2,4), '50.0%');
    assert.equal(coveragePercent(1,3), '33.3%');
    assert.equal(coveragePercent(0,0), '暂无数据');
    assert.equal(coveragePercent(0,4), '0.0%');
});
test('month over month compares percentage points rather than relative growth', () => {
    assert.equal(coverageDifference(61,214,48,200), '+4.5pp');
    assert.equal(coverageDifference(0,0,48,200), '—');
    assert.equal(coverageDifference(1,2,3,4), '-25.0pp');
});
