/**
 * Codrive Agent 会话状态（切片 D/E/F）
 * - 唯一 thread_id；历史 + 流式消息
 * - 流式归约走 agentStreamReducer（纯函数）
 * - 不生成服务端 thread_id / message_id / object_id
 */
import { create } from 'zustand';
import type {
    AgentChip,
    AgentContracts,
    AgentError,
    AgentHistoryMessage,
    AgentPendingWorkflowSummary,
    PageContext,
    PageEntity,
} from '@/api/codriveAgentTypes';
import { normalizeAgentEntityList } from '@/api/normalizeAgentEntityList';
import {
    formatAgentErrorBubble,
    mapLegacyAgentErrorMessage,
} from '../constants/agentErrorCodes';
import {
    agentStreamReducer,
    createInitialStreamState,
    type AgentStreamAction,
    type AgentStreamMessage,
    type AgentStreamState,
    type AgentUiState,
    type PendingConfirm,
    type PendingNavigation,
    type ThinkingBlock,
} from '../sse/agentStreamReducer';

export type AgentLocalMessageRole = 'user' | 'assistant';

/** UI 消息 = 流式消息视图（兼容旧字段名） */
export type AgentLocalMessage = AgentStreamMessage & {
    pageType?: string;
    pageContextId?: string;
    objectId?: string;
    /** @deprecated D5 起不再使用本地假回执 */
    localDemo?: boolean;
};

export type AgentBootstrapStatus = 'idle' | 'loading' | 'ready' | 'error';
export type AgentHistoryStatus = 'idle' | 'loading' | 'ready' | 'error';
export type AgentOlderHistoryStatus = 'idle' | 'loading' | 'error';

export type { AgentUiState, PendingConfirm, PendingNavigation, ThinkingBlock };

interface AgentSessionState {
    threadId: string | null;
    userId: string | null;
    threadCreated: boolean | null;
    contracts: AgentContracts | null;
    currentContext: PageContext | null;
    contextLabel: string | null;
    contextOverride: { context: PageContext; label: string } | null;
    boundObjectId: string | null;
    boundPageType: string | null;
    boundPageContextId: string | null;
    boundEntity: PageEntity | null;

    messages: AgentLocalMessage[];
    lastSentText: string | null;
    uiState: AgentUiState;
    progressText: string | null;
    runId: string | null;
    streamStatus: AgentStreamState['streamStatus'];
    chips: AgentChip[];
    pendingConfirm: PendingConfirm | null;
    lastError: AgentError | null;
    navigationPending: PendingNavigation | null;
    /** 当前 run Thinking（progress 轨迹） */
    activeThinking: ThinkingBlock | null;
    /** 当前页面对象上尚未完成的更新流程，只用于安全状态提示。 */
    pendingWorkflow: AgentPendingWorkflowSummary | null;

    bootstrapStatus: AgentBootstrapStatus;
    bootstrapError: string | null;
    historyStatus: AgentHistoryStatus;
    historyError: string | null;
    historyScopeKey: string | null;
    historyNextCursor: string | null;
    historyHasMore: boolean;
    historyOlderStatus: AgentOlderHistoryStatus;
    historyOlderError: string | null;

    chipsStatus: AgentHistoryStatus;
    chipsError: string | null;


    setContracts: (contracts: AgentContracts | null) => void;
    setThread: (data: {
        threadId: string;
        userId: string;
        created: boolean;
    }) => void;
    setCurrentContext: (context: PageContext, label: string) => void;
    setContextOverride: (override: { context: PageContext; label: string } | null) => void;
    clearContextOverride: (pageType: string, pageContextId: string) => void;
    setBoundObjectId: (objectId: string | null) => void;
    setBootstrapStatus: (
        status: AgentBootstrapStatus,
        error?: string | null,
    ) => void;
    setHistoryStatus: (
        status: AgentHistoryStatus,
        error?: string | null,
    ) => void;
    setHistoryOlderStatus: (
        status: AgentOlderHistoryStatus,
        error?: string | null,
        scopeKey?: string,
    ) => void;
    setChipsStatus: (
        status: AgentHistoryStatus,
        error?: string | null,
    ) => void;
    replaceMessagesFromHistory: (
        items: AgentHistoryMessage[],
        options?: {
            force?: boolean;
            scopeKey?: string;
            nextCursor?: string | null;
            pendingWorkflow?: AgentPendingWorkflowSummary | null;
        },
    ) => void;
    appendOlderMessagesFromHistory: (
        items: AgentHistoryMessage[],
        options: { scopeKey: string; nextCursor: string | null },
    ) => void;
    /** 流式状态机入口 */
    dispatchStream: (action: AgentStreamAction) => void;
    clearNavigation: () => void;
    clearMessages: () => void;
    resetSession: () => void;
}

function mapHistoryItem(item: AgentHistoryMessage): AgentLocalMessage {
    const presentation = item.presentation;
    const legacyErrorView =
        !presentation && item.role === 'assistant' && item.status === 'failed'
            ? mapLegacyAgentErrorMessage(item.content)
            : null;
    const presentationFields =
        presentation?.kind === 'confirm'
            ? {
                  kind: 'confirm' as const,
                  actionId: presentation.action_id,
                  token: presentation.token,
                  expiresAt: presentation.expires_at,
                  confirmationStatus: presentation.action_status,
              }
            : presentation?.kind === 'action_result'
              ? {
                    kind: 'action_result' as const,
                    actionId: presentation.action_id,
                    actionStatus: presentation.status,
                    errorCode: presentation.error_code,
                    errorMessage: presentation.error_message,
                }
              : item.role === 'assistant' && item.status === 'failed'
                ? {
                      kind: 'error' as const,
                      errorCode: legacyErrorView?.code,
                      errorMessage: legacyErrorView?.title,
                  }
                : { kind: 'text' as const };
    return {
        id: item.message_id,
        serverMessageId: item.message_id,
        role: item.role,
        content:
            presentation?.kind === 'action_result'
                ? presentation.text
                : legacyErrorView
                  ? formatAgentErrorBubble(legacyErrorView)
                  : item.content,
        createdAt: item.created_at,
        pageType: item.page_type,
        pageContextId: item.page_context_id,
        objectId: item.object_id,
        ...presentationFields,
        streaming: false,
        entityList: normalizeAgentEntityList(item.entity_list),
        mentions: item.mentions,
    };
}

function isPresentableHistoryItem(item: AgentHistoryMessage): boolean {
    return (
        item.role === 'user' ||
        Boolean(item.content.trim()) ||
        item.presentation !== undefined
    );
}

function pickStreamState(s: {
    messages: AgentLocalMessage[];
    uiState: AgentUiState;
    progressText: string | null;
    runId: string | null;
    streamStatus: AgentStreamState['streamStatus'];
    chips: AgentChip[];
    pendingConfirm: PendingConfirm | null;
    boundObjectId: string | null;
    boundPageType: string | null;
    boundPageContextId: string | null;
    boundEntity: PageEntity | null;
    lastError: AgentError | null;
    navigationPending: PendingNavigation | null;
    activeThinking: ThinkingBlock | null;
}): AgentStreamState {
    return {
        messages: s.messages,
        uiState: s.uiState,
        progressText: s.progressText,
        runId: s.runId,
        streamStatus: s.streamStatus,
        chips: s.chips,
        pendingConfirm: s.pendingConfirm,
        boundObjectId: s.boundObjectId,
        boundPageType: s.boundPageType,
        boundPageContextId: s.boundPageContextId,
        boundEntity: s.boundEntity,
        lastError: s.lastError,
        navigationPending: s.navigationPending,
        activeThinking: s.activeThinking,
    };
}

function applyStreamSlice(
    stream: AgentStreamState,
): Pick<
    AgentSessionState,
    | 'messages'
    | 'uiState'
    | 'progressText'
    | 'runId'
    | 'streamStatus'
    | 'chips'
    | 'pendingConfirm'
    | 'boundObjectId'
    | 'boundPageType'
    | 'boundPageContextId'
    | 'boundEntity'
    | 'lastError'
    | 'navigationPending'
    | 'activeThinking'
> {
    return {
        messages: stream.messages,
        uiState: stream.uiState,
        progressText: stream.progressText,
        runId: stream.runId,
        streamStatus: stream.streamStatus,
        chips: stream.chips,
        pendingConfirm: stream.pendingConfirm,
        boundObjectId: stream.boundObjectId,
        boundPageType: stream.boundPageType,
        boundPageContextId: stream.boundPageContextId,
        boundEntity: stream.boundEntity,
        lastError: stream.lastError,
        navigationPending: stream.navigationPending,
        activeThinking: stream.activeThinking,
    };
}

const streamInit = createInitialStreamState();

const initialState = {
    threadId: null as string | null,
    userId: null as string | null,
    threadCreated: null as boolean | null,
    contracts: null as AgentContracts | null,
    currentContext: null as PageContext | null,
    contextLabel: null as string | null,
    contextOverride: null as { context: PageContext; label: string } | null,
    boundObjectId: streamInit.boundObjectId,
    boundPageType: streamInit.boundPageType,
    boundPageContextId: streamInit.boundPageContextId,
    boundEntity: streamInit.boundEntity,
    messages: [] as AgentLocalMessage[],
    lastSentText: null as string | null,
    uiState: streamInit.uiState,
    progressText: streamInit.progressText,
    runId: streamInit.runId,
    streamStatus: streamInit.streamStatus,
    chips: streamInit.chips,
    pendingConfirm: streamInit.pendingConfirm,
    lastError: streamInit.lastError,
    navigationPending: streamInit.navigationPending,
    activeThinking: streamInit.activeThinking,
    pendingWorkflow: null as AgentPendingWorkflowSummary | null,
    bootstrapStatus: 'idle' as AgentBootstrapStatus,
    bootstrapError: null as string | null,
    historyStatus: 'idle' as AgentHistoryStatus,
    historyScopeKey: null as string | null,
    historyNextCursor: null as string | null,
    historyHasMore: false,
    historyOlderStatus: 'idle' as AgentOlderHistoryStatus,
    historyOlderError: null as string | null,
    chipsStatus: 'idle' as AgentHistoryStatus,
    chipsError: null as string | null,

    historyError: null as string | null,
};

export const useAgentSessionStore = create<AgentSessionState>((set, get) => ({
    ...initialState,

    setContracts: (contracts) => set({ contracts }),

    setThread: ({ threadId, userId, created }) =>
        set({
            threadId,
            userId,
            threadCreated: created,
        }),

    setCurrentContext: (context, label) =>
        set((state) => {
            const pageIdentityChanged =
                state.currentContext?.page_type !== context.page_type ||
                state.currentContext?.page_context_id !== context.page_context_id;
            return {
                currentContext: context,
                contextLabel: label,
                ...(pageIdentityChanged
                    ? {
                          chips: [],
                          chipsStatus: 'idle' as AgentHistoryStatus,
                          chipsError: null,
                          pendingWorkflow: null,
                      }
                    : {}),
            };
        }),

    setContextOverride: (contextOverride) => set({ contextOverride }),

    clearContextOverride: (pageType, pageContextId) =>
        set((state) => {
            const current = state.contextOverride?.context;
            if (
                current?.page_type !== pageType ||
                current.page_context_id !== pageContextId
            ) {
                return state;
            }
            return { contextOverride: null };
        }),

    setBoundObjectId: (boundObjectId) => set({ boundObjectId }),

    setBootstrapStatus: (bootstrapStatus, error) =>
        set({
            bootstrapStatus,
            bootstrapError:
                bootstrapStatus === 'error'
                    ? (error ?? '会话初始化失败')
                    : null,
        }),

    setHistoryStatus: (historyStatus, error) =>
        set({
            historyStatus,
            historyError:
                historyStatus === 'error' ? (error ?? '历史加载失败') : null,
        }),

    setHistoryOlderStatus: (historyOlderStatus, error, scopeKey) => {
        if (scopeKey && get().historyScopeKey !== scopeKey) return;
        set({
            historyOlderStatus,
            historyOlderError:
                historyOlderStatus === 'error'
                    ? (error ?? '更早消息加载失败')
                    : null,
        });
    },

    setChipsStatus: (chipsStatus, error) =>
        set({
            chipsStatus,
            chipsError:
                chipsStatus === 'error' ? (error ?? '推荐操作加载失败') : null,
        }),

    replaceMessagesFromHistory: (items, options) => {
        // 02 §8: messages list is newest-first; chat UI renders oldest-first.
        const mapped = [...items]
            .reverse()
            .filter(isPresentableHistoryItem)
            .map(mapHistoryItem);
        const { streamStatus } = get();
        // 流式进行中勿覆盖；force 用于断连回查
        if (streamStatus === 'open' && !options?.force) {
            set({
                historyStatus: 'ready',
                historyError: null,
                historyScopeKey: options?.scopeKey ?? get().historyScopeKey,
                historyNextCursor: options?.nextCursor ?? null,
                historyHasMore: Boolean(options?.nextCursor),
                historyOlderStatus: 'idle',
                historyOlderError: null,
                pendingWorkflow: options?.pendingWorkflow ?? null,
            });
            return;
        }
        // 路由切换时保留旧 Chips，待新页面 Chips 请求完成后再替换。
        set({
            messages: mapped,
            historyStatus: 'ready',
            historyError: null,
            historyScopeKey: options?.scopeKey ?? get().historyScopeKey,
            historyNextCursor: options?.nextCursor ?? null,
            historyHasMore: Boolean(options?.nextCursor),
            historyOlderStatus: 'idle',
            historyOlderError: null,
            pendingWorkflow: options?.pendingWorkflow ?? null,
        });
    },

    appendOlderMessagesFromHistory: (items, options) => {
        if (get().historyScopeKey !== options.scopeKey) return;
        const existingIds = new Set(
            get().messages.map((message) => message.serverMessageId ?? message.id),
        );
        const older = [...items]
            .reverse()
            .filter(isPresentableHistoryItem)
            .map(mapHistoryItem)
            .filter((message) => !existingIds.has(message.serverMessageId ?? message.id));
        set({
            messages: [...older, ...get().messages],
            historyNextCursor: options.nextCursor,
            historyHasMore: Boolean(options.nextCursor),
            historyOlderStatus: 'idle',
            historyOlderError: null,
        });
    },

    dispatchStream: (action) => {
        const cur = get();
        const next = agentStreamReducer(pickStreamState(cur), action);
        const patch = applyStreamSlice(next);
        if (action.type === 'USER_SENT') {
            set({ ...patch, lastSentText: action.text });
            return;
        }
        // 本轮结束后允许重发相同文案（防连点只在 running 时用 lastSent + uiState）
        if (
            action.type === 'STREAM_ERROR' ||
            action.type === 'STREAM_ABORT' ||
            (action.type === 'SSE' && action.event.type === 'run_completed')
        ) {
            set({ ...patch, lastSentText: null });
            return;
        }
        set(patch);
    },

    clearNavigation: () => set({ navigationPending: null }),

    clearMessages: () =>
        set({
            messages: [],
            lastSentText: null,
            chips: [],
            pendingConfirm: null,
            progressText: null,
            runId: null,
            uiState: 'idle',
            streamStatus: 'idle',
            lastError: null,
            navigationPending: null,
            activeThinking: null,
            boundObjectId: null,
            boundPageType: null,
            boundPageContextId: null,
            boundEntity: null,
            historyStatus: 'ready',
            historyError: null,
            historyScopeKey: null,
            historyNextCursor: null,
            historyHasMore: false,
            historyOlderStatus: 'idle',
            historyOlderError: null,
            chipsStatus: 'idle',
            chipsError: null,
        }),

    resetSession: () => set({ ...initialState, messages: [] }),
}));
