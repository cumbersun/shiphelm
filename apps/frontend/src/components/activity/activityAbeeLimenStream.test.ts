import { describe, expect, it } from 'vitest';
import type { Message } from '@langchain/langgraph-sdk';
import {
    extractLatestAssistantTextAfterBaseline,
    findLastHumanMessageIndex,
    isActivityAbeeTurnStillOpen,
    messageHasThinkingWithoutText,
    resolveActivityAbeeBaselineAdvance,
    resolveActivityAbeeBaselineAfterSettledShrink,
    resolveActivityAbeeLimenTurn,
    resolveLimenMessageType,
    resolveTurnStartIndex,
    shouldDeferActivityAbeeFinalize,
    shouldPersistActivityAbeeReply,
} from './activityAbeeLimenStream';

function ai(text: string, id = 'ai-1', toolCalls?: Message extends never ? never : unknown): Message {
    return {
        type: 'ai',
        id,
        content: text,
        ...(toolCalls ? { tool_calls: toolCalls } : {}),
    } as Message;
}

function human(text: string, id = 'h-1'): Message {
    return { type: 'human', id, content: text } as Message;
}

function askUserToolResult(toolCallId = 'ask-1'): Message {
    return {
        type: 'tool',
        name: 'ask_user_input',
        tool_call_id: toolCallId,
        content: 'ok',
    } as unknown as Message;
}

function askUserAi(toolCallId = 'ask-1'): Message {
    return {
        type: 'ai',
        id: 'ai-ask',
        content: '请完善需求信息',
        tool_calls: [
            {
                id: toolCallId,
                name: 'ask_user_input',
                args: {
                    questions: [
                        {
                            question: '需求标题是什么？',
                            type: 'text_input',
                        },
                    ],
                },
            },
        ],
    } as unknown as Message;
}

function writeConfirmTool(toolCallId = 'confirm-1'): Message {
    return {
        type: 'tool',
        tool_call_id: toolCallId,
        content: JSON.stringify({
            ok: false,
            status: 'failed',
            result: null,
            error: {
                code: 'CONFIRM_REQUIRED',
                message: '需要确认',
                details: {
                    tool: 'codrive.requirement.save',
                    confirm_token: 'token-1',
                },
            },
        }),
    } as unknown as Message;
}

function mcpWrappedConfirmTool(toolCallId = 'confirm-mcp'): Message {
    return {
        type: 'tool',
        tool_call_id: toolCallId,
        content: {
            success: false,
            code: 'MCP_TOOL_ERROR',
            message: {
                ok: false,
                status: 'failed',
                result: null,
                error: {
                    code: 'CONFIRM_REQUIRED',
                    message: '需要确认',
                    details: {
                        tool: 'codrive.bug.batch_grant',
                        confirm_token: 'mcp-token',
                    },
                },
            },
        },
    } as unknown as Message;
}

function thinkingOnlyAi(id = 'ai-think', toolCalls?: unknown): Message {
    return {
        type: 'ai',
        id,
        content: [
            '',
            {
                type: 'thinking',
                thinking: '准备调工具建 Bug',
                index: 0,
            },
        ],
        ...(toolCalls ? { tool_calls: toolCalls } : {}),
    } as unknown as Message;
}

describe('resolveLimenMessageType', () => {
    it('normalizes assistant/user aliases and getType()', () => {
        expect(resolveLimenMessageType({ type: 'assistant', content: 'x' } as unknown as Message)).toBe('ai');
        expect(resolveLimenMessageType({ type: 'user', content: 'x' } as unknown as Message)).toBe('human');
        expect(resolveLimenMessageType({
            content: 'x',
            getType: () => 'ai',
        } as unknown as Message)).toBe('ai');
    });
});

describe('findLastHumanMessageIndex', () => {
    it('returns the last human message index', () => {
        const messages = [human('a'), ai('b'), human('c'), ai('d')];
        expect(findLastHumanMessageIndex(messages)).toBe(2);
    });

    it('returns 0 when no human exists', () => {
        expect(findLastHumanMessageIndex([ai('only')])).toBe(0);
    });
});

describe('resolveTurnStartIndex', () => {
    it('keeps a valid baseline', () => {
        const messages = [human('old'), human('new'), ai('answer')];
        expect(resolveTurnStartIndex(messages, 1)).toBe(1);
    });

    it('returns null while baseline is still past hydrated history', () => {
        const messages = [human('old'), human('new'), ai('answer')];
        expect(resolveTurnStartIndex(messages, 99)).toBeNull();
    });
});

describe('resolveActivityAbeeBaselineAdvance', () => {
    it('does not shrink a resume baseline while history is still hydrating', () => {
        // resume 快照 baseline=4；hydrate 只灌到上一轮 → 绝不能改成 0/2 去扫旧 AI
        const partial = [
            human('旧问题'),
            ai('旧回答：识图结果', 'old'),
            human('上一轮问题'),
        ];
        expect(resolveActivityAbeeBaselineAdvance(4, partial)).toBeNull();
        expect(resolveActivityAbeeBaselineAdvance(4, [])).toBeNull();
    });

    it('advances baseline when optimistic human lands after submit', () => {
        const beforeHuman = [human('旧'), ai('旧答')];
        expect(resolveActivityAbeeBaselineAdvance(0, beforeHuman)).toBeNull();
        const afterHuman = [human('旧'), ai('旧答'), human('新问题')];
        expect(resolveActivityAbeeBaselineAdvance(0, afterHuman)).toBe(2);
    });
});

describe('resolveActivityAbeeBaselineAfterSettledShrink', () => {
    it('recovers when thread shrink leaves baseline past the end after loading settles', () => {
        const messages = [
            human('旧问题'),
            ai('旧回答', 'old'),
            human('新问题'),
            ai('新回答', 'new'),
        ];
        expect(resolveActivityAbeeBaselineAfterSettledShrink(99, messages, {
            isLoading: true,
            sawLoading: true,
        })).toBeNull();
        expect(resolveActivityAbeeBaselineAfterSettledShrink(99, messages, {
            isLoading: false,
            sawLoading: false,
        })).toBeNull();
        expect(resolveActivityAbeeBaselineAfterSettledShrink(99, messages, {
            isLoading: false,
            sawLoading: true,
        })).toBe(2);
    });
});

describe('extractLatestAssistantTextAfterBaseline', () => {
    it('returns empty when no ai text after baseline', () => {
        expect(extractLatestAssistantTextAfterBaseline([human('hi')], 1)).toBe('');
    });

    it('picks the last non-empty ai text in the current turn', () => {
        const messages = [
            human('旧消息'),
            human('请帮我看'),
            ai('中间叙述', 'ai-mid'),
            ai('最终回答', 'ai-final'),
        ];
        expect(extractLatestAssistantTextAfterBaseline(messages, 1)).toBe('最终回答');
    });

    it('ignores messages before the baseline', () => {
        const messages = [
            ai('旧回答', 'old'),
            human('新问题'),
            ai('新回答', 'new'),
        ];
        expect(extractLatestAssistantTextAfterBaseline(messages, 1)).toBe('新回答');
    });

    it('stays empty during resume hydrate instead of flashing previous turn text', () => {
        const partial = [
            human('旧问题'),
            ai('本轮没有新的图片上传。你之前发的那两张图片…', 'old'),
            human('上一轮'),
        ];
        // baseline 指向尚未灌入的本轮 human；绝不能回退扫到识图旧文案
        expect(extractLatestAssistantTextAfterBaseline(partial, 4)).toBe('');
        expect(resolveActivityAbeeLimenTurn(partial, 4, true)).toEqual({
            kind: 'streaming',
            assistantText: '',
        });
    });

    it('shows current turn after history catches up to the resume baseline', () => {
        const full = [
            human('旧问题'),
            ai('旧回答', 'old'),
            human('上一轮'),
            ai('上一轮答', 'prev'),
            human('@Abee 需求进度'),
            ai('当前进度如下…', 'cur'),
        ];
        expect(extractLatestAssistantTextAfterBaseline(full, 4)).toBe('当前进度如下…');
    });
});

describe('resolveActivityAbeeLimenTurn', () => {
    it('stays streaming while limen is loading', () => {
        const messages = [human('hi'), ai('思考中…')];
        expect(resolveActivityAbeeLimenTurn(messages, 0, true)).toEqual({
            kind: 'streaming',
            assistantText: '思考中…',
        });
        expect(shouldPersistActivityAbeeReply(resolveActivityAbeeLimenTurn(messages, 0, true))).toBe(false);
    });

    it('awaits user when clarification card is pending — must not persist', () => {
        const messages = [
            human('创建需求'),
            askUserAi(),
            askUserToolResult(),
        ];
        const resolution = resolveActivityAbeeLimenTurn(messages, 0, false);
        expect(resolution.kind).toBe('awaiting_user');
        if (resolution.kind !== 'awaiting_user') return;
        expect(resolution.assistantText).toBe('请完善需求信息');
        expect(resolution.clarification?.questions[0]?.question).toBe('需求标题是什么？');
        expect(resolution.writeConfirmation).toBeNull();
        expect(shouldPersistActivityAbeeReply(resolution)).toBe(false);
    });

    it('awaits user when write confirmation is pending — must not persist', () => {
        const messages = [
            human('创建需求'),
            ai('准备写入'),
            writeConfirmTool(),
        ];
        const resolution = resolveActivityAbeeLimenTurn(messages, 0, false);
        expect(resolution.kind).toBe('awaiting_user');
        if (resolution.kind !== 'awaiting_user') return;
        expect(resolution.writeConfirmation?.confirmToken).toBe('token-1');
        expect(shouldPersistActivityAbeeReply(resolution)).toBe(false);
    });

    it('awaits user for MCP_TOOL_ERROR-wrapped CONFIRM_REQUIRED object content', () => {
        const messages = [
            human('批量建 bug'),
            ai('准备授权', 'ai-grant', [{ id: 'confirm-mcp', name: 'codrive.bug.batch_grant', args: {} }]),
            mcpWrappedConfirmTool(),
        ];
        const resolution = resolveActivityAbeeLimenTurn(messages, 0, false);
        expect(resolution.kind).toBe('awaiting_user');
        if (resolution.kind !== 'awaiting_user') return;
        expect(resolution.writeConfirmation?.confirmToken).toBe('mcp-token');
        expect(resolution.writeConfirmation?.tool).toBe('codrive.bug.batch_grant');
        expect(shouldPersistActivityAbeeReply(resolution)).toBe(false);
    });

    it('stays streaming when latest AI is thinking-only without user text', () => {
        const messages = [
            human('创建一个bug，关于按钮点击不可使用'),
            thinkingOnlyAi('ai-think'),
        ];
        const resolution = resolveActivityAbeeLimenTurn(messages, 0, false);
        expect(resolution).toEqual({ kind: 'streaming', assistantText: '' });
        expect(shouldPersistActivityAbeeReply(resolution)).toBe(false);
    });

    it('stays streaming while tool_calls lack matching tool results', () => {
        const messages = [
            human('查一下'),
            {
                type: 'ai',
                id: 'ai-tools',
                content: '',
                tool_calls: [{ id: 'tc-1', name: 'bash', args: {} }],
            } as Message,
        ];
        const resolution = resolveActivityAbeeLimenTurn(messages, 0, false);
        expect(resolution.kind).toBe('streaming');
        expect(shouldPersistActivityAbeeReply(resolution)).toBe(false);
    });

    it('completes without pending cards — may persist', () => {
        const messages = [
            human('hi'),
            askUserAi(),
            askUserToolResult(),
            human('Q: 需求标题是什么？\nA: a'),
            ai('已创建需求「a」', 'ai-done'),
        ];
        const resolution = resolveActivityAbeeLimenTurn(messages, 0, false);
        expect(resolution).toEqual({
            kind: 'complete',
            assistantText: '已创建需求「a」',
        });
        expect(shouldPersistActivityAbeeReply(resolution)).toBe(true);
    });
});

describe('isActivityAbeeTurnStillOpen / messageHasThinkingWithoutText', () => {
    it('detects thinking blocks without extractable text', () => {
        expect(messageHasThinkingWithoutText([
            '',
            { type: 'thinking', thinking: '规划中', index: 0 },
        ] as unknown as Message['content'])).toBe(true);
        expect(messageHasThinkingWithoutText('最终回答')).toBe(false);
        expect(messageHasThinkingWithoutText([
            { type: 'text', text: '可见正文' },
        ] as unknown as Message['content'])).toBe(false);
    });

    it('treats empty messages and baseline past end as still open', () => {
        expect(isActivityAbeeTurnStillOpen([], 0)).toBe(true);
        expect(isActivityAbeeTurnStillOpen([human('hi')], 99)).toBe(true);
    });

    it('treats trailing tool message as still open (waiting for next AI)', () => {
        const messages = [
            human('查枚举'),
            ai('', 'ai-1', [{ id: 'tc-1', name: 'enum_list', args: {} }]),
            { type: 'tool', tool_call_id: 'tc-1', content: '{}' } as Message,
        ];
        expect(isActivityAbeeTurnStillOpen(messages, 0)).toBe(true);
    });
});

describe('shouldDeferActivityAbeeFinalize', () => {
    it('defers when resume/hydrate has no loading yet and no assistant text', () => {
        expect(shouldDeferActivityAbeeFinalize({
            sawLoading: false,
            isLoading: false,
            assistantText: '',
        })).toBe(true);
    });

    it('does not defer once assistant text is available even without sawLoading', () => {
        expect(shouldDeferActivityAbeeFinalize({
            sawLoading: false,
            isLoading: false,
            assistantText: '已回复',
        })).toBe(false);
    });

    it('does not defer empty complete after a real loading cycle when turn is closed', () => {
        expect(shouldDeferActivityAbeeFinalize({
            sawLoading: true,
            isLoading: false,
            assistantText: '',
            stillOpen: false,
            messageCount: 2,
            baselinePastEnd: false,
        })).toBe(false);
    });

    it('defers empty complete while turn is still open or messages not hydrated', () => {
        expect(shouldDeferActivityAbeeFinalize({
            sawLoading: true,
            isLoading: false,
            assistantText: '',
            stillOpen: true,
            messageCount: 3,
        })).toBe(true);
        expect(shouldDeferActivityAbeeFinalize({
            sawLoading: true,
            isLoading: false,
            assistantText: '',
            messageCount: 0,
        })).toBe(true);
        expect(shouldDeferActivityAbeeFinalize({
            sawLoading: true,
            isLoading: false,
            assistantText: '',
            messageCount: 2,
            baselinePastEnd: true,
        })).toBe(true);
    });

    it('defers while still loading', () => {
        expect(shouldDeferActivityAbeeFinalize({
            sawLoading: true,
            isLoading: true,
            assistantText: '半句',
        })).toBe(true);
    });
});
