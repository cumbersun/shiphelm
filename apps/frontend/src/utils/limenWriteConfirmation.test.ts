import assert from 'node:assert/strict';
import test from 'node:test';
import type { Message } from '@langchain/langgraph-sdk';
import {
    formatWriteConfirmationApproval,
    formatWriteConfirmationForDisplay,
    getPendingWriteConfirmation,
    isWriteConfirmationPending,
} from './limenInterrupt';

// T29：前端识别"被写前确认门禁拦下"的工具结果。容错是重点——
// 解析失败/字段缺失绝不能抛异常或误判成待确认，那会把整个对话面板卡住。

function blockedEnvelope(overrides: Record<string, unknown> = {}): string {
    return JSON.stringify({
        ok: false,
        status: 'failed',
        result: null,
        error: {
            code: 'CONFIRM_REQUIRED',
            message: '这个写操作需要用户确认后才会执行。',
            details: {
                tool: 'codrive.requirement.save',
                confirm_token: 'payload.signature',
                expires_at: '2026-08-20T03:00:00.000Z',
                ...overrides,
            },
        },
    });
}

function toolMessage(content: string, toolCallId = 'call-1'): Message {
    return { type: 'tool', content, tool_call_id: toolCallId } as unknown as Message;
}

test('picks up a pending write confirmation from the tail of the conversation', () => {
    const card = getPendingWriteConfirmation([
        { type: 'human', content: '建一条需求' } as unknown as Message,
        toolMessage(blockedEnvelope()),
    ]);

    assert.ok(card);
    assert.equal(card.tool, 'codrive.requirement.save');
    assert.equal(card.confirmToken, 'payload.signature');
    assert.equal(card.expiresAt, '2026-08-20T03:00:00.000Z');
    assert.equal(card.card_id, 'call-1');
});

test('treats the card as closed once the user has replied', () => {
    const messages = [
        toolMessage(blockedEnvelope()),
        { type: 'human', content: '确认' } as unknown as Message,
    ];

    assert.equal(getPendingWriteConfirmation(messages), null);
});

test('returns null for ordinary results and for malformed content instead of throwing', () => {
    const cases: unknown[] = [
        JSON.stringify({ ok: true, status: 'succeeded', result: {}, error: null }),
        'CONFIRM_REQUIRED but not json at all',
        JSON.stringify({ error: { code: 'CONFIRM_REQUIRED' } }),                       // details 缺失
        JSON.stringify({ error: { code: 'CONFIRM_REQUIRED', details: { tool: 'x' } } }), // 没有 token
        JSON.stringify({ error: { code: 'CONFIRM_REQUIRED', details: { confirm_token: 1, tool: 'x' } } }),
        '',
    ];

    for (const content of cases) {
        assert.equal(getPendingWriteConfirmation([toolMessage(content as string)]), null);
        assert.equal(isWriteConfirmationPending(content), false);
    }
});

test('accepts array-shaped content parts, which is how some transports deliver tool results', () => {
    const parts = [{ type: 'text', text: blockedEnvelope() }];
    const card = getPendingWriteConfirmation([
        { type: 'tool', content: parts, tool_call_id: 'call-2' } as unknown as Message,
    ]);

    assert.ok(card);
    assert.equal(card.confirmToken, 'payload.signature');
});

/** limen/MCP 网关常见包装：CONFIRM_REQUIRED 落在 message.error，不是顶层 error。 */
function mcpToolErrorWrappedConfirm(overrides: Record<string, unknown> = {}): Record<string, unknown> {
    return {
        success: false,
        code: 'MCP_TOOL_ERROR',
        message: {
            ok: false,
            status: 'failed',
            result: null,
            resultType: 'input_required',
            error: {
                code: 'CONFIRM_REQUIRED',
                message: '这个写操作需要用户确认后才会执行。',
                details: {
                    tool: 'codrive.bug.batch_grant',
                    confirm_token: '8a7cce139f8620e0',
                    expires_at: '2026-09-04T07:24:32.841Z',
                    summary: {
                        action: '批量创建 10 条Bug',
                        fields: [{ label: '第 1 条', value: '筛选条件重置后仍保留旧结果' }],
                    },
                    ...overrides,
                },
            },
        },
    };
}

test('picks up CONFIRM_REQUIRED nested under MCP_TOOL_ERROR.message.error (object content)', () => {
    const card = getPendingWriteConfirmation([
        { type: 'tool', content: mcpToolErrorWrappedConfirm(), tool_call_id: 'call-mcp' } as unknown as Message,
    ]);

    assert.ok(card);
    assert.equal(card.tool, 'codrive.bug.batch_grant');
    assert.equal(card.confirmToken, '8a7cce139f8620e0');
    assert.equal(card.expiresAt, '2026-09-04T07:24:32.841Z');
    assert.deepEqual(card.summary, {
        action: '批量创建 10 条Bug',
        fields: [{ label: '第 1 条', value: '筛选条件重置后仍保留旧结果' }],
    });
    assert.equal(isWriteConfirmationPending(mcpToolErrorWrappedConfirm()), true);
});

test('picks up CONFIRM_REQUIRED nested under MCP_TOOL_ERROR when content is a JSON string', () => {
    const card = getPendingWriteConfirmation([
        toolMessage(JSON.stringify(mcpToolErrorWrappedConfirm()), 'call-mcp-str'),
    ]);

    assert.ok(card);
    assert.equal(card.confirmToken, '8a7cce139f8620e0');
    assert.equal(card.tool, 'codrive.bug.batch_grant');
});

test('picks up legacy blocked envelope delivered as a plain object (not stringified)', () => {
    const envelope = {
        ok: false,
        status: 'failed',
        result: null,
        error: {
            code: 'CONFIRM_REQUIRED',
            message: '需要确认',
            details: {
                tool: 'codrive.bug.save',
                confirm_token: 'obj-token',
            },
        },
    };
    const card = getPendingWriteConfirmation([
        { type: 'tool', content: envelope, tool_call_id: 'call-obj' } as unknown as Message,
    ]);

    assert.ok(card);
    assert.equal(card.confirmToken, 'obj-token');
    assert.equal(card.tool, 'codrive.bug.save');
});

test('drops a summary that does not match the expected shape rather than rendering garbage', () => {
    const card = getPendingWriteConfirmation([toolMessage(blockedEnvelope({ summary: { action: 42 } }))]);

    assert.ok(card);
    assert.equal(card.summary, undefined);
});

test('keeps a well-formed summary', () => {
    const summary = { action: '新建 1 条需求', fields: [{ label: '标题', value: 'x' }] };
    const card = getPendingWriteConfirmation([toolMessage(blockedEnvelope({ summary }))]);

    assert.deepEqual(card?.summary, summary);
});

test('the approval text carries the token verbatim and tells the model not to change the arguments', () => {
    const text = formatWriteConfirmationApproval({
        type: 'write_confirmation_card',
        card_id: 'call-1',
        tool: 'codrive.bug.save',
        confirmToken: 'abc.def',
    });

    assert.ok(text.includes('abc.def'));
    assert.ok(text.includes('codrive.bug.save'));
    assert.ok(text.includes('完全相同'));
    assert.equal(formatWriteConfirmationForDisplay(text), '已确认执行');
    const ordinaryMessage = '请解释 confirm_token 的用途';
    assert.equal(formatWriteConfirmationForDisplay(ordinaryMessage), ordinaryMessage);
});

// 2026-09-07 test/pre 线程 state 实测的现网形态：limen 把我方信封**再序列化一次**塞进 message 字符串。
// 此前只认 message 为对象，字符串形态返回 null → 悬浮窗/评论区都渲染不出服务端确认卡（含 summary），
// 只能靠模型转述，模型漏掉"描述"一行时用户看不见误填。
test('picks up CONFIRM_REQUIRED when MCP_TOOL_ERROR.message is a re-serialized JSON string (live limen shape)', () => {
    const inner = {
        ok: false,
        status: 'failed',
        result: null,
        resultType: 'input_required',
        error: {
            code: 'CONFIRM_REQUIRED',
            message: '这个写操作需要用户确认后才会执行。',
            details: {
                confirm_token: '8de655018ee10bbe',
                tool: 'codrive.work_item.update',
                expires_at: '2026-09-07T03:01:03.857Z',
                summary: {
                    action: '更新工作项',
                    fields: [
                        { label: '工作项', value: 'b922b14a' },
                        { label: '描述', value: '更新工作项排期' },
                        { label: '计划截止', value: '2026-09-07' },
                    ],
                },
            },
        },
    };
    const live = { success: false, code: 'MCP_TOOL_ERROR', message: JSON.stringify(inner) };

    for (const content of [live, JSON.stringify(live)]) {
        const card = getPendingWriteConfirmation([toolMessage(content as never, 'call-live')]);
        assert.ok(card, 'live shape must be recognised');
        assert.equal(card.tool, 'codrive.work_item.update');
        assert.equal(card.confirmToken, '8de655018ee10bbe');
        assert.equal(card.summary?.fields?.[1]?.label, '描述');
        assert.equal(isWriteConfirmationPending(content), true);
    }
});

test('a non-JSON message string is not mistaken for a confirmation card', () => {
    const content = { success: false, code: 'MCP_TOOL_ERROR', message: 'CONFIRM_REQUIRED but plain text' };
    assert.equal(getPendingWriteConfirmation([toolMessage(content as never, 'call-text')]), null);
});
