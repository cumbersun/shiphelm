import assert from 'node:assert/strict';
import test from 'node:test';
import {
    AGENT_CHAT_GUTTER_CLASS,
    AGENT_CHIP_BAR_CLASS,
    AGENT_MESSAGE_LIST_CLASS,
    LIMEN_AGENT_MESSAGE_LIST_CLASS,
} from './agentChatChrome';

test('keeps 12px message gutters and uses the 16px by 12px Chip-bar inset with a subtle top separator', () => {
    assert.equal(AGENT_CHAT_GUTTER_CLASS, 'px-3');
    assert.match(AGENT_MESSAGE_LIST_CLASS, /px-3/);
    assert.match(AGENT_CHIP_BAR_CLASS, /px-4/);
    assert.match(AGENT_CHIP_BAR_CLASS, /pb-2/);
    assert.match(AGENT_CHIP_BAR_CLASS, /pt-3/);
    assert.doesNotMatch(AGENT_CHIP_BAR_CLASS, /pb-1/);
    assert.doesNotMatch(AGENT_CHIP_BAR_CLASS, /pt-2/);
    assert.doesNotMatch(AGENT_CHIP_BAR_CLASS, /px-3/);
    assert.match(AGENT_CHIP_BAR_CLASS, /border-t/);
    assert.match(
        AGENT_CHIP_BAR_CLASS,
        /border-\[var\(--color-line-border-subtle,var\(--app-border\)\)\]/,
    );
});

test('gives the Limen message list the V5 16px horizontal and zero vertical inset', () => {
    assert.match(LIMEN_AGENT_MESSAGE_LIST_CLASS, /my-4/);
    assert.match(LIMEN_AGENT_MESSAGE_LIST_CLASS, /px-4/);
    assert.match(LIMEN_AGENT_MESSAGE_LIST_CLASS, /py-0/);
    assert.doesNotMatch(LIMEN_AGENT_MESSAGE_LIST_CLASS, /px-3/);
    assert.doesNotMatch(LIMEN_AGENT_MESSAGE_LIST_CLASS, /py-3/);
});
