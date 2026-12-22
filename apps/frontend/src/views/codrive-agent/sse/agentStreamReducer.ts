/**
 * SSE 事件纯函数归约（切片 F / I）
 * 输入：normalize 后的 AgentStreamEvent；不解析原始 SSE 帧。
 */
import type {
    ActionStatus,
    AgentChip,
    AgentEntityListItem,
    AgentError,
    AgentStreamEvent,
    AgentUserMention,
    PageEntity,
} from '@/api/codriveAgentTypes';
import {
    formatAgentErrorBubble,
    mapAgentError,
} from '../constants/agentErrorCodes';

export type AgentUiState =
    | 'idle'
    | 'running'
    | 'waiting_user'
    | 'completed'
    | 'failed';

export type AgentStreamMessageKind =
    | 'text'
    | 'confirm'
    | 'clarification'
    | 'action_result'
    | 'error';

export type ConfirmationDisplayStatus = ActionStatus | 'superseded';

/** progress 投影：Thinking 块内一步（含工具调用） */
export type ThinkingStepKind = 'thinking' | 'tool';

export type ThinkingStep = {
    id: string;
    runId: string;
    kind: ThinkingStepKind;
    text: string;
    step?: string;
    toolName?: string;
    toolStatus?: string;
    detail?: string;
    createdAt: string;
};

export type ThinkingOutcome = 'completed' | 'failed' | 'cancelled';

export type ThinkingBlock = {
    runId: string;
    status: 'running' | 'done';
    /** 交互态可回到 idle，但仍需保留本轮真实终态供 Thinking 展示。 */
    outcome?: ThinkingOutcome;
    steps: ThinkingStep[];
    /** 折叠标题用 */
    summary: string;
    /** 用户发送本轮请求的时间，用于展示端到端耗时 */
    startedAt?: string;
    /** 本轮结束时间；完成、失败或中止后冻结耗时 */
    completedAt?: string;
};

export type AgentStreamMessage = {
    id: string;
    role: 'user' | 'assistant';
    content: string;
    createdAt: string;
    serverMessageId?: string;
    streaming?: boolean;
    kind?: AgentStreamMessageKind;
    /** 本轮 progress 工具轨迹（ChatGPT 式 Thinking） */
    thinking?: ThinkingBlock;
    runId?: string;
    /** confirm_required */
    actionId?: string;
    token?: string;
    interactionId?: string;
    expiresAt?: string;
    /** 历史回放由后端 action 记录投影；实时流由 action_result 结算。 */
    confirmationStatus?: ConfirmationDisplayStatus;
    targetTitle?: string;
    targetType?: string;
    targetId?: string;
    /** clarification_required 内嵌候选 */
    candidates?: Array<{ label: string; value: string; choiceId?: string }>;
    /** action_result / errors */
    actionStatus?: string;
    errorCode?: string;
    errorMessage?: string;
    entityList?: AgentEntityListItem[];
    mentions?: AgentUserMention[];
};

export type PendingConfirm = {
    actionId: string;
    token: string;
    interactionId?: string;
    expiresAt: string;
    summary: string;
    targetTitle?: string;
};

export type PendingNavigation = {
    routeKey: string;
    target?: { type: string; id: string; title?: string };
    params?: Record<string, string>;
};

export type AgentStreamState = {
    messages: AgentStreamMessage[];
    uiState: AgentUiState;
    progressText: string | null;
    runId: string | null;
    streamStatus: 'idle' | 'open' | 'closed' | 'error';
    chips: AgentChip[];
    pendingConfirm: PendingConfirm | null;
    boundObjectId: string | null;
    boundPageType: string | null;
    boundPageContextId: string | null;
    boundEntity: PageEntity | null;
    lastError: AgentError | null;
    /** 组件侧 effect 消费后清空 */
    navigationPending: PendingNavigation | null;
    /**
     * 当前 run 的 Thinking 块（progress 累积，不进历史正文）
     * run 结束后仍保留至下一轮 USER_SENT 清空，供列表展示
     */
    activeThinking: ThinkingBlock | null;
};

export type AgentStreamAction =
    | {
          type: 'USER_SENT';
          text: string;
          localId: string;
          mentions?: AgentUserMention[];
          createdAt?: string;
      }
    | { type: 'STREAM_OPEN'; runHint?: string }
    | { type: 'SSE'; event: AgentStreamEvent }
    | { type: 'STREAM_ERROR'; error: AgentError | { message: string; code?: string } }
    | { type: 'STREAM_ABORT' }
    | { type: 'CLEAR_NAVIGATION' }
    | { type: 'SET_CHIPS'; chips: AgentChip[] }
    | { type: 'REPLACE_MESSAGES'; messages: AgentStreamMessage[] };

export function createInitialStreamState(
    partial?: Partial<AgentStreamState>,
): AgentStreamState {
    return {
        messages: [],
        uiState: 'idle',
        progressText: null,
        runId: null,
        streamStatus: 'idle',
        chips: [],
        pendingConfirm: null,
        boundObjectId: null,
        boundPageType: null,
        boundPageContextId: null,
        boundEntity: null,
        lastError: null,
        navigationPending: null,
        activeThinking: null,
        ...partial,
    };
}

export function agentStreamReducer(
    state: AgentStreamState,
    action: AgentStreamAction,
): AgentStreamState {
    switch (action.type) {
        case 'USER_SENT': {
            const userMsg: AgentStreamMessage = {
                id: action.localId,
                role: 'user',
                content: action.text,
                createdAt: action.createdAt ?? new Date().toISOString(),
                kind: 'text',
                mentions: action.mentions,
            };
            return {
                ...state,
                messages: [...state.messages, userMsg],
                uiState: 'running',
                progressText: null,
                // 新 runId 只能来自本轮 SSE，避免超时/停止误取消上一轮 run。
                runId: null,
                streamStatus: 'open',
                lastError: null,
                navigationPending: null,
                // 新一轮清空上一轮 Thinking（assistant 上已挂载的 thinking 保留）
                activeThinking: null,
            };
        }
        case 'STREAM_OPEN':
            return {
                ...state,
                uiState: 'running',
                streamStatus: 'open',
                lastError: null,
            };
        case 'SSE':
            return reduceSseEvent(state, action.event);
        case 'STREAM_ERROR': {
            const view = mapAgentError(action.error);
            const err: AgentError = {
                code: view.code,
                message: view.title,
                retryable: view.retryable,
                details: view.detail ? { detail: view.detail } : undefined,
            };
            const bubbleText = formatAgentErrorBubble(view);
            const stoppedMessages = state.messages.map((m) =>
                m.streaming ? { ...m, streaming: false } : m,
            );
            const doneThinking = finalizeThinking(
                state.activeThinking,
                'failed',
            );

            // ACTIVE_RUN：回滚本轮乐观 user（服务端未接受），恢复可发送
            if (view.code === 'ACTIVE_RUN_EXISTS') {
                const rolled = rollbackLastLocalUser(stoppedMessages);
                return {
                    ...state,
                    messages: [
                        ...rolled,
                        {
                            id: `err_${Date.now()}`,
                            role: 'assistant',
                            content: bubbleText,
                            createdAt: new Date().toISOString(),
                            kind: 'error',
                            errorCode: err.code,
                            errorMessage: err.message,
                        },
                    ],
                    uiState: state.pendingConfirm ? 'waiting_user' : 'idle',
                    streamStatus: 'error',
                    progressText: null,
                    lastError: err,
                };
            }

            return {
                ...state,
                uiState: 'failed',
                streamStatus: 'error',
                progressText: null,
                lastError: err,
                activeThinking: doneThinking,
                messages: [
                    ...attachThinkingToLastAssistant(
                        stoppedMessages,
                        doneThinking,
                    ),
                    {
                        id: `err_${Date.now()}`,
                        role: 'assistant',
                        content: bubbleText,
                        createdAt: new Date().toISOString(),
                        kind: 'error',
                        errorCode: err.code,
                        errorMessage: err.message,
                    },
                ],
            };
        }
        case 'STREAM_ABORT': {
            const doneThinking = finalizeThinking(
                state.activeThinking,
                'cancelled',
            );
            return {
                ...state,
                uiState:
                    state.uiState === 'running' ? 'idle' : state.uiState,
                streamStatus: 'closed',
                progressText: null,
                lastError: null,
                activeThinking: doneThinking,
                messages: attachThinkingToLastAssistant(
                    state.messages.map((m) =>
                        m.streaming ? { ...m, streaming: false } : m,
                    ),
                    doneThinking,
                ),
            };
        }
        case 'CLEAR_NAVIGATION':
            return { ...state, navigationPending: null };
        case 'SET_CHIPS':
            return { ...state, chips: action.chips };
        case 'REPLACE_MESSAGES':
            return { ...state, messages: action.messages };
        default:
            return state;
    }
}

function reduceSseEvent(
    state: AgentStreamState,
    event: AgentStreamEvent,
): AgentStreamState {
    const withRun: AgentStreamState = {
        ...state,
        runId: event.runId || state.runId,
        streamStatus: state.streamStatus === 'idle' ? 'open' : state.streamStatus,
    };

    switch (event.type) {
        case 'progress': {
            const thinking = appendProgressStep(
                withRun.activeThinking,
                event,
                findLatestUserMessageCreatedAt(withRun.messages),
            );
            return {
                ...withRun,
                uiState: 'running',
                progressText: event.text ?? withRun.progressText,
                activeThinking: thinking,
                // 若已有本轮 assistant，同步挂上 thinking 快照
                messages: attachThinkingToLastAssistant(
                    withRun.messages,
                    thinking,
                    event.runId,
                ),
            };
        }

        case 'message_delta': {
            const messageId = event.messageId || `stream_${event.runId}`;
            let messages = upsertAssistantDelta(
                withRun.messages,
                messageId,
                event.delta,
                event.runId,
            );
            messages = attachThinkingToLastAssistant(
                messages,
                withRun.activeThinking,
                event.runId,
            );
            return {
                ...withRun,
                uiState: 'running',
                messages,
            };
        }

        case 'message_completed': {
            const messageId = event.messageId || `stream_${event.runId}`;
            let messages = completeAssistantMessage(
                withRun.messages,
                messageId,
                event.content,
                event.runId,
                event.entityList,
            );
            messages = attachThinkingToLastAssistant(
                messages,
                withRun.activeThinking,
                event.runId,
            );
            return { ...withRun, messages };
        }

        case 'confirm_required': {
            const id = event.messageId || `confirm_${event.actionId || event.runId}`;
            const summary = event.text?.trim() || '请确认是否执行该操作';
            const confirmMsg: AgentStreamMessage = {
                id,
                role: 'assistant',
                content: summary,
                createdAt: new Date().toISOString(),
                runId: event.runId,
                serverMessageId: event.messageId ?? undefined,
                kind: 'confirm',
                actionId: event.actionId,
                token: event.token,
                interactionId: event.interactionId || event.token,
                expiresAt: event.expiresAt,
                targetTitle: event.target?.title,
                targetType: event.target?.type,
                targetId: event.target?.id,
            };
            return {
                ...withRun,
                uiState: 'waiting_user',
                progressText: null,
                pendingConfirm: {
                    actionId: event.actionId,
                    token: event.token,
                    interactionId: event.interactionId || event.token,
                    expiresAt: event.expiresAt,
                    summary,
                    targetTitle: event.target?.title,
                },
                messages: attachThinkingToLastAssistant(
                    appendOrReplaceById(withRun.messages, confirmMsg),
                    withRun.activeThinking,
                    event.runId,
                ),
            };
        }

        case 'clarification_required': {
            const id =
                event.messageId || `clarify_${event.runId}_${event.eventId}`;
            const text = event.text?.trim() || '请补充更多信息';
            const candidates = event.candidates ?? [];
            const clarifyMsg: AgentStreamMessage = {
                id,
                role: 'assistant',
                content: text,
                createdAt: new Date().toISOString(),
                runId: event.runId,
                serverMessageId: event.messageId ?? undefined,
                kind: 'clarification',
                interactionId: event.interactionId,
                candidates,
            };
            return {
                ...withRun,
                uiState: 'waiting_user',
                progressText: null,
                messages: attachThinkingToLastAssistant(
                    appendOrReplaceById(withRun.messages, clarifyMsg),
                    withRun.activeThinking,
                    event.runId,
                ),
            };
        }

        case 'action_result': {
            const id =
                event.messageId ||
                `action_${event.actionId || event.runId}_${event.eventId}`;
            const status = event.status;
            const text =
                event.text?.trim() ||
                (status === 'succeeded'
                    ? '操作已完成'
                    : status === 'cancelled'
                      ? '已取消'
                      : event.error?.message || '操作失败');
            const resultMsg: AgentStreamMessage = {
                id,
                role: 'assistant',
                content: text,
                createdAt: new Date().toISOString(),
                runId: event.runId,
                serverMessageId: event.messageId ?? undefined,
                kind: 'action_result',
                actionId: event.actionId,
                actionStatus: status,
                errorCode: event.error?.code,
                errorMessage: event.error?.message,
            };
            return {
                ...withRun,
                pendingConfirm: null,
                lastError:
                    status === 'failed' || status === 'cancelled'
                        ? event.error ?? null
                        : withRun.lastError,
                messages: attachThinkingToLastAssistant(
                    appendOrReplaceById(withRun.messages, resultMsg),
                    withRun.activeThinking,
                    event.runId,
                ),
            };
        }

        case 'chips':
            // 执行后的推荐暂不展示；保留 POST /chips 加载的页面固定 Chips。
            return withRun;

        case 'navigation_open':
            return {
                ...withRun,
                navigationPending: {
                    routeKey: event.routeKey,
                    target: event.target,
                    params: event.params,
                },
            };

        case 'thread_bound':
            return {
                ...withRun,
                boundObjectId: event.objectId || withRun.boundObjectId,
                boundPageType: event.pageType || withRun.boundPageType,
                boundPageContextId:
                    event.pageContextId || withRun.boundPageContextId,
                boundEntity: event.entity ?? withRun.boundEntity,
            };

        case 'run_completed': {
            if (event.error?.code === 'ACTIVE_RUN_EXISTS') {
                return agentStreamReducer(withRun, {
                    type: 'STREAM_ERROR',
                    error: event.error,
                });
            }
            const status = mapRunStatusToUi(event.status);
            const doneThinking = finalizeThinking(
                withRun.activeThinking,
                mapRunStatusToThinkingOutcome(event.status),
            );
            const messages = attachThinkingToLastAssistant(
                withRun.messages.map((m) =>
                    m.streaming ? { ...m, streaming: false } : m,
                ),
                doneThinking,
                event.runId,
            );
            const failedErrorView =
                status === 'failed' && event.error
                    ? mapAgentError(event.error)
                    : null;
            const normalizedError = failedErrorView
                ? {
                      code: failedErrorView.code,
                      message: failedErrorView.title,
                      retryable: failedErrorView.retryable,
                      details: failedErrorView.detail
                          ? { detail: failedErrorView.detail }
                          : undefined,
                  }
                : event.error;
            let next: AgentStreamState = {
                ...withRun,
                uiState: status,
                progressText: null,
                streamStatus: 'closed',
                activeThinking: doneThinking,
                messages,
                lastError: normalizedError ?? withRun.lastError,
            };
            if (failedErrorView && event.error) {
                const bubbleText = formatAgentErrorBubble(failedErrorView);
                const hasErrBubble = messages.some(
                    (m) =>
                        m.kind === 'error' &&
                        m.runId === event.runId &&
                        m.errorCode === event.error?.code,
                );
                if (!hasErrBubble) {
                    next = {
                        ...next,
                        messages: [
                            ...messages,
                            {
                                id: `run_err_${event.runId}`,
                                role: 'assistant',
                                content: bubbleText,
                                createdAt: new Date().toISOString(),
                                runId: event.runId,
                                kind: 'error',
                                errorCode: event.error.code,
                                errorMessage: failedErrorView.title,
                            },
                        ],
                    };
                }
            }
            if (status !== 'waiting_user') {
                next = { ...next, pendingConfirm: null };
            }
            return next;
        }

        case 'unknown':
            // 忽略自创/未知事件，不破坏会话
            return withRun;

        default:
            return withRun;
    }
}

function mapRunStatusToUi(status: string): AgentUiState {
    switch (status) {
        case 'waiting_user':
            return 'waiting_user';
        case 'failed':
            return 'failed';
        case 'cancelled':
            return 'idle';
        case 'completed':
            return 'completed';
        case 'running':
            return 'running';
        default:
            return 'completed';
    }
}

function mapRunStatusToThinkingOutcome(status: string): ThinkingOutcome {
    if (status === 'failed') return 'failed';
    if (status === 'cancelled') return 'cancelled';
    return 'completed';
}

function upsertAssistantDelta(
    messages: AgentStreamMessage[],
    messageId: string,
    delta: string,
    runId?: string,
): AgentStreamMessage[] {
    const idx = findMessageIndex(messages, messageId);
    if (idx >= 0) {
        const prev = messages[idx];
        const next = [...messages];
        next[idx] = {
            ...prev,
            content: prev.content + (delta || ''),
            streaming: true,
            serverMessageId: messageId,
            kind: prev.kind ?? 'text',
            runId: prev.runId ?? runId,
        };
        return next;
    }
    return [
        ...messages,
        {
            id: messageId,
            role: 'assistant',
            content: delta || '',
            createdAt: new Date().toISOString(),
            serverMessageId: messageId,
            streaming: true,
            kind: 'text',
            runId,
        },
    ];
}

function completeAssistantMessage(
    messages: AgentStreamMessage[],
    messageId: string,
    content: string,
    runId?: string,
    entityList?: AgentEntityListItem[],
): AgentStreamMessage[] {
    const idx = findMessageIndex(messages, messageId);
    if (idx >= 0) {
        const prev = messages[idx];
        const next = [...messages];
        next[idx] = {
            ...prev,
            content: content || prev.content,
            streaming: false,
            serverMessageId: messageId,
            kind: prev.kind ?? 'text',
            runId: prev.runId ?? runId,
            entityList: entityList?.length ? entityList : prev.entityList,
        };
        return next;
    }
    if (!content) return messages;
    return [
        ...messages,
        {
            id: messageId,
            role: 'assistant',
            content,
            createdAt: new Date().toISOString(),
            serverMessageId: messageId,
            streaming: false,
            kind: 'text',
            runId,
            ...(entityList?.length ? { entityList } : {}),
        },
    ];
}

function inferStepKind(
    step?: string,
    toolName?: string,
): ThinkingStepKind {
    if (toolName) return 'tool';
    if (!step) return 'thinking';
    if (/^mcp_|tool|call|query_|write_|read_/i.test(step)) return 'tool';
    return 'thinking';
}

function buildThinkingSummary(steps: ThinkingStep[], status: 'running' | 'done'): string {
    if (status === 'running') {
        const last = steps[steps.length - 1];
        return last?.text || '处理中…';
    }
    if (steps.length > 0) return `已完成处理 · ${steps.length} 个处理步骤`;
    return '已完成处理';
}

function appendProgressStep(
    current: ThinkingBlock | null,
    event: Extract<AgentStreamEvent, { type: 'progress' }>,
    requestStartedAt?: string,
): ThinkingBlock {
    const text = event.text?.trim() || event.step || '处理中…';
    const step: ThinkingStep = {
        id: event.eventId || `prog_${Date.now()}_${Math.random().toString(36).slice(2, 7)}`,
        runId: event.runId,
        kind: inferStepKind(event.step, event.toolName),
        text,
        step: event.step,
        toolName:
            event.toolName ||
            (event.step && /^mcp_/.test(event.step) ? event.step : undefined),
        toolStatus: event.toolStatus || 'running',
        detail: event.detail,
        createdAt: new Date().toISOString(),
    };

    if (!current || current.runId !== event.runId) {
        const steps = [step];
        return {
            runId: event.runId,
            status: 'running',
            steps,
            summary: buildThinkingSummary(steps, 'running'),
            startedAt: requestStartedAt ?? step.createdAt,
        };
    }

    // 同 step/tool 更新状态，避免重复堆叠
    const prevIdx = current.steps.findIndex(
        (s) =>
            (event.step && s.step === event.step) ||
            (event.toolName && s.toolName === event.toolName && s.toolStatus === 'running'),
    );
    let steps: ThinkingStep[];
    if (prevIdx >= 0 && (event.toolStatus === 'succeeded' || event.toolStatus === 'failed')) {
        steps = current.steps.map((s, i) =>
            i === prevIdx
                ? {
                      ...s,
                      text: text || s.text,
                      toolStatus: event.toolStatus,
                      detail: event.detail ?? s.detail,
                  }
                : s,
        );
    } else {
        steps = [...current.steps, step];
    }

    return {
        runId: event.runId,
        status: 'running',
        steps,
        summary: buildThinkingSummary(steps, 'running'),
        startedAt:
            current.startedAt ??
            requestStartedAt ??
            current.steps[0]?.createdAt ??
            step.createdAt,
    };
}

function findLatestUserMessageCreatedAt(
    messages: AgentStreamMessage[],
): string | undefined {
    for (let index = messages.length - 1; index >= 0; index -= 1) {
        if (messages[index].role === 'user') return messages[index].createdAt;
    }

    return undefined;
}

function finalizeThinking(
    block: ThinkingBlock | null,
    outcome: ThinkingOutcome,
): ThinkingBlock | null {
    if (!block) return null;
    const terminalToolStatus =
        outcome === 'completed'
            ? 'succeeded'
            : outcome === 'failed'
              ? 'failed'
              : 'cancelled';
    return {
        ...block,
        status: 'done',
        outcome,
        summary: buildThinkingSummary(block.steps, 'done'),
        completedAt: block.completedAt ?? new Date().toISOString(),
        steps: block.steps.map((s) =>
            s.toolStatus === 'running'
                ? { ...s, toolStatus: terminalToolStatus }
                : s,
        ),
    };
}

function attachThinkingToLastAssistant(
    messages: AgentStreamMessage[],
    thinking: ThinkingBlock | null,
    runId?: string,
): AgentStreamMessage[] {
    if (!thinking || thinking.steps.length === 0) return messages;
    const targetRunId = runId || thinking.runId;
    const next = messages.map((message) =>
        message.thinking?.runId === targetRunId
            ? { ...message, thinking: undefined }
            : message,
    );
    for (let i = next.length - 1; i >= 0; i--) {
        const m = next[i];
        if (m.role !== 'assistant') continue;
        if (!targetRunId || m.runId !== targetRunId) continue;
        next[i] = {
            ...m,
            thinking,
        };
        return next;
    }
    return messages;
}

function findMessageIndex(
    messages: AgentStreamMessage[],
    messageId: string,
): number {
    return messages.findIndex(
        (m) => m.id === messageId || m.serverMessageId === messageId,
    );
}

function appendOrReplaceById(
    messages: AgentStreamMessage[],
    msg: AgentStreamMessage,
): AgentStreamMessage[] {
    const idx = findMessageIndex(messages, msg.id);
    if (idx < 0 && msg.serverMessageId) {
        const byServer = findMessageIndex(messages, msg.serverMessageId);
        if (byServer >= 0) {
            const next = [...messages];
            next[byServer] = { ...messages[byServer], ...msg };
            return next;
        }
    }
    if (idx >= 0) {
        const next = [...messages];
        next[idx] = { ...messages[idx], ...msg };
        return next;
    }
    return [...messages, msg];
}

/** 回滚最近一条 local_user_* 乐观消息（ACTIVE_RUN 等服务端未接单场景） */
function rollbackLastLocalUser(
    messages: AgentStreamMessage[],
): AgentStreamMessage[] {
    for (let i = messages.length - 1; i >= 0; i--) {
        const m = messages[i];
        if (m.role === 'user' && m.id.startsWith('local_user_')) {
            return [...messages.slice(0, i), ...messages.slice(i + 1)];
        }
    }
    return messages;
}
