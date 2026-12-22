import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const panelRaw = readFileSync(new URL('../../components/activity/ActivityTimelinePanel.tsx', import.meta.url), 'utf8');

/**
 * 只审**可执行代码**：注释里为了解释这次修复，必然会提到被禁用的函数名，
 * 直接对全文做正则会把说明文字也判成违规（首次写这条守卫时就踩了）。
 */
function stripComments(source: string): string {
    return source
        .replace(/\/\*[\s\S]*?\*\//g, '')
        .replace(/(^|[^:])\/\/.*$/gm, '$1');
}

const panelSource = stripComments(panelRaw);
const overlaySource = readFileSync(new URL('./LimenAgentOverlay.tsx', import.meta.url), 'utf8');

// ---- F26 守卫：动态区不得触碰悬浮窗的会话状态 ----
// 这是 2026-09-01 那次事故的直接成因——动态区为了拿到干净上下文，清掉了两个入口
// **共用**的 limenSessionStore.threadId，于是用户在悬浮窗聊着天，点开任意详情页
// （含 AI 回执里的实体链接）聊天记录就整个消失。修法是各入口各自持有会话身份，
// 靠口头约定守不住，这里用源码守卫钉死。

test('动态区不得引用共享会话状态或跨入口清空函数（F26 事故直接成因）', () => {
    assert.doesNotMatch(
        panelSource,
        /clearLimenConversation\s*\(/,
        'clearLimenConversation 写的是悬浮窗共用的 store，动态区调它会清掉别人的会话',
    );
    assert.doesNotMatch(
        panelSource,
        /limenSessionStore/,
        '动态区必须只用自己 Provider 上的会话身份，不得直接读写共享 store',
    );
});

test('动态区跑在自己的入口 Provider 下，并用 resetThread 重开本入口会话', () => {
    assert.match(
        panelSource,
        /<LimenThreadStreamProvider\s+entry=\{LIMEN_ENTRY_ACTIVITY\}>/,
        '动态区子树必须包在 entry="activity" 的 Provider 里，才能与悬浮窗隔离',
    );
    assert.match(
        panelSource,
        /resetThread/,
        '换实体时应重置本入口会话（保留“每个实体一条新会话”的干净上下文语义）',
    );
    assert.match(
        panelSource,
        /prev === activityEntityKey/,
        '同实体刷新不得无条件 resetThread，否则接不回未完成的 @Abee',
    );
});

test('动态区同实体刷新会读写 resume 快照并 adoptThreadId', () => {
    assert.match(panelSource, /writeActivityAbeeResume/);
    assert.match(panelSource, /readActivityAbeeResume/);
    assert.match(panelSource, /clearActivityAbeeResume/);
    assert.match(panelSource, /adoptActivityThreadId\(snapshot\.threadId\)/);
    assert.match(panelSource, /sawLoading:\s*false/);
    assert.match(panelSource, /shouldDeferActivityAbeeFinalize/);
});

test('悬浮窗的「清空当前对话」仍复用 clearLimenConversation（用户主动行为，正确）', () => {
    assert.match(overlaySource, /clearLimenConversation/);
    assert.match(
        overlaySource,
        /const startNewChat = useCallback\(\(\) => \{\s*if \(isLoading\) return;\s*clearLimenConversation\(\);/,
    );
});
