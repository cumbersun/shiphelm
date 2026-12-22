import assert from 'node:assert/strict';
import test from 'node:test';
import {
    isAgentMessageListNearBottom,
    restoreAgentScrollTopAfterPrepend,
} from './agentMessageAutoScroll';

test('message list is pinned when it is within the bottom threshold', () => {
    assert.equal(isAgentMessageListNearBottom({
        scrollHeight: 1000,
        clientHeight: 400,
        scrollTop: 560,
    }), true);
});

test('message list is not pinned after the user scrolls up', () => {
    assert.equal(isAgentMessageListNearBottom({
        scrollHeight: 1000,
        clientHeight: 400,
        scrollTop: 420,
    }), false);
});

test('message list with no overflow stays pinned to the bottom', () => {
    assert.equal(isAgentMessageListNearBottom({
        scrollHeight: 320,
        clientHeight: 400,
        scrollTop: 0,
    }), true);
});

test('restores the same visible message after older content is prepended', () => {
    assert.equal(
        restoreAgentScrollTopAfterPrepend({
            previousScrollHeight: 1000,
            previousScrollTop: 120,
            nextScrollHeight: 1480,
        }),
        600,
    );
});
