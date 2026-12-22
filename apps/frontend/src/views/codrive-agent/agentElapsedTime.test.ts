import assert from 'node:assert/strict';
import test from 'node:test';
import {
    formatAgentElapsedTime,
    getAgentElapsedMs,
} from './agentElapsedTime';

test('formats sub-second, second and minute elapsed time', () => {
    assert.equal(formatAgentElapsedTime(0), '<1 秒');
    assert.equal(formatAgentElapsedTime(999), '<1 秒');
    assert.equal(formatAgentElapsedTime(12_900), '12 秒');
    assert.equal(formatAgentElapsedTime(68_900), '1 分 08 秒');
});

test('guards invalid elapsed time values', () => {
    assert.equal(formatAgentElapsedTime(-1), '<1 秒');
    assert.equal(formatAgentElapsedTime(Number.NaN), '<1 秒');
});

test('uses current time while running and the terminal time after completion', () => {
    const startedAt = '2026-07-21T00:00:00.000Z';

    assert.equal(
        getAgentElapsedMs(startedAt, null, Date.parse('2026-07-21T00:00:08.000Z')),
        8_000,
    );
    assert.equal(
        getAgentElapsedMs(
            startedAt,
            '2026-07-21T00:00:18.000Z',
            Date.parse('2026-07-21T00:01:00.000Z'),
        ),
        18_000,
    );
});
