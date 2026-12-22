/**
 * Codrive Agent 会话 API（与 agentApi.ts 平台 Skill 管理分离）
 * 协议：docs/agent/orchestrator/02-前后端交互契约.md
 */
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { request } from '@/utils/request';
import {
    isActiveRunConflictEvent,
    normalizeAgentEvent,
    parseSseFrames,
} from './codriveAgentSse';
import type {
    AgentContracts,
    AgentError,
    ApiEnvelope,
    ClearMessagesData,
    EnsureThreadData,
    GetChipsBody,
    GetChipsData,
    ListMessagesData,
    ListMessagesParams,
    RecordPageContextVisitBody,
    SendMessageBody,
    StreamMessageOptions,
} from './codriveAgentTypes';

/** Orchestrator 基址；空则走与平台相同的 VITE_API_BASE_URL / 相对路径 */
const agentBase = () =>
    (import.meta.env.VITE_CODRIVE_AGENT_BASE_URL as string | undefined)?.replace(/\/$/, '') ??
    (import.meta.env.VITE_API_BASE_URL as string | undefined)?.replace(/\/$/, '') ??
    '';

function agentUrl(path: string): string {
    const p = path.startsWith('/') ? path : `/${path}`;
    return `${agentBase()}${p}`;
}

function isEnvelope<T>(v: unknown): v is ApiEnvelope<T> {
    return Boolean(v && typeof v === 'object' && 'trace_id' in (v as object));
}

function unwrapEnvelope<T>(body: unknown): T {
    if (isEnvelope<T>(body)) {
        if (body.error) {
            const err = new Error(body.error.message) as Error & { agentError?: AgentError };
            err.agentError = body.error;
            throw err;
        }
        if (body.data == null) {
            throw new Error('Empty agent response data');
        }
        return body.data;
    }
    // 兼容 request 拦截器已解包或直接返回 data
    return body as T;
}

export async function getContracts(): Promise<AgentContracts> {
    const { data } = await request.get<unknown>(agentUrl('/agent-orchestrator/agent/contracts'), {
        skipErrorToast: true,
    });
    return unwrapEnvelope<AgentContracts>(data);
}

export async function ensureThread(): Promise<EnsureThreadData> {
    const { data } = await request.post<unknown>(
        agentUrl('/agent-orchestrator/agent/threads'),
        {},
        { skipErrorToast: true },
    );
    return unwrapEnvelope<EnsureThreadData>(data);
}

export async function listMessages(
    threadId: string,
    params?: ListMessagesParams,
): Promise<ListMessagesData> {
    const { data } = await request.get<unknown>(
        agentUrl(`/agent-orchestrator/agent/threads/${encodeURIComponent(threadId)}/messages`),
        {
            params: {
                cursor: params?.cursor,
                limit: params?.limit ?? 20,
                object_id: params?.object_id,
            },
            skipErrorToast: true,
        },
    );
    return unwrapEnvelope<ListMessagesData>(data);
}

export async function clearMessages(
    threadId: string,
): Promise<ClearMessagesData> {
    const userId = useCurrentUserStore.getState().user?.userId;
    const headers: Record<string, string> = { Accept: 'application/json' };
    if (userId) headers['X-User-Id'] = userId;
    const response = await fetch(
        agentUrl(`/agent-orchestrator/agent/threads/${encodeURIComponent(threadId)}/messages`),
        {
            method: 'DELETE',
            headers,
            credentials: 'include',
        },
    );
    const body = (await response.json()) as ApiEnvelope<ClearMessagesData>;
    if (!response.ok && body.error) {
        const error = new Error(body.error.message) as Error & {
            agentError?: AgentError;
        };
        error.agentError = body.error;
        throw error;
    }
    if (!response.ok) {
        throw new Error(response.statusText || `HTTP ${response.status}`);
    }
    return unwrapEnvelope<ClearMessagesData>(body);
}

export async function cancelRun(
    threadId: string,
    runId: string,
): Promise<{ run_id: string; status: 'cancelling' | 'cancelled' }> {
    const userId = useCurrentUserStore.getState().user?.userId;
    const headers: Record<string, string> = { Accept: 'application/json' };
    if (userId) headers['X-User-Id'] = userId;
    const response = await fetch(
        agentUrl(
            `/agent-orchestrator/agent/threads/${encodeURIComponent(threadId)}/runs/${encodeURIComponent(runId)}/cancel`,
        ),
        {
            method: 'POST',
            headers,
            credentials: 'include',
        },
    );
    const body = (await response.json()) as ApiEnvelope<{
        run_id: string;
        status: 'cancelling' | 'cancelled';
    }>;
    if (!response.ok && body.error) {
        const error = new Error(body.error.message) as Error & {
            agentError?: AgentError;
        };
        error.agentError = body.error;
        throw error;
    }
    if (!response.ok) {
        throw new Error(response.statusText || `HTTP ${response.status}`);
    }
    return unwrapEnvelope(body);
}

export async function getChips(
    threadId: string,
    body: GetChipsBody,
): Promise<GetChipsData> {
    const { data } = await request.post<unknown>(
        agentUrl(`/agent-orchestrator/agent/threads/${encodeURIComponent(threadId)}/chips`),
        body,
        { headers: { Accept: 'application/json' }, skipErrorToast: true },
    );
    return unwrapEnvelope<GetChipsData>(data);
}

/** 记录用户实际进入需求详情页，和 Overlay 是否打开无关。 */
export async function recordPageContextVisit(
    threadId: string,
    body: RecordPageContextVisitBody,
): Promise<void> {
    await request.post(
        agentUrl(`/agent-orchestrator/agent/threads/${encodeURIComponent(threadId)}/context:visit`),
        body,
        { skipErrorToast: true },
    );
}

/**
 * POST .../messages:stream — 同请求消费 SSE（禁止 streamUrl 两段式）
 */
export async function streamMessage(
    threadId: string,
    body: SendMessageBody,
    options: StreamMessageOptions,
): Promise<void> {
    const url = agentUrl(
        `/agent-orchestrator/agent/threads/${encodeURIComponent(threadId)}/messages:stream`,
    );

    let res: Response;
    try {
        const userId = useCurrentUserStore.getState().user?.userId;
        const headers: Record<string, string> = {
            'Content-Type': 'application/json',
            Accept: 'text/event-stream',
        };
        if (userId) headers['X-User-Id'] = userId;
        res = await fetch(url, {
            method: 'POST',
            headers,
            credentials: 'include',
            body: JSON.stringify(body),
            signal: options.signal,
        });
    } catch (e) {
        options.onError?.(e instanceof Error ? e : new Error(String(e)));
        throw e;
    }

    if (!res.ok) {
        let agentError: AgentError | undefined;
        try {
            const json = (await res.json()) as ApiEnvelope<null>;
            if (json?.error) agentError = json.error;
        } catch {
            /* ignore */
        }
        const err =
            agentError ??
            ({
                code: res.status === 409 ? 'ACTIVE_RUN_EXISTS' : 'PLATFORM_5XX',
                message: res.statusText || `HTTP ${res.status}`,
                retryable: res.status >= 500 || res.status === 409,
            } satisfies AgentError);
        options.onError?.(agentError ?? new Error(err.message));
        const e = new Error(err.message) as Error & { agentError?: AgentError };
        e.agentError = err;
        throw e;
    }

    if (!res.body) {
        const e = new Error('SSE response body is empty');
        options.onError?.(e);
        throw e;
    }

    options.onOpen?.();

    try {
        for await (const frame of parseSseFrames(res.body, options.signal)) {
            const event = normalizeAgentEvent(frame);
            if (!event) continue;
            if (isActiveRunConflictEvent(event)) {
                options.onError?.(event.error);
                options.onDone?.();
                return;
            }
            options.onEvent(event);
            if (event.type === 'run_completed') {
                options.onDone?.();
                return;
            }
        }
        options.onDone?.();
    } catch (e) {
        if (e instanceof DOMException && e.name === 'AbortError') {
            options.onDone?.();
            return;
        }
        options.onError?.(e instanceof Error ? e : new Error(String(e)));
        throw e;
    }
}

export const codriveAgentApi = {
    getContracts,
    ensureThread,
    listMessages,
    clearMessages,
    cancelRun,
    getChips,
    streamMessage,
};

export default codriveAgentApi;
