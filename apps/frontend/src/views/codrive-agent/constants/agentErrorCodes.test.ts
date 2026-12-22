import assert from 'node:assert/strict';
import test from 'node:test';
import {
    formatAgentErrorBubble,
    mapAgentError,
    toAgentError,
} from './agentErrorCodes';

test('mapAgentError ACTIVE_RUN_EXISTS', () => {
    const v = mapAgentError({
        code: 'ACTIVE_RUN_EXISTS',
        message: 'active run',
        retryable: true,
    });
    assert.equal(v.code, 'ACTIVE_RUN_EXISTS');
    assert.equal(v.strategy, 'wait_active_run');
    assert.equal(v.retryable, true);
    assert.ok(v.title.includes('进行中'));
});

test('mapAgentError PERMISSION_DENIED not retryable', () => {
    const v = mapAgentError({
        code: 'PERMISSION_DENIED',
        message: 'no permission',
        retryable: false,
    });
    assert.equal(v.retryable, false);
    assert.equal(v.strategy, 'show_only');
});

test('mapAgentError unknown code falls back', () => {
    const v = mapAgentError({
        code: 'CUSTOM_X',
        message: 'MCPClientError: internal transport detail',
    });
    assert.equal(v.code, 'CUSTOM_X');
    assert.equal(v.title, '请求处理失败，请稍后重试');
    assert.equal(v.detail, undefined);
});

test('mapAgentError hides AI SDK retry details', () => {
    const v = mapAgentError({
        code: 'STREAM_ERROR',
        message:
            'Failed after 3 attempts. Last error: AI_APICallError: "服务暂时不可用"',
        retryable: true,
    });

    assert.equal(v.title, '智能助手服务暂时不可用，请稍后重试');
    assert.equal(v.detail, undefined);
    assert.doesNotMatch(formatAgentErrorBubble(v), /AI_APICallError|3 attempts/);
});

test('mapAgentError gives model busy a specific public message', () => {
    const v = mapAgentError({
        code: 'MODEL_BUSY',
        message: 'provider rate limit',
        retryable: true,
    });

    assert.equal(v.title, '当前请求较多，智能助手暂时繁忙，请稍后重试');
    assert.equal(v.detail, undefined);
});

test('mapAgentError STREAM_DISCONNECTED local', () => {
    const v = mapAgentError({ code: 'STREAM_DISCONNECTED', message: '断了' });
    assert.equal(v.strategy, 'retry');
    assert.equal(
        formatAgentErrorBubble(v),
        '连接已中断，本轮回复可能未完整返回\n已尝试同步最新结果，你可以重新发送',
    );
});

test('toAgentError preserves code', () => {
    const e = toAgentError({ code: 'MODEL_TIMEOUT', message: 'timeout' });
    assert.equal(e.code, 'MODEL_TIMEOUT');
    assert.equal(e.retryable, true);
});
