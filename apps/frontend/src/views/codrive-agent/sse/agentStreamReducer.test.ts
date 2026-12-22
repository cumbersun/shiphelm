import assert from 'node:assert/strict';
import test from 'node:test';
import {
    agentStreamReducer,
    createInitialStreamState,
} from './agentStreamReducer';
import type { AgentStreamEvent } from '@/api/codriveAgentTypes';

function sse(event: AgentStreamEvent) {
    return { type: 'SSE' as const, event };
}

test('USER_SENT appends user, enters running and clears the previous run id', () => {
    const s0 = createInitialStreamState({
        runId: 'run_previous',
        chips: [
            {
                chip_key: 'query_progress',
                label: '查询进展',
                message: '查询进展',
                source: 'server',
            },
        ],
    });
    const s1 = agentStreamReducer(s0, {
        type: 'USER_SENT',
        text: '查询进展',
        localId: 'local_u_1',
    });
    assert.equal(s1.messages.length, 1);
    assert.equal(s1.messages[0].role, 'user');
    assert.equal(s1.uiState, 'running');
    assert.equal(s1.runId, null);
    assert.equal(s1.streamStatus, 'open');
    assert.deepEqual(s1.chips, s0.chips);
});

test('USER_SENT keeps selected user mentions on the optimistic message', () => {
    const state = agentStreamReducer(createInitialStreamState(), {
        type: 'USER_SENT',
        text: '请 @test-dev 处理',
        localId: 'local-user-mention',
        mentions: [
            {
                type: 'user',
                id: 'user-1',
                user_key: 'test-dev',
                label: '测试-DEV',
            },
        ],
    });

    assert.deepEqual(state.messages[0]?.mentions, [
        {
            type: 'user',
            id: 'user-1',
            user_key: 'test-dev',
            label: '测试-DEV',
        },
    ]);
});

test('read path keeps page chips when SSE recommends next actions', () => {
    let s = createInitialStreamState({
        chips: [
            {
                chip_key: 'query_progress',
                label: '查看进展',
                message: '查看当前需求进展',
                source: 'server',
            },
        ],
    });
    s = agentStreamReducer(s, {
        type: 'USER_SENT',
        text: '查询进展',
        localId: 'local_u_1',
    });
    s = agentStreamReducer(
        s,
        sse({
            type: 'progress',
            runId: 'run_1',
            eventId: 'e1',
            text: '正在查询需求状态',
            step: 'mcp',
        }),
    );
    assert.equal(s.progressText, '正在查询需求状态');
    assert.equal(s.runId, 'run_1');
    assert.ok(s.activeThinking);
    assert.equal(s.activeThinking!.status, 'running');
    assert.ok(s.activeThinking!.steps.length >= 1);

    s = agentStreamReducer(
        s,
        sse({
            type: 'message_delta',
            runId: 'run_1',
            eventId: 'e2',
            messageId: 'msg_ai_1',
            delta: '这个需求',
        }),
    );
    s = agentStreamReducer(
        s,
        sse({
            type: 'message_delta',
            runId: 'run_1',
            eventId: 'e3',
            messageId: 'msg_ai_1',
            delta: '卡在测试',
        }),
    );
    const ai = s.messages.find((m) => m.id === 'msg_ai_1');
    assert.ok(ai);
    assert.equal(ai!.content, '这个需求卡在测试');
    assert.equal(ai!.streaming, true);

    s = agentStreamReducer(
        s,
        sse({
            type: 'message_completed',
            runId: 'run_1',
            eventId: 'e4',
            messageId: 'msg_ai_1',
            content: '这个需求卡在测试验收，阻塞项 1 个。',
            entityList: [
                {
                    type: 'requirement',
                    id: 'REQ-A',
                    title: '支付链路重构',
                    routeKey: 'requirement_detail',
                },
            ],
        }),
    );
    assert.equal(
        s.messages.find((m) => m.id === 'msg_ai_1')!.content,
        '这个需求卡在测试验收，阻塞项 1 个。',
    );
    assert.equal(s.messages.find((m) => m.id === 'msg_ai_1')!.streaming, false);
    assert.equal(
        s.messages.find((m) => m.id === 'msg_ai_1')!.entityList?.[0]?.id,
        'REQ-A',
    );

    s = agentStreamReducer(
        s,
        sse({
            type: 'chips',
            runId: 'run_1',
            eventId: 'e5',
            chips: [
                {
                    chip_key: 'urge',
                    label: '催办',
                    message: '催办一下',
                    source: 'server',
                },
            ],
        }),
    );
    assert.equal(s.chips.length, 1);
    assert.equal(s.chips[0].chip_key, 'query_progress');

    s = agentStreamReducer(
        s,
        sse({
            type: 'run_completed',
            runId: 'run_1',
            eventId: 'e6',
            status: 'completed',
        }),
    );
    assert.equal(s.uiState, 'completed');
    assert.equal(s.streamStatus, 'closed');
    assert.equal(s.progressText, null);
});

test('confirm_required → waiting_user + pendingConfirm while preserving page chips', () => {
    let s = createInitialStreamState({
        chips: [
            {
                chip_key: 'complete_current_node',
                label: '完成当前节点',
                message: '完成当前节点',
                source: 'server',
            },
        ],
    });
    s = agentStreamReducer(s, {
        type: 'USER_SENT',
        text: '分给孙倩开发',
        localId: 'u1',
    });
    s = agentStreamReducer(
        s,
        sse({
            type: 'confirm_required',
            runId: 'run_2',
            eventId: 'e1',
            messageId: 'msg_c',
            text: '确认将开发节点分给孙倩？',
            actionId: 'act_1',
            token: 'tok_1',
            interactionId: 'tok_1',
            expiresAt: '2099-01-01T00:00:00Z',
            target: { type: 'requirement', id: 'REQ-A', title: '支付' },
        }),
    );
    assert.equal(s.uiState, 'waiting_user');
    assert.equal(s.pendingConfirm?.actionId, 'act_1');
    assert.equal(s.pendingConfirm?.token, 'tok_1');
    assert.equal(s.pendingConfirm?.interactionId, 'tok_1');
    assert.ok(s.messages.some((m) => m.kind === 'confirm'));
    assert.equal(s.chips.length, 1);
    assert.equal(s.chips[0].chip_key, 'complete_current_node');
    const confirmMsg = s.messages.find((m) => m.kind === 'confirm');
    assert.equal(confirmMsg?.targetId, 'REQ-A');
    assert.equal(confirmMsg?.targetType, 'requirement');
});

test('action_result clears pendingConfirm', () => {
    let s = createInitialStreamState({
        pendingConfirm: {
            actionId: 'act_1',
            token: 't',
            expiresAt: '2099-01-01T00:00:00Z',
            summary: 'x',
        },
        uiState: 'waiting_user',
    });
    s = agentStreamReducer(
        s,
        sse({
            type: 'action_result',
            runId: 'run_x',
            eventId: 'e1',
            messageId: 'msg_ar',
            text: '已更新',
            status: 'succeeded',
            actionId: 'act_1',
        }),
    );
    assert.equal(s.pendingConfirm, null);
    assert.ok(s.messages.some((m) => m.kind === 'action_result'));
});

test('confirmed result events with one message id render as one result card', () => {
    let s = createInitialStreamState();
    s = agentStreamReducer(
        s,
        sse({
            type: 'message_delta',
            runId: 'run_result',
            eventId: 'e1',
            messageId: 'msg_result',
            delta: '需求「支付链路重构」已创建。',
        }),
    );
    s = agentStreamReducer(
        s,
        sse({
            type: 'action_result',
            runId: 'run_result',
            eventId: 'e2',
            messageId: 'msg_result',
            text: '需求「支付链路重构」已创建。',
            status: 'succeeded',
            actionId: 'act_internal',
        }),
    );
    s = agentStreamReducer(
        s,
        sse({
            type: 'message_completed',
            runId: 'run_result',
            eventId: 'e3',
            messageId: 'msg_result',
            content: '需求「支付链路重构」已创建。',
        }),
    );

    const resultMessages = s.messages.filter((item) => item.id === 'msg_result');
    assert.equal(resultMessages.length, 1);
    assert.equal(resultMessages[0].kind, 'action_result');
    assert.equal(resultMessages[0].content, '需求「支付链路重构」已创建。');
});

test('clarification_required keeps candidates in the card without replacing page chips', () => {
    let s = createInitialStreamState({
        chips: [
            {
                chip_key: 'query_progress',
                label: '查看进展',
                message: '查看当前需求进展',
                source: 'server',
            },
        ],
    });
    s = agentStreamReducer(s, {
        type: 'USER_SENT',
        text: '分给孙倩',
        localId: 'u1',
    });
    s = agentStreamReducer(
        s,
        sse({
            type: 'clarification_required',
            runId: 'run_3',
            eventId: 'e1',
            messageId: 'msg_q',
            text: '请选择节点',
            candidates: [
                { label: 'UI', value: 'UI 节点', choiceId: 'choice_1' },
                { label: '开发', value: '开发节点', choiceId: 'choice_2' },
            ],
            interactionId: 'sel_1',
        }),
    );
    assert.equal(s.uiState, 'waiting_user');
    assert.equal(s.chips.length, 1);
    assert.equal(s.chips[0].chip_key, 'query_progress');
    const clarification = s.messages.find(
        (message) => message.kind === 'clarification',
    );
    assert.equal(clarification?.interactionId, 'sel_1');
    assert.deepEqual(clarification?.candidates, [
        { label: 'UI', value: 'UI 节点', choiceId: 'choice_1' },
        { label: '开发', value: '开发节点', choiceId: 'choice_2' },
    ]);
});

test('thread_bound updates bound fields only', () => {
    let s = createInitialStreamState();
    s = agentStreamReducer(
        s,
        sse({
            type: 'thread_bound',
            runId: 'run_4',
            eventId: 'e1',
            objectId: 'requirement_detail:REQ-B',
            pageType: 'requirement_detail',
            pageContextId: 'REQ-B',
            entity: { type: 'requirement', id: 'REQ-B', title: '新建' },
        }),
    );
    assert.equal(s.boundObjectId, 'requirement_detail:REQ-B');
    assert.equal(s.boundPageContextId, 'REQ-B');
    assert.equal(s.boundEntity?.title, '新建');
});

test('navigation_open sets navigationPending', () => {
    let s = createInitialStreamState();
    s = agentStreamReducer(
        s,
        sse({
            type: 'navigation_open',
            runId: 'run_nav',
            eventId: 'e1',
            routeKey: 'requirement_detail',
            target: { type: 'requirement', id: 'REQ-MOCK-NEW', title: '新建需求' },
            params: { id: 'REQ-MOCK-NEW' },
        }),
    );
    assert.equal(s.navigationPending?.routeKey, 'requirement_detail');
    assert.equal(s.navigationPending?.target?.id, 'REQ-MOCK-NEW');
});

test('run_completed failed records error bubble', () => {
    let s = createInitialStreamState();
    s = agentStreamReducer(s, {
        type: 'USER_SENT',
        text: 'x',
        localId: 'u1',
    });
    s = agentStreamReducer(
        s,
        sse({
            type: 'run_completed',
            runId: 'run_5',
            eventId: 'e1',
            status: 'failed',
            error: {
                code: 'MODEL_TIMEOUT',
                message: '模型超时',
                retryable: true,
            },
        }),
    );
    assert.equal(s.uiState, 'failed');
    assert.ok(
        s.messages.some(
            (m) =>
                m.kind === 'error' &&
                m.content === '本次响应超时，请重新尝试',
        ),
    );
});

test('run_completed hides provider exception details from the error bubble', () => {
    const raw =
        'Failed after 3 attempts. Last error: AI_APICallError: "服务暂时不可用"';
    const s = agentStreamReducer(
        createInitialStreamState({ uiState: 'running' }),
        sse({
            type: 'run_completed',
            runId: 'run_provider_error',
            eventId: 'e_provider_error',
            status: 'failed',
            error: {
                code: 'STREAM_ERROR',
                message: raw,
                retryable: true,
            },
        }),
    );
    const errorMessage = s.messages.find((m) => m.kind === 'error');

    assert.equal(
        errorMessage?.content,
        '智能助手服务暂时不可用，请稍后重试',
    );
    assert.equal(errorMessage?.errorCode, 'STREAM_ERROR');
    assert.doesNotMatch(errorMessage?.content ?? '', /AI_APICallError|3 attempts/);
});

test('shows the same friendly error again for a later failed run', () => {
    const first = agentStreamReducer(createInitialStreamState(), sse({
        type: 'run_completed',
        runId: 'run_first_failure',
        eventId: 'e_first_failure',
        status: 'failed',
        error: {
            code: 'PLATFORM_5XX',
            message: 'first internal failure',
            retryable: true,
        },
    }));
    const second = agentStreamReducer(first, sse({
        type: 'run_completed',
        runId: 'run_second_failure',
        eventId: 'e_second_failure',
        status: 'failed',
        error: {
            code: 'PLATFORM_5XX',
            message: 'second internal failure',
            retryable: true,
        },
    }));

    assert.equal(
        second.messages.filter((message) => message.kind === 'error').length,
        2,
    );
});

test('unknown events are no-ops', () => {
    const s0 = createInitialStreamState({ uiState: 'running', runId: 'r' });
    const s1 = agentStreamReducer(
        s0,
        sse({
            type: 'unknown',
            runId: 'r',
            eventId: 'e',
            event: 'token',
            raw: {
                event_id: 'e',
                thread_id: 't',
                run_id: 'r',
                object_id: '',
                event: 'token',
                created_at: '',
                payload: {
                    message_id: null,
                    text: null,
                    status: '',
                    data: {},
                    error: null,
                },
            },
        }),
    );
    assert.equal(s1.uiState, 'running');
    assert.equal(s1.messages.length, 0);
});

test('STREAM_ABORT leaves running and stops streaming flags', () => {
    let s = createInitialStreamState();
    s = agentStreamReducer(s, {
        type: 'USER_SENT',
        text: 'hi',
        localId: 'local_user_1',
    });
    s = agentStreamReducer(
        s,
        sse({
            type: 'message_delta',
            runId: 'r',
            eventId: 'e',
            messageId: 'm1',
            delta: 'hello',
        }),
    );
    s = agentStreamReducer(s, { type: 'STREAM_ABORT' });
    assert.equal(s.uiState, 'idle');
    assert.equal(s.messages.find((m) => m.id === 'm1')!.streaming, false);
});

test('STREAM_ABORT finalizes Thinking as cancelled instead of completed', () => {
    let s = createInitialStreamState();
    s = agentStreamReducer(s, {
        type: 'USER_SENT',
        text: '查询进展',
        localId: 'local_user_cancelled',
    });
    s = agentStreamReducer(
        s,
        sse({
            type: 'progress',
            runId: 'run_cancelled',
            eventId: 'progress_cancelled',
            text: '正在查询需求状态。',
            step: 'mcp_query_requirement',
            toolName: 'query_requirement',
            toolStatus: 'running',
        }),
    );

    s = agentStreamReducer(s, { type: 'STREAM_ABORT' });

    assert.equal(s.activeThinking?.status, 'done');
    assert.equal(s.activeThinking?.outcome, 'cancelled');
    assert.equal(s.activeThinking?.steps[0]?.toolStatus, 'cancelled');
});

test('progress builds thinking with tool steps; finalize on run_completed', () => {
    let s = createInitialStreamState();
    s = agentStreamReducer(s, {
        type: 'USER_SENT',
        text: '查询进展',
        localId: 'local_u_think',
        createdAt: '2026-07-21T00:00:00.000Z',
    });
    s = agentStreamReducer(
        s,
        sse({
            type: 'progress',
            runId: 'run_t',
            eventId: 'p1',
            text: '正在理解请求',
            step: 'intent_routing',
        }),
    );
    s = agentStreamReducer(
        s,
        sse({
            type: 'progress',
            runId: 'run_t',
            eventId: 'p2',
            text: '调用工具：查询需求',
            step: 'mcp_query_requirement',
            toolName: 'platform_get_requirement',
            toolStatus: 'running',
            detail: '读取节点',
        }),
    );
    s = agentStreamReducer(
        s,
        sse({
            type: 'progress',
            runId: 'run_t',
            eventId: 'p3',
            text: '工具完成',
            step: 'mcp_query_requirement',
            toolName: 'platform_get_requirement',
            toolStatus: 'succeeded',
        }),
    );
    assert.equal(s.activeThinking?.startedAt, '2026-07-21T00:00:00.000Z');
    assert.equal(s.activeThinking?.steps.some((x) => x.kind === 'tool'), true);
    s = agentStreamReducer(
        s,
        sse({
            type: 'message_delta',
            runId: 'run_t',
            eventId: 'd1',
            messageId: 'msg_t',
            delta: '卡在测试',
        }),
    );
    const asst = s.messages.find((m) => m.id === 'msg_t');
    assert.ok(asst?.thinking);
    assert.ok((asst!.thinking!.steps.length ?? 0) >= 2);

    s = agentStreamReducer(
        s,
        sse({
            type: 'run_completed',
            runId: 'run_t',
            eventId: 'done',
            status: 'completed',
        }),
    );
    assert.equal(s.activeThinking?.status, 'done');
    assert.ok(s.activeThinking?.completedAt);
    assert.equal(s.activeThinking?.summary, '已完成处理 · 2 个处理步骤');
    assert.doesNotMatch(s.activeThinking?.summary ?? '', /工具|调用/);
});

test('new-run Thinking never attaches to an older assistant without runId', () => {
    let s = createInitialStreamState({
        messages: [
            {
                id: 'old-assistant',
                role: 'assistant',
                content: '请确认是否继续',
                createdAt: '2026-07-21T00:00:00Z',
                kind: 'text',
            },
        ],
        uiState: 'waiting_user',
    });
    s = agentStreamReducer(s, {
        type: 'USER_SENT',
        text: '确认',
        localId: 'confirm-user',
    });
    s = agentStreamReducer(
        s,
        sse({
            type: 'progress',
            runId: 'run-confirm',
            eventId: 'confirm-progress',
            text: '正在执行确认操作',
            step: 'confirmation',
        }),
    );

    assert.equal(s.messages.find((m) => m.id === 'old-assistant')?.thinking, undefined);
    assert.equal(s.activeThinking?.runId, 'run-confirm');

    s = agentStreamReducer(
        s,
        sse({
            type: 'message_delta',
            runId: 'run-confirm',
            eventId: 'confirm-delta',
            messageId: 'new-assistant',
            delta: '操作已完成',
        }),
    );

    const currentAssistant = s.messages.find((m) => m.id === 'new-assistant');
    assert.equal(currentAssistant?.thinking?.runId, 'run-confirm');
});

test('Thinking follows clarification and repeated confirmation replies across runs', () => {
    let s = createInitialStreamState();

    s = agentStreamReducer(s, {
        type: 'USER_SENT',
        text: '创建需求',
        localId: 'user-create',
    });
    s = agentStreamReducer(s, sse({
        type: 'progress',
        runId: 'run-create',
        eventId: 'progress-create',
        text: '正在理解创建需求意图',
        step: 'intent_routing',
    }));
    s = agentStreamReducer(s, sse({
        type: 'clarification_required',
        runId: 'run-create',
        eventId: 'clarify-create',
        messageId: 'clarification-message',
        text: '请补充需求标题',
    }));

    const clarification = s.messages.find((message) => message.id === 'clarification-message');
    assert.equal(clarification?.runId, 'run-create');
    assert.equal(clarification?.thinking?.runId, 'run-create');

    s = agentStreamReducer(s, {
        type: 'USER_SENT',
        text: '标题是登录优化',
        localId: 'user-title',
    });
    s = agentStreamReducer(s, sse({
        type: 'progress',
        runId: 'run-title',
        eventId: 'progress-title',
        text: '正在整理需求信息',
        step: 'requirement_draft',
    }));
    s = agentStreamReducer(s, sse({
        type: 'confirm_required',
        runId: 'run-title',
        eventId: 'confirm-title',
        messageId: 'confirm-message',
        text: '请确认创建需求',
        actionId: 'action-create',
        token: 'confirm-token',
        expiresAt: '2026-07-21T00:05:00Z',
    }));

    const confirmation = s.messages.find((message) => message.id === 'confirm-message');
    assert.equal(confirmation?.runId, 'run-title');
    assert.equal(confirmation?.thinking?.runId, 'run-title');
    assert.equal(
        s.messages.find((message) => message.id === 'clarification-message')?.thinking?.runId,
        'run-create',
    );

    s = agentStreamReducer(s, {
        type: 'USER_SENT',
        text: '确认',
        localId: 'user-confirm',
    });
    s = agentStreamReducer(s, sse({
        type: 'progress',
        runId: 'run-action',
        eventId: 'progress-action',
        text: '正在创建需求',
        step: 'write_requirement',
    }));
    s = agentStreamReducer(s, sse({
        type: 'action_result',
        runId: 'run-action',
        eventId: 'result-action',
        messageId: 'result-message',
        text: '需求创建成功',
        actionId: 'action-create',
        status: 'succeeded',
    }));

    const result = s.messages.find((message) => message.id === 'result-message');
    assert.equal(result?.runId, 'run-action');
    assert.equal(result?.thinking?.runId, 'run-action');
});

test('ACTIVE_RUN_EXISTS rolls back local user and shows error', () => {
    let s = createInitialStreamState();
    s = agentStreamReducer(s, {
        type: 'USER_SENT',
        text: '双发测试',
        localId: 'local_user_active',
    });
    assert.equal(s.messages.some((m) => m.id === 'local_user_active'), true);
    s = agentStreamReducer(s, {
        type: 'STREAM_ERROR',
        error: {
            code: 'ACTIVE_RUN_EXISTS',
            message: '同一 thread 已有 active run',
            retryable: true,
        },
    });
    assert.equal(s.messages.some((m) => m.id === 'local_user_active'), false);
    assert.equal(s.uiState, 'idle');
    assert.equal(s.lastError?.code, 'ACTIVE_RUN_EXISTS');
    assert.ok(s.messages.some((m) => m.kind === 'error'));
});

test('run_completed ACTIVE_RUN_EXISTS also rolls back the rejected local user', () => {
    let s = createInitialStreamState();
    s = agentStreamReducer(s, {
        type: 'USER_SENT',
        text: '第二个窗口发送',
        localId: 'local_user_rejected',
    });
    s = agentStreamReducer(
        s,
        sse({
            type: 'run_completed',
            runId: 'run_unknown',
            eventId: 'evt_active',
            status: 'failed',
            error: {
                code: 'ACTIVE_RUN_EXISTS',
                message: '已有进行中的请求，请稍候再试',
                retryable: true,
            },
        }),
    );
    assert.equal(s.messages.some((m) => m.id === 'local_user_rejected'), false);
    assert.equal(s.uiState, 'idle');
    assert.equal(s.lastError?.code, 'ACTIVE_RUN_EXISTS');
    assert.ok(
        s.messages.some(
            (m) =>
                m.kind === 'error' &&
                m.content.includes('已有进行中的请求'),
        ),
    );
});
