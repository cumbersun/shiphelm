import assert from 'node:assert/strict';
import test from 'node:test';
import { getAgentTaskRateBreakdown } from './metricsRates.ts';

test('splits agent task rates by finished and total denominators', () => {
    const rates = getAgentTaskRateBreakdown({
        total: 20,
        success: 9,
        failed: 3,
        cancelled: 4,
        running: 2,
        pending: 2,
        other: 0,
        finished: 16,
        successRate: 0.45,
        successRateFinished: 0.5625,
    });

    assert.equal(rates.executionSuccessRate, 9 / 16);
    assert.equal(rates.failureRate, 3 / 16);
    assert.equal(rates.cancellationRate, 4 / 20);
});

test('falls back to zero rates when denominators are empty', () => {
    const rates = getAgentTaskRateBreakdown({
        total: 0,
        success: 0,
        failed: 0,
        cancelled: 0,
        running: 0,
        pending: 0,
        other: 0,
        finished: 0,
        successRate: 0,
        successRateFinished: 0,
    });

    assert.equal(rates.executionSuccessRate, 0);
    assert.equal(rates.failureRate, 0);
    assert.equal(rates.cancellationRate, 0);
});
