import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import type { Message, Run } from '@langchain/langgraph-sdk';
import {
    classifyRunStatus,
    computeStreamActivitySignal,
    decideRetryAction,
    decideStallRecovery,
    isDeadRunNotFound,
    isStreamStalled,
    LIMEN_RESUMABLE_SUBMIT_OPTIONS,
    MAX_AUTO_RETRY_ON_DEAD_RUN,
    MAX_SILENT_ACTIVE_PROBES,
    toLimenGuidanceEvent,
    pickLatestRun,
    resolveExposedIsLoading,
    resolveLimenStopPresentation,
    shouldAutoRetryDeadRun,
    STREAM_STALL_TIMEOUT_MS,
    tagThreadMetadataWithRetry,
    THREAD_TAG_MAX_ATTEMPTS,
    THREAD_TAG_RETRY_DELAYS_MS,
} from './useLimenThreadStream';

test('restored server cancellation is stopped; a new reply clears the hint and real failures remain errors', () => {
    for (const error of ['CANCELLED', new Error('CANCELLED')]) {
        assert.deepEqual(resolveLimenStopPresentation({ error, justStopped: false, isLoading: false }), { error: undefined, justStopped: true });
        assert.deepEqual(resolveLimenStopPresentation({ error, justStopped: false, isLoading: true }), { error: undefined, justStopped: false });
    }
    assert.deepEqual(resolveLimenStopPresentation({ error: undefined, justStopped: true, isLoading: false }), { error: undefined, justStopped: true });
    for (const error of ['FAILED', 'INTERRUPTED', 'THREAD_RECOVERY_REQUIRED', new Error('EXECUTION_FAILED'), { status: 429 }, new Error('request CANCELLED unexpectedly')]) {
        assert.deepEqual(resolveLimenStopPresentation({ error, justStopped: false, isLoading: false }), { error, justStopped: false });
    }
});

// ---- isDeadRunNotFound：只认真实 HTTP 404，不误伤其它错误形状 ----

test('isDeadRunNotFound only matches an object with status === 404', () => {
    assert.equal(isDeadRunNotFound({ status: 404 }), true);
    assert.equal(isDeadRunNotFound({ status: 500 }), false);
    assert.equal(isDeadRunNotFound(new Error('boom')), false);
    assert.equal(isDeadRunNotFound('plain string error'), false);
    assert.equal(isDeadRunNotFound(null), false);
    assert.equal(isDeadRunNotFound(undefined), false);
});

// ---- T55.7：限次自动重试的边界值——这是整个改动里唯一有"万一写错就可能死循环"风险的 ----
// ---- 判定逻辑，必须逐个边界钉死：不是 dead-run 不重试、没有 pending 消息不重试、 ----
// ---- 达到上限后不再重试（哪怕还是同一种 404）。 ----

test('shouldAutoRetryDeadRun requires a dead-run 404, a pending message, and headroom under the cap', () => {
    assert.equal(
        shouldAutoRetryDeadRun({ error: { status: 404 }, attemptCount: 0, hasPendingMessage: true }),
        true,
        'first attempt on a fresh dead-run 404 with a pending message should auto-retry',
    );
    assert.equal(
        shouldAutoRetryDeadRun({ error: { status: 500 }, attemptCount: 0, hasPendingMessage: true }),
        false,
        'a non-404 error must never trigger the dead-run auto-retry path',
    );
    assert.equal(
        shouldAutoRetryDeadRun({ error: { status: 404 }, attemptCount: 0, hasPendingMessage: false }),
        false,
        'no pending message (e.g. page just mounted with a stale error) must not auto-retry',
    );
    assert.equal(
        shouldAutoRetryDeadRun({ error: { status: 404 }, attemptCount: MAX_AUTO_RETRY_ON_DEAD_RUN, hasPendingMessage: true }),
        false,
        'once attemptCount reaches the cap, must stop and hand back to manual retry — this is the guard against '
            + 'an infinite loop against a genuinely-dead backend that T50.5 originally worried about',
    );
    assert.equal(
        shouldAutoRetryDeadRun({ error: { status: 404 }, attemptCount: MAX_AUTO_RETRY_ON_DEAD_RUN - 1, hasPendingMessage: true }),
        true,
        'the attempt right before the cap should still be allowed (cap is exclusive upper bound)',
    );
});

test('MAX_AUTO_RETRY_ON_DEAD_RUN is a small bounded number, not unlimited', () => {
    assert.ok(MAX_AUTO_RETRY_ON_DEAD_RUN >= 1 && MAX_AUTO_RETRY_ON_DEAD_RUN <= 5);
});

// ---- T55.7：停滞看门狗——isLoading 必须为真、且没有 error、且真的超过阈值三者都满足才判停滞 ----

test('isStreamStalled fires only when loading, error-free, and past the threshold', () => {
    assert.equal(
        isStreamStalled({ isLoading: true, hasError: false, msSinceLastActivity: STREAM_STALL_TIMEOUT_MS }),
        true,
    );
    assert.equal(
        isStreamStalled({ isLoading: true, hasError: false, msSinceLastActivity: STREAM_STALL_TIMEOUT_MS - 1 }),
        false,
        'must not fire a moment before the threshold',
    );
    assert.equal(
        isStreamStalled({ isLoading: false, hasError: false, msSinceLastActivity: STREAM_STALL_TIMEOUT_MS + 1000 }),
        false,
        'a finished (non-loading) stream is not stalled, no matter how long ago it finished',
    );
    assert.equal(
        isStreamStalled({ isLoading: true, hasError: true, msSinceLastActivity: STREAM_STALL_TIMEOUT_MS + 1000 }),
        false,
        'once the SDK surfaces a real error, that path (dead-run retry / manual retry) owns recovery — '
            + 'the stall watchdog must not also fire and double up the retry affordance',
    );
});

test('isStreamStalled accepts a custom threshold for tests without waiting on the real 45s default', () => {
    assert.equal(isStreamStalled({ isLoading: true, hasError: false, msSinceLastActivity: 100, thresholdMs: 50 }), true);
    assert.equal(isStreamStalled({ isLoading: true, hasError: false, msSinceLastActivity: 10, thresholdMs: 50 }), false);
});

// ---- T63：run 探测分诊——QC 实测的"每一步都误报中断 + 重试重发导致重复执行"的根治逻辑 ----

test('classifyRunStatus maps run statuses to probe states', () => {
    assert.equal(classifyRunStatus('pending'), 'active');
    assert.equal(classifyRunStatus('running'), 'active');
    assert.equal(classifyRunStatus('success'), 'finished');
    assert.equal(classifyRunStatus('error'), 'dead');
    assert.equal(classifyRunStatus('timeout'), 'dead');
    assert.equal(classifyRunStatus('interrupted'), 'dead');
    assert.equal(classifyRunStatus(undefined), 'dead');
});

function runFixture(runId: string, status: Run['status'], createdAt: string): Run {
    return {
        run_id: runId,
        thread_id: 't1',
        assistant_id: 'a1',
        created_at: createdAt,
        updated_at: createdAt,
        status,
        metadata: {},
        multitask_strategy: null,
    } as unknown as Run;
}

test('pickLatestRun picks the newest run by created_at regardless of server ordering', () => {
    const older = runFixture('r-old', 'success', '2026-08-24T10:00:00Z');
    const newer = runFixture('r-new', 'running', '2026-08-24T10:05:00Z');
    assert.equal(pickLatestRun([older, newer])?.run_id, 'r-new');
    assert.equal(pickLatestRun([newer, older])?.run_id, 'r-new');
    assert.equal(pickLatestRun([]), undefined);
    assert.equal(pickLatestRun(null), undefined);
});

test('decideStallRecovery: alive run must never surface the stalled/retry affordance', () => {
    assert.equal(decideStallRecovery('active'), 'rejoin');
    assert.equal(decideStallRecovery('finished'), 'reload');
    assert.equal(decideStallRecovery('dead'), 'stalled');
    // 探测接口本身失败：兜底回旧行为，用户仍有重试入口，不能被永远晾着。
    assert.equal(decideStallRecovery('unknown'), 'stalled');
});

test('decideRetryAction: an alive run makes retry rejoin instead of resubmitting the user message', () => {
    // 这是 QC"上传一次、显示多次、执行 3 次"的根治点：run 还活着时，重试绝不重发消息。
    assert.equal(decideRetryAction({ probe: 'active', isLoading: true }), 'rejoin');
    assert.equal(decideRetryAction({ probe: 'active', isLoading: false }), 'rejoin');
    // run 已成功结束但本地还卡 loading：重载终态，同样不重发。
    assert.equal(decideRetryAction({ probe: 'finished', isLoading: true }), 'reload');
    // run 已结束且本地也不在 loading：用户在空闲态明确点了重试，按其意图重发。
    assert.equal(decideRetryAction({ probe: 'finished', isLoading: false }), 'resubmit');
    assert.equal(decideRetryAction({ probe: 'dead', isLoading: true }), 'resubmit');
    // 探测失败兜底：维持旧行为允许重发（写操作有 confirm_token/批次幂等护着）。
    assert.equal(decideRetryAction({ probe: 'unknown', isLoading: true }), 'resubmit');
});

// ---- T63：活动指纹——流式 token 增长也要算"活着"，不能只看消息条数 ----

test('computeStreamActivitySignal changes when the last message content grows during streaming', () => {
    const base = [{ id: 'a1', type: 'ai', content: '正在生成' }] as unknown as Message[];
    const grown = [{ id: 'a1', type: 'ai', content: '正在生成更多内容' }] as unknown as Message[];
    assert.notEqual(computeStreamActivitySignal(base), computeStreamActivitySignal(grown));
});

test('computeStreamActivitySignal changes when tool_calls are appended to the last message', () => {
    const noCalls = [{ id: 'a1', type: 'ai', content: '' }] as unknown as Message[];
    const withCalls = [
        { id: 'a1', type: 'ai', content: '', tool_calls: [{ id: 'tc1', name: 'x', args: {} }] },
    ] as unknown as Message[];
    assert.notEqual(computeStreamActivitySignal(noCalls), computeStreamActivitySignal(withCalls));
});

// ---- T117：SSE 中途静默断开时，SDK 内部的 isLoading 可能永远卡 true（实测 SDK ----
// ---- 1.9.29 源码：#failThreadWithError 只是把订阅 close()，不 throw，content pump ----
// ---- 正常退出、不会合成任何终态事件）——停滞看门狗判定 stalled 之后，对外暴露的 ----
// ---- isLoading 必须强制复位，否则 composer 会在错误提示已经展示出来之后仍然显示 ----
// ---- "运行中"，用户连输入框都用不了。 ----

test('resolveExposedIsLoading forces isLoading back to false once the watchdog gives up (stalled)', () => {
    assert.equal(
        resolveExposedIsLoading({ stalled: true, rawIsLoading: true }),
        false,
        'SDK 内部卡住的 true 不能原样透出去，composer 必须解锁',
    );
    assert.equal(
        resolveExposedIsLoading({ stalled: true, rawIsLoading: false }),
        false,
        '已经是 false 时覆盖仍然安全，不应该意外翻回 true',
    );
});

test('resolveExposedIsLoading passes the raw SDK value through when not stalled', () => {
    assert.equal(resolveExposedIsLoading({ stalled: false, rawIsLoading: true }), true);
    assert.equal(resolveExposedIsLoading({ stalled: false, rawIsLoading: false }), false);
});

test('computeStreamActivitySignal handles empty lists and content-block arrays without throwing', () => {
    assert.equal(computeStreamActivitySignal([]), '0');
    const blocks = [
        { id: 'a1', type: 'ai', content: [{ type: 'text', text: 'hello' }, { type: 'image_url', image_url: 'x' }] },
    ] as unknown as Message[];
    assert.equal(computeStreamActivitySignal(blocks), '1:5:0');
});

// ---- T125：limen custom 通道引导/错误事件的白名单解析（429 被 limen 吞成 custom 事件、----
// ---- run 正常 success 结束，这是这类失败唯一的前端信号；白名单与 limen webui 的 ----
// ---- DISPLAY_EVENT_TYPES 对齐）。 ----

test('toLimenGuidanceEvent accepts whitelisted error events and keeps message/capability', () => {
    const event = toLimenGuidanceEvent({
        type: 'error',
        event_type: 'model_usage_limit_exceeded_error',
        message: '今日提问已达限额。',
    });
    assert.deepEqual(event, {
        type: 'error',
        event_type: 'model_usage_limit_exceeded_error',
        message: '今日提问已达限额。',
    });
});

test('toLimenGuidanceEvent rejects non-whitelisted, malformed, and non-guidance payloads', () => {
    assert.equal(toLimenGuidanceEvent(null), null);
    assert.equal(toLimenGuidanceEvent('str'), null);
    assert.equal(toLimenGuidanceEvent({ type: 'error' }), null);
    assert.equal(toLimenGuidanceEvent({ type: 'debug:api_curl', event_type: 'model_usage_limit_exceeded_error' }), null);
    assert.equal(toLimenGuidanceEvent({ type: 'error', event_type: 'some_unknown_event' }), null);
    // subagent/fast-path 等其它 custom 事件不能被误吞成引导事件
    assert.equal(toLimenGuidanceEvent({ type: 'subagent_stream', event_type: 'usage_limit_warning' }), null);
});

test('MAX_SILENT_ACTIVE_PROBES stays a small bounded constant (the whole point is ending the silent loop)', () => {
    assert.ok(MAX_SILENT_ACTIVE_PROBES >= 2 && MAX_SILENT_ACTIVE_PROBES <= 10);
});

// ---- P-1 根因守卫：断流即取消（on_disconnect="cancel"）是 SDK 的默认推导结果，  ----
// ---- 一旦这两个值退回默认，故障形态是静默的（前端空白、库里还在涨），排查成本极高。 ----
// ---- 见 useLimenThreadStream.ts 里 reconnectOnMount / LIMEN_RESUMABLE_SUBMIT_OPTIONS 的注释。 ----

test('LIMEN_RESUMABLE_SUBMIT_OPTIONS pins the run to resumable + not-cancelled-on-disconnect', () => {
    assert.equal(
        LIMEN_RESUMABLE_SUBMIT_OPTIONS.streamResumable,
        true,
        'stream_resumable=false 时服务端不留可回放缓冲区，joinStream/Last-Event-ID 续传全部失效',
    );
    assert.equal(
        LIMEN_RESUMABLE_SUBMIT_OPTIONS.onDisconnect,
        'continue',
        'on_disconnect="cancel" 会让 SSE 一断就取消整个 run，而已派发的 subagent 仍在写库（P-1）',
    );
});

test('useLimenThreadStream keeps reconnectOnMount enabled (source guard)', () => {
    const source = readFileSync(new URL('./useLimenThreadStream.ts', import.meta.url), 'utf8');
    assert.ok(
        /reconnectOnMount:\s*true/.test(source),
        'reconnectOnMount 关掉会让 SDK 把 streamResumable 推导成 false，进而把 onDisconnect 推导成 "cancel"',
    );
    assert.ok(
        !/reconnectOnMount:\s*false/.test(source),
        '不应存在 reconnectOnMount: false',
    );
});

test('streamRevision updates yield to user input via startTransition (source guard)', () => {
    const source = readFileSync(new URL('./useLimenThreadStream.ts', import.meta.url), 'utf8');
    assert.match(
        source,
        /startTransition\(\(\) => \{\s*setStreamRevision/,
        '逐字 setStreamRevision 若不让出主线程，侧栏点击会被拖到流式输出结束才响应',
    );
});

// ── hotfix/20260904-abee-assistant-isolation：建会话后打标的限次重试 ─────────────────────

test('tagThreadMetadataWithRetry：首次成功不重试、不等待', async () => {
    let calls = 0;
    const sleeps: number[] = [];
    const result = await tagThreadMetadataWithRetry(
        async () => {
            calls += 1;
        },
        { sleep: async (ms) => { sleeps.push(ms); } },
    );
    assert.deepEqual(result, { ok: true, attempts: 1 });
    assert.equal(calls, 1);
    assert.deepEqual(sleeps, []);
});

test('tagThreadMetadataWithRetry：前两次失败第三次成功，按退避表等待', async () => {
    let calls = 0;
    const sleeps: number[] = [];
    const result = await tagThreadMetadataWithRetry(
        async () => {
            calls += 1;
            if (calls < 3) throw new Error(`boom ${calls}`);
        },
        { sleep: async (ms) => { sleeps.push(ms); } },
    );
    assert.deepEqual(result, { ok: true, attempts: 3 });
    assert.equal(calls, 3);
    assert.deepEqual(sleeps, [...THREAD_TAG_RETRY_DELAYS_MS]);
});

test('tagThreadMetadataWithRetry：达到上限仍失败则放弃，返回最后一次错误，不无限循环', async () => {
    let calls = 0;
    const sleeps: number[] = [];
    const result = await tagThreadMetadataWithRetry(
        async () => {
            calls += 1;
            throw new Error(`boom ${calls}`);
        },
        { sleep: async (ms) => { sleeps.push(ms); } },
    );
    assert.equal(result.ok, false);
    assert.equal(result.attempts, THREAD_TAG_MAX_ATTEMPTS);
    assert.equal((result.error as Error).message, `boom ${THREAD_TAG_MAX_ATTEMPTS}`);
    assert.equal(calls, THREAD_TAG_MAX_ATTEMPTS);
    // 最后一次失败后不再等待
    assert.equal(sleeps.length, THREAD_TAG_MAX_ATTEMPTS - 1);
});

test('tagThreadMetadataWithRetry：退避表短于尝试次数时沿用最后一档；maxAttempts 下限为 1', async () => {
    const sleeps: number[] = [];
    const result = await tagThreadMetadataWithRetry(
        async () => {
            throw new Error('x');
        },
        { maxAttempts: 4, delaysMs: [100], sleep: async (ms) => { sleeps.push(ms); } },
    );
    assert.equal(result.attempts, 4);
    assert.deepEqual(sleeps, [100, 100, 100]);

    let calls = 0;
    const once = await tagThreadMetadataWithRetry(
        async () => {
            calls += 1;
            throw new Error('x');
        },
        { maxAttempts: 0, sleep: async () => {} },
    );
    assert.equal(once.attempts, 1);
    assert.equal(calls, 1);
});


// ---- 打标必须先于 run（2026-09-07）----

test('源码守卫：旧会话打标排在提交 run 之前，且用限次重试而非 best-effort', () => {
    const source = readFileSync(new URL('./useLimenThreadStream.ts', import.meta.url), 'utf8');
    // 打标要 await/链在 submit 前面：run 一提交，limen 就把 assistant_id 迁走，
    // 顺序反了这条会话会从新旧两路同时消失（实测复现过）。
    assert.match(source, /void backfillLegacyThreadTags\(pendingThreadId\)\.finally\(\(\) => \{\s*if \(activeRef\.current && currentThreadRef\.current === pendingThreadId\) submitToStream\(text, files, onDispatched\);/);
    // 必须走限次重试，不能是一次性 best-effort。
    assert.match(source, /await tagThreadMetadataWithRetry\(\(\) => client\.threads\.update\(targetThreadId/);
    // 失败要 error 级别（会导致会话不可见），不是 warn。
    assert.match(source, /console\.error\([\s\S]{0,120}may disappear from all history lists/);
    // 仍然不能去读 GET /threads/:id（后端白名单只注册了 PATCH，读一次就是 405）。
    assert.doesNotMatch(source, /client\.threads\.get\(/);
});

test('Abee run explicitly disables title and suggestions', () => {
    const source = readFileSync(new URL('./useLimenThreadStream.ts', import.meta.url), 'utf8');
    assert.match(source, /title_enabled: false/);
    assert.match(source, /suggestions_enabled: false/);
});
