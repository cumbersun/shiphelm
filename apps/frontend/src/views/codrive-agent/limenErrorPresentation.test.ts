import assert from 'node:assert/strict';
import test from 'node:test';
import { MAX_AUTO_RETRY_ON_DEAD_RUN } from '@/hooks/useLimenThreadStream';
import {
    getLimenErrorDetail,
    getLimenErrorMessage,
    hasUnfinishedSubagentDispatch,
    getLimenGuidanceMessage,
    shouldShowLimenAutoRetryHint,
    shouldShowLimenErrorBlock,
    shouldShowSubagentPendingHint,
} from './limenErrorPresentation';

const deadRun = { status: 404 };
const otherError = new Error('backend exploded');

// ---- T64（QC BUG：报错后自动重试成功，却先闪了一段最终不成立的报错）----

test('dead-run 404 在自动重试额度内不展示错误块', () => {
    assert.equal(
        shouldShowLimenErrorBlock({ error: deadRun, stalled: false, autoRetryAttempt: 0 }),
        false,
        '第一次 dead-run、还没开始重试时就不该把"对话被意外中断"摆出来',
    );
    assert.equal(
        shouldShowLimenErrorBlock({ error: deadRun, stalled: false, autoRetryAttempt: MAX_AUTO_RETRY_ON_DEAD_RUN - 1 }),
        false,
        '还剩最后一次重试机会时仍然抑制',
    );
});

test('自动重试额度用尽后必须展示错误块和重试按钮', () => {
    assert.equal(
        shouldShowLimenErrorBlock({ error: deadRun, stalled: false, autoRetryAttempt: MAX_AUTO_RETRY_ON_DEAD_RUN }),
        true,
        '重试用尽=真的救不回来，必须告诉用户并给手动重试入口',
    );
});

test('非 dead-run 的错误一律立即展示，不受重试计数影响', () => {
    assert.equal(shouldShowLimenErrorBlock({ error: otherError, stalled: false, autoRetryAttempt: 0 }), true);
    assert.equal(shouldShowLimenErrorBlock({ error: 'plain string error', stalled: false, autoRetryAttempt: 0 }), true);
    assert.equal(shouldShowLimenErrorBlock({ error: { status: 500 }, stalled: false, autoRetryAttempt: 0 }), true);
});

test('停滞看门狗判定的卡死照常展示（它没有自动重试兜底）', () => {
    assert.equal(shouldShowLimenErrorBlock({ error: null, stalled: true, autoRetryAttempt: 0 }), true);
});

test('无错误无停滞时不展示', () => {
    assert.equal(shouldShowLimenErrorBlock({ error: null, stalled: false, autoRetryAttempt: 0 }), false);
});

// ---- 抑制错误块期间必须有"正在自动重试"的提示顶上，不能出现两个都不显示的空窗 ----

test('错误块被抑制期间，自动重试提示必须顶上（即使 isLoading 短暂回落）', () => {
    const params = { error: deadRun, stalled: false, isLoading: false, autoRetryAttempt: 1 };
    assert.equal(
        shouldShowLimenErrorBlock(params),
        false,
        '前提：这一刻错误块是被抑制的',
    );
    assert.equal(
        shouldShowLimenAutoRetryHint(params),
        true,
        '错误块不显示时，重试提示必须显示，否则界面毫无反馈',
    );
});

test('重试成功后（error 清空、loading 结束）提示消失，不赖着不走', () => {
    assert.equal(
        shouldShowLimenAutoRetryHint({ error: null, stalled: false, isLoading: false, autoRetryAttempt: 1 }),
        false,
    );
});

test('重试进行中（isLoading）照常展示提示', () => {
    assert.equal(
        shouldShowLimenAutoRetryHint({ error: null, stalled: false, isLoading: true, autoRetryAttempt: 1 }),
        true,
    );
});

test('还没触发过自动重试时不展示提示', () => {
    assert.equal(
        shouldShowLimenAutoRetryHint({ error: deadRun, stalled: false, isLoading: true, autoRetryAttempt: 0 }),
        false,
    );
});

test('已判定停滞时不展示重试提示（此时错误块接管）', () => {
    assert.equal(
        shouldShowLimenAutoRetryHint({ error: null, stalled: true, isLoading: true, autoRetryAttempt: 1 }),
        false,
    );
    assert.equal(
        shouldShowLimenErrorBlock({ error: null, stalled: true, autoRetryAttempt: 1 }),
        true,
        '两者互补：提示让位时错误块必须接上，不能留空窗',
    );
});

// ---- T117（BUG："AI回答中断后会话窗口什么都不显示，连报错都没有"）：getLimenErrorMessage/
// ---- getLimenErrorDetail 从 LimenAgentOverlay.tsx 挪过来并新增 429 限流档。这里改成真正
// ---- 的行为断言（import + 调用 + assert 返回值），取代原来在 LimenAgentOverlay.test.ts 里
// ---- 对 .tsx 源码字符串做正则的间接测法。 ----

test('getLimenErrorMessage: 没有 error 时走通用兜底文案', () => {
    assert.equal(getLimenErrorMessage(null), '请求处理失败，请稍后重试');
    assert.equal(getLimenErrorMessage(undefined), '请求处理失败，请稍后重试');
});

test('getLimenErrorMessage: dead-run 404 优先于其它 status 分支命中', () => {
    assert.equal(
        getLimenErrorMessage({ status: 404 }),
        '对话被意外中断，已自动重试但仍未恢复，请点击重试',
    );
});

test('getLimenErrorMessage: 401/403 归为登录失效', () => {
    assert.equal(getLimenErrorMessage({ status: 401 }), '登录状态已失效，请刷新页面后重试');
    assert.equal(getLimenErrorMessage({ status: 403 }), '登录状态已失效，请刷新页面后重试');
});

test('getLimenErrorMessage: 429 归为"太忙"档（新增分类，唯一有真实 HTTP status 支撑的一档）', () => {
    assert.equal(getLimenErrorMessage({ status: 429 }), 'Abee 现在有点忙，请稍后再试');
});

test('getLimenErrorMessage: 5xx 归为服务不可用', () => {
    assert.equal(getLimenErrorMessage({ status: 500 }), '服务暂时不可用，请稍后重试');
    assert.equal(getLimenErrorMessage({ status: 503 }), '服务暂时不可用，请稍后重试');
});

test('getLimenErrorMessage: 其它 4xx（非 401/403/404/429）和无 status 的普通 Error 都落回通用兜底，不透出原始响应体', () => {
    assert.equal(getLimenErrorMessage({ status: 400 }), '请求处理失败，请稍后重试');
    assert.equal(
        getLimenErrorMessage(new Error('HTTP 502: <html>upstream connect error</html>')),
        '请求处理失败，请稍后重试',
    );
    assert.equal(getLimenErrorMessage('plain string error'), '请求处理失败，请稍后重试');
});

test('getLimenErrorMessage: 请求被拒时显示服务端给的中文说明', () => {
    const text = JSON.stringify({ error: 'QUEUE_FULL', reason: '当前排队的人较多，本次还没有开始处理，请稍等片刻再发一次。' });
    assert.equal(getLimenErrorMessage({ status: 429, text }), '当前排队的人较多，本次还没有开始处理，请稍等片刻再发一次。');
    assert.equal(
        getLimenErrorMessage({ status: 409, text: '{"error":"THREAD_ASSET_VERSION_CONFLICT","reason":"这个会话使用的助手版本已经变化，请新开一个会话。"}' }),
        '这个会话使用的助手版本已经变化，请新开一个会话。',
    );
    assert.equal(getLimenErrorMessage({ status: 401, text }), '登录状态已失效，请刷新页面后重试');
});

test('getLimenErrorMessage: 响应体不是短中文说明时不透出', () => {
    for (const text of ['<html>bad</html>', '{"reason":"internal error"}', '{"reason":"见 https://x.test 中文"}', '{"reason":"<b>中文</b>"}', JSON.stringify({ reason: '字'.repeat(200) })]) {
        assert.equal(getLimenErrorMessage({ status: 409, text }), '请求处理失败，请稍后重试');
    }
});

test('getLimenErrorMessage: 流式中途失败按错误码说明原因', () => {
    const busy = Object.assign(new Error(''), { name: 'MODEL_RATE_LIMITED' });
    assert.match(getLimenErrorMessage(busy), /模型现在比较繁忙/);
    assert.match(getLimenErrorMessage('EXECUTION_ABORTED'), /服务更新被中断/);
    assert.equal(getLimenErrorMessage(Object.assign(new Error(''), { name: 'toString' })), '请求处理失败，请稍后重试');
});

test('getLimenErrorDetail: 没有 error（stalled-only）时如实返回 undefined，不伪造详情', () => {
    assert.equal(getLimenErrorDetail(null), undefined);
    assert.equal(getLimenErrorDetail(undefined), undefined);
});

test('getLimenErrorDetail: Error 实例取 message，字符串原样返回，普通对象序列化成 JSON', () => {
    assert.equal(getLimenErrorDetail(new Error('HTTP 502: upstream connect error')), 'HTTP 502: upstream connect error');
    assert.equal(getLimenErrorDetail('raw string error'), 'raw string error');
    assert.equal(getLimenErrorDetail({ status: 500, message: 'boom' }), JSON.stringify({ status: 500, message: 'boom' }));
});

// ---- T125：limen custom 引导事件 → 用户可读文案（后端 message 原文优先，缺失才按 ----
// ---- event_type 兜底；429 限流与额度用尽分开措辞）。 ----

test('getLimenGuidanceMessage prefers the backend-provided message verbatim', () => {
    assert.equal(
        getLimenGuidanceMessage({ type: 'error', event_type: 'model_usage_limit_exceeded_error', message: '今日提问已达限额。' }),
        '今日提问已达限额。',
    );
});

test('getLimenGuidanceMessage falls back per event_type when message is missing or blank', () => {
    assert.equal(
        getLimenGuidanceMessage({ type: 'error', event_type: 'model_usage_limit_exceeded_error', message: '  ' }),
        'AI 服务当前繁忙（请求被限流），请稍后重试',
    );
    assert.equal(
        getLimenGuidanceMessage({ type: 'error', event_type: 'usage_limit_exceeded_error' }),
        '今日使用额度已用完，请明天再试',
    );
    assert.equal(
        getLimenGuidanceMessage({ type: 'warning', event_type: 'usage_limit_warning' }),
        '使用额度即将用完',
    );
    assert.equal(
        getLimenGuidanceMessage({ type: 'error', event_type: 'never_seen_before' as string }),
        'AI 服务返回了一个提示，请稍后重试',
    );
});

/**
 * F25 / P-1：批量派 subagent 后 run 被 interrupted 时，消息流的形态就是
 * 「task_tool 有调用、没有配对结果」。这时数据其实多半已经建好了，必须提示用户去看列表。
 * 反之没派发过就绝不能说「可能已完成」——那是误导。
 */
test('hasUnfinishedSubagentDispatch: task_tool 有调用无结果 → true', () => {
    assert.equal(hasUnfinishedSubagentDispatch([
        { type: 'ai', tool_calls: [{ id: 'a', name: 'write_file' }] },
        { type: 'tool', tool_call_id: 'a' },
        { type: 'ai', tool_calls: [{ id: 'b', name: 'task_tool' }] },
    ]), true);
});

test('hasUnfinishedSubagentDispatch: task_tool 已有结果 → false（正常收尾，不需要这句提示）', () => {
    assert.equal(hasUnfinishedSubagentDispatch([
        { type: 'ai', tool_calls: [{ id: 'b', name: 'task_tool' }] },
        { type: 'tool', tool_call_id: 'b' },
    ]), false);
});

test('hasUnfinishedSubagentDispatch: 从未派发过 subagent → false（说“可能已完成”会误导）', () => {
    assert.equal(hasUnfinishedSubagentDispatch([
        { type: 'ai', tool_calls: [{ id: 'a', name: 'mcp__codriver_agent_mcp__codrive_bug_save' }] },
    ]), false);
});

/**
 * F25 止损（2026-09-01）：限次自动恢复已整体撤除——它在 4 小时内引入了 3 个自身缺陷
 * （hook 顺序崩溃 / 提示永久挂起 / 恢复成功后误报），且实测证明恢复轮同样会断、救不回来，
 * 收益与风险不成比例。保留的是零风险的那条：出错时如实补一句"数据可能已建好，请刷新确认"。
 *
 * 判据**只看最后一次派发**：同一会话里早先丢结果的孤儿调用永远不会补上，
 * 扫全部就永远判"没收口"。
 */
test('hasUnfinishedSubagentDispatch：只看最后一次派发，孤儿调用不拖累判定', () => {
    assert.equal(hasUnfinishedSubagentDispatch([
        { type: 'ai', tool_calls: [{ id: 'orphan', name: 'mcp__x__task_tool' }] },
        { type: 'ai', tool_calls: [{ id: 'retry', name: 'mcp__x__task_tool' }] },
        { type: 'tool', tool_call_id: 'retry' },
    ]), false);
});

test('hasUnfinishedSubagentDispatch：最后一次派发没收口 → true（该补那句提示）', () => {
    assert.equal(hasUnfinishedSubagentDispatch([
        { type: 'ai', tool_calls: [{ id: 'a', name: 'mcp__x__task_tool' }] },
        { type: 'tool', tool_call_id: 'a' },
        { type: 'ai', tool_calls: [{ id: 'b', name: 'mcp__x__task_tool' }] },
    ]), true);
});

/**
 * F25（2026-09-01）：P-1 发作时最恶劣的表象是「永远转圈、零信息」——SDK 不抛 error、
 * 看门狗也不判 stalled，界面什么都不显示。补一句中性提示，**只显示、不给重试按钮**
 * （给了按钮用户就会点，重复提交的风险大于收益）。
 */
test('派发未收口且这一轮已停下来 → 显示中性提示', () => {
    assert.equal(shouldShowSubagentPendingHint({
        error: null, stalled: false, isLoading: false, subagentDispatchPending: true,
    }), true);
});

test('还在跑的时候不提示——那是正常等待，不是异常', () => {
    assert.equal(shouldShowSubagentPendingHint({
        error: null, stalled: false, isLoading: true, subagentDispatchPending: true,
    }), false);
});

test('已收口不提示', () => {
    assert.equal(shouldShowSubagentPendingHint({
        error: null, stalled: false, isLoading: false, subagentDispatchPending: false,
    }), false);
});

test('有真实错误或看门狗卡死时让位给错误块（那条路自带重试入口，两者互斥）', () => {
    assert.equal(shouldShowSubagentPendingHint({
        error: new Error('boom'), stalled: false, isLoading: false, subagentDispatchPending: true,
    }), false);
    assert.equal(shouldShowSubagentPendingHint({
        error: null, stalled: true, isLoading: false, subagentDispatchPending: true,
    }), false);
});
