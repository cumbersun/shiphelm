import assert from 'node:assert/strict';
import test from 'node:test';
import {
    AGENT_RUN_TIMEOUT_MS,
    DEFAULT_AGENT_RUN_TIMEOUT_MS,
    formatAgentRunRemainingTime,
    getAgentRunDeadlineState,
    resolveAgentRunTimeoutMs,
} from './agentRunTimeout';

const startedAt = '2026-07-30T00:00:00.000Z';
const startedAtMs = Date.parse(startedAt);

test('uses the code default when timeout env is absent or invalid', () => {
    assert.equal(resolveAgentRunTimeoutMs(undefined), DEFAULT_AGENT_RUN_TIMEOUT_MS);
    assert.equal(resolveAgentRunTimeoutMs(''), DEFAULT_AGENT_RUN_TIMEOUT_MS);
    assert.equal(resolveAgentRunTimeoutMs('invalid'), DEFAULT_AGENT_RUN_TIMEOUT_MS);
    assert.equal(resolveAgentRunTimeoutMs('0'), DEFAULT_AGENT_RUN_TIMEOUT_MS);
});

test('uses a valid env timeout while preserving the 120 second maximum', () => {
    assert.equal(resolveAgentRunTimeoutMs('90'), 90_000);
    assert.equal(resolveAgentRunTimeoutMs('150'), 120_000);
});

test('warns only during the final 30 seconds of the 120 second deadline', () => {
    assert.equal(
        getAgentRunDeadlineState(startedAt, startedAtMs + 89_999)?.warning,
        false,
    );
    assert.deepEqual(
        getAgentRunDeadlineState(startedAt, startedAtMs + 90_000),
        {
            elapsedMs: 90_000,
            remainingMs: 30_000,
            warning: true,
            expired: false,
        },
    );
});

test('expires at exactly 120 seconds and never returns a negative remainder', () => {
    assert.equal(AGENT_RUN_TIMEOUT_MS, 120_000);
    assert.deepEqual(
        getAgentRunDeadlineState(startedAt, startedAtMs + 120_000),
        {
            elapsedMs: 120_000,
            remainingMs: 0,
            warning: false,
            expired: true,
        },
    );
});

test('formats the remaining countdown with upward second rounding', () => {
    assert.equal(formatAgentRunRemainingTime(30_000), '30 秒');
    assert.equal(formatAgentRunRemainingTime(1_001), '2 秒');
    assert.equal(formatAgentRunRemainingTime(60_001), '1 分 01 秒');
    assert.equal(formatAgentRunRemainingTime(0), '0 秒');
});
