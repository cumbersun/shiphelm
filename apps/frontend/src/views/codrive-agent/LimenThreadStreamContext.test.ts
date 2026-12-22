import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { it as test } from 'vitest';

import { threadBelongsToEntry } from './LimenThreadStreamContext';

function readSource(relativePath: string): string {
    return readFileSync(resolve('src/views/codrive-agent', relativePath), 'utf8');
}

const source = readSource('./LimenThreadStreamContext.tsx');

test('calls useLimenThreadStream exactly once, shared via dual api/live contexts', () => {
    const calls = source.match(/useLimenThreadStream\(/g) ?? [];
    assert.equal(calls.length, 1, 'useLimenThreadStream must be called exactly once in the whole app');
    assert.match(source, /const stream = useLimenThreadStream\(/);
    assert.match(source, /LimenThreadStreamApiContext\.Provider/);
    assert.match(source, /LimenThreadStreamLiveContext\.Provider/);
});

test('useSharedLimenThreadStream throws outside the provider instead of silently returning undefined', () => {
    assert.match(source, /export function useSharedLimenThreadStream/);
    assert.match(source, /if \(!stream\) \{\s*throw new Error\(/);
});

test('useOptionalSharedLimenThreadStream returns merged context without throwing', () => {
    assert.match(source, /export function useOptionalSharedLimenThreadStream/);
    assert.match(source, /return useMergedLimenThreadStream\(api, live\);/);
});

test('optional api/live hooks isolate high-frequency stream updates', () => {
    assert.match(source, /export function useOptionalSharedLimenThreadStreamApi/);
    assert.match(source, /export function useOptionalSharedLimenThreadStreamLive/);
    assert.match(source, /return useContext\(LimenThreadStreamApiContext\);/);
    assert.match(source, /return useContext\(LimenThreadStreamLiveContext\);/);
});

test('only connects when visible and entry-enabled', () => {
    assert.match(
        source,
        /const featureEnabled = visible && entryEnabled;/,
    );
    // 助手隔离 hotfix：拿到 Nacos 下发的助手 id（或拉取失败已定案）之前不建连接。
    assert.match(source, /const shouldConnect = featureEnabled && abeeConfigSettled;/);
    assert.match(source, /threadId: shouldConnect && !reattachDetached \? threadId : null/);
    assert.match(source, /onThreadCreated: shouldConnect \? setThreadId : undefined/);
});

test('stream desync recovery detaches threadId for one beat and reattaches automatically', () => {
    assert.match(source, /const \[reattachDetached, setReattachDetached\] = useState\(false\);/);
    assert.match(source, /onStreamDesynced: requestStreamReattach/);
    assert.match(source, /setReattachDetached\(false\)/);
    assert.match(source, /window\.clearTimeout\(timer\)/);
});

test('auto-resumes the most recently updated thread when threadId is still unset', () => {
    // F26：列表查询只对恢复型入口开启（一次性入口不接回历史，白打请求）。
    assert.match(
        source,
        /useLimenThreads\(\s*\{ assistantId, createSource: getLimenCreateSource\(entry\), legacyAssistantIds \},\s*(?:\/\/[^\n]*\n\s*)*shouldConnect && resumable && overlayOpen,\s*\)/,
    );
    assert.match(source, /if \(!resumable\) return;/);
    assert.match(
        source,
        /if \(!shouldConnect \|\| resumeAttempted \|\| threadId \|\| !recentThreadsLoaded\) \{\s*return;\s*\}/,
    );
    assert.match(source, /if \(list\.length === 0\) \{\s*markResumeAttempted\(\);\s*return;\s*\}/);
    // F26b：先按入口筛（mine），再取最新一条。
    assert.match(
        source,
        /const mostRecent = \[\.\.\.mine\]\.sort\(\s*\(a, b\) => Date\.parse\(b\.updated_at\) - Date\.parse\(a\.updated_at\),\s*\)\[0\];/,
    );
    assert.match(source, /setThreadId\(mostRecent\.thread_id\);/);
});

// ---- F26：入口隔离——一次性入口（动态区等）的会话身份只活在自己的 Provider 里， ----
// ---- 绝不写共享 store；恢复型入口（悬浮窗）行为保持不变。 ----

test('每个入口各自持有会话身份，一次性入口不写共享 store', () => {
    assert.match(source, /export function LimenThreadStreamProvider\(\{\s*children,\s*entry = LIMEN_ENTRY_FLOATING,/);
    assert.match(source, /const resumable = isResumableEntry\(entry\);/);
    assert.match(source, /const \[localThreadId, setLocalThreadId\] = useState<string \| null>\(null\);/);
    assert.match(source, /const threadId = resumable \? storeThreadId : localThreadId;/);
    assert.match(source, /const setThreadId = resumable \? storeSetThreadId : setLocalThreadId;/);
});

test('对外暴露 resetThread，各入口只能重置自己的会话', () => {
    assert.match(source, /resetThread: \(\) => void;/);
    assert.match(source, /const resetThread = useCallback\(\(\) => \{\s*setThreadId\(null\);\s*\}, \[setThreadId\]\);/);
    assert.match(source, /threadId,\s*resetThread,\s*adoptThreadId/);
    assert.match(source, /assistantId,\s*legacyAssistantIds/);
});

test('对外暴露 threadId 与 adoptThreadId，供动态区同实体刷新接回', () => {
    assert.match(source, /threadId: string \| null;/);
    assert.match(source, /adoptThreadId: \(nextThreadId: string\) => void;/);
    assert.match(source, /const adoptThreadId = useCallback\(\(nextThreadId: string\) => \{/);
    assert.match(source, /setThreadId\(trimmed\);/);
});

// ---- F26b：恢复必须按入口筛，否则动态区刚 @ 过就会被悬浮窗接走（S1 上线后实测到的回归）----

test('threadBelongsToEntry: 打了标的按标匹配，没打标的一律算悬浮窗（向后兼容）', () => {
    assert.equal(threadBelongsToEntry({ metadata: { entry: 'floating' } } as never, 'floating'), true);
    assert.equal(threadBelongsToEntry({ metadata: { entry: 'activity' } } as never, 'floating'), false);
    assert.equal(threadBelongsToEntry({ metadata: { entry: 'floating' } } as never, 'activity'), false);
    assert.equal(threadBelongsToEntry({ metadata: { entry: 'activity' } } as never, 'activity'), true);
    // 未来新入口无需改这个函数
    assert.equal(threadBelongsToEntry({ metadata: { entry: 'workbench' } } as never, 'workbench'), true);
    // 兼容：F26b 之前建的会话没有 entry 标，那时只有悬浮窗会建会话
    assert.equal(threadBelongsToEntry({ metadata: { source: 'abee' } } as never, 'floating'), true);
    assert.equal(threadBelongsToEntry({ metadata: {} } as never, 'activity'), false);
    assert.equal(threadBelongsToEntry({ metadata: undefined } as never, 'floating'), true);
    assert.equal(threadBelongsToEntry({ metadata: { entry: '   ' } } as never, 'floating'), true);
});

test('恢复逻辑先按入口筛，再取最新一条（源码守卫）', () => {
    assert.match(source, /const mine = list\.filter\(\(t\) => threadBelongsToEntry\(t, entry\)\)/);
    assert.match(source, /const mostRecent = \[\.\.\.mine\]\.sort\(/);
    assert.doesNotMatch(source, /const mostRecent = \[\.\.\.list\]\.sort\(/);
});

test('建会话时把入口写进 metadata，否则恢复端无从筛起', () => {
    const hookSource = readSource('../../hooks/useLimenThreadStream.ts');
    assert.match(hookSource, /const metadata = \{ source: 'abee', entry, create_source: getLimenCreateSource\(entry\) \};/);
    assert.match(source, /entry,\s*\n\s*onThreadCreated:/);
});

// ── hotfix/20260904-abee-assistant-isolation：两层隔离的源码守卫 ──────────────────────

test('助手隔离：建会话时 create_source 与 entry 一起打标，PATCH 走限次重试且最终失败可观测', () => {
    const hookSource = readSource('../../hooks/useLimenThreadStream.ts');
    assert.match(hookSource, /tagThreadMetadataWithRetry\(\(\) => client\.threads\.update\(newThreadId, \{ metadata \}\)\)/);
    assert.match(hookSource, /console\.error\(\s*'\[useLimenThreadStream\] thread metadata tagging failed/);
    assert.doesNotMatch(hookSource, /服务端的 metadata 过滤在本代理链路上实测不生效/, '误导注释必须修掉');
});

test('助手隔离：历史列表面板按入口 + 助手在服务端过滤，Overlay 把自己的入口传进去', () => {
    const panelSource = readSource('./LimenThreadListPanel.tsx');
    assert.match(
        panelSource,
        /useLimenThreads\(\{\s*assistantId,\s*createSource: getLimenCreateSource\(entry\),\s*legacyAssistantIds,\s*\}\)/,
    );
    assert.match(panelSource, /entry: LimenEntry;/);
    assert.match(panelSource, /assistantId: string;/);
    const overlaySource = readSource('./LimenAgentOverlay.tsx');
    assert.match(overlaySource, /<LimenThreadListPanel\s*\n\s*entry=\{entry\}\s*\n\s*assistantId=\{assistantId\}/);
});

test('助手隔离：助手 id 由 Nacos 经 /api/abee/config 运行时下发，构建参数彻底移除', () => {
    assert.match(source, /queryKey: ABEE_CONFIG_QUERY_KEY,\s*queryFn: fetchAbeeConfig,/);
    assert.match(source, /const abeeConfigSettled = abeeConfigQuery\.isSuccess \|\| abeeConfigQuery\.isError;/);
    assert.match(source, /const assistantId = normalizeAbeeAssistantId\(abeeConfigQuery\.data\);/);
    // 传给流 hook 与 api 上下文，各消费点不再各自读配置
    assert.match(source, /threadId: shouldConnect && !reattachDetached \? threadId : null,\s*assistantId,/);
    // 两种上下文结构都认：master 是 apiValue 多行对象，test 上还是单个 value 一行对象。
    assert.match(source, /entry,\s*assistantId,\s*legacyAssistantIds,\s*threadId,\s*resetThread,\s*adoptThreadId\b/);
    const featureFlagSource = readSource('./featureFlag.ts');
    assert.doesNotMatch(featureFlagSource, /export function getLimenAssistantId/);
    assert.doesNotMatch(featureFlagSource, /import\.meta\.env\.VITE_CODRIVE_AGENT_LIMEN_ASSISTANT_ID/);
    const hookSource = readSource('../../hooks/useLimenThreadStream.ts');
    assert.doesNotMatch(hookSource, /getLimenAssistantId/);
    const dockerfile = readSource('../../../Dockerfile');
    assert.doesNotMatch(dockerfile, /^(ARG|ENV) VITE_CODRIVE_AGENT_LIMEN_ASSISTANT_ID/m);
});

test('助手隔离：恢复端不再无条件拉全量列表', () => {
    assert.doesNotMatch(source, /useLimenThreads\(\s*undefined/);
    assert.doesNotMatch(source, /useLimenThreads\(\)/);
});
