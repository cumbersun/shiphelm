import assert from 'node:assert/strict';
import test from 'node:test';
import {
    localizeAgentBugActionText,
    localizeAgentBugSubtitle,
} from './agentBugDisplay';

test('localizes legacy Bug action result values with Codrive platform labels', () => {
    const text =
        '已将缺陷「BUG-40 - major client bug」的严重程度从 major 调整为 minor。';

    assert.equal(
        localizeAgentBugActionText(text),
        '已将缺陷「BUG-40 - major client bug」的严重程度从 主要 P2 调整为 次要 P3。',
    );
});

test('localizes legacy Bug action status values with Codrive platform labels', () => {
    assert.equal(
        localizeAgentBugActionText(
            '已更新缺陷「BUG-40 - 登录失败」：状态从 handling 调整为 closed。',
        ),
        '已更新缺陷「BUG-40 - 登录失败」：状态从 处理中 调整为 已关闭。',
    );
});

test('localizes legacy Bug entity metadata with Codrive platform labels', () => {
    assert.equal(
        localizeAgentBugSubtitle('BUG-851 · critical · handling'),
        'BUG-851 · 严重 P1 · 处理中',
    );
});
