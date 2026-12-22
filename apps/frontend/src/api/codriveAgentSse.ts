/**
 * SSE frame 解析 + 02 外壳归一化（切片 A / F 共用）
 */
import type {
    AgentChip,
    AgentError,
    AgentStreamEvent,
    PageEntity,
    SseEventType,
    SseFrameShell,
    SsePayloadBase,
} from './codriveAgentTypes';
import { normalizeAgentEntityList } from './normalizeAgentEntityList';

export async function* parseSseFrames(
    body: ReadableStream<Uint8Array>,
    signal?: AbortSignal,
): AsyncGenerator<{ event: string; data: string; id?: string }> {
    const reader = body.getReader();
    const decoder = new TextDecoder('utf-8');
    let buffer = '';
    let eventName = '';
    let dataLines: string[] = [];
    let id: string | undefined;

    const flush = (): { event: string; data: string; id?: string } | null => {
        if (dataLines.length === 0 && !eventName) {
            id = undefined;
            return null;
        }
        const frame = {
            event: eventName || 'message',
            data: dataLines.join('\n'),
            id,
        };
        eventName = '';
        dataLines = [];
        id = undefined;
        return frame;
    };

    try {
        while (true) {
            if (signal?.aborted) {
                throw new DOMException('Aborted', 'AbortError');
            }
            const { done, value } = await reader.read();
            if (done) break;
            buffer += decoder.decode(value, { stream: true });

            let nl: number;
            while ((nl = buffer.indexOf('\n')) >= 0) {
                let line = buffer.slice(0, nl);
                buffer = buffer.slice(nl + 1);
                if (line.endsWith('\r')) line = line.slice(0, -1);

                if (line === '') {
                    const frame = flush();
                    if (frame) yield frame;
                    continue;
                }
                if (line.startsWith(':')) continue; // comment / heartbeat

                const colon = line.indexOf(':');
                const field = colon === -1 ? line : line.slice(0, colon);
                let val = colon === -1 ? '' : line.slice(colon + 1);
                if (val.startsWith(' ')) val = val.slice(1);

                if (field === 'event') eventName = val;
                else if (field === 'data') dataLines.push(val);
                else if (field === 'id') id = val;
            }
        }
        if (buffer.length > 0) {
            // trailing without newline
            const line = buffer.endsWith('\r') ? buffer.slice(0, -1) : buffer;
            if (line.startsWith('data:')) {
                let val = line.slice(5);
                if (val.startsWith(' ')) val = val.slice(1);
                dataLines.push(val);
            }
        }
        const last = flush();
        if (last) yield last;
    } finally {
        reader.releaseLock();
    }
}

function asRecord(v: unknown): Record<string, unknown> {
    return v && typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, unknown>) : {};
}

function asString(v: unknown): string | undefined {
    return typeof v === 'string' ? v : undefined;
}

/** 兼容后端尚未提供业务文案时的安全工具进度提示。 */
function fallbackToolProgressText(status: string): string {
    if (status === 'failed') return '获取所需信息失败';
    if (status === 'succeeded') return '正在整理处理结果';
    return '正在获取所需信息';
}

function asError(v: unknown): AgentError | null {
    if (!v || typeof v !== 'object') return null;
    const o = v as Record<string, unknown>;
    if (typeof o.code !== 'string' || typeof o.message !== 'string') return null;
    return {
        code: o.code,
        message: o.message,
        retryable: Boolean(o.retryable),
        details: asRecord(o.details),
    };
}

export function parseSseDataJson(data: string): SseFrameShell | null {
    try {
        const raw = JSON.parse(data) as Record<string, unknown>;
        const payloadRaw = asRecord(raw.payload);
        const payload: SsePayloadBase = {
            message_id: (payloadRaw.message_id as string | null) ?? null,
            text: (payloadRaw.text as string | null) ?? null,
            status: asString(payloadRaw.status) ?? '',
            data: asRecord(payloadRaw.data),
            error: asError(payloadRaw.error),
        };
        return {
            event_id: asString(raw.event_id) ?? '',
            thread_id: asString(raw.thread_id) ?? '',
            run_id: asString(raw.run_id) ?? '',
            object_id: asString(raw.object_id) ?? '',
            event: (asString(raw.event) ?? 'message') as SseEventType | string,
            created_at: asString(raw.created_at) ?? '',
            payload,
        };
    } catch {
        return null;
    }
}

export function normalizeAgentEvent(
    frame: { event: string; data: string; id?: string },
): AgentStreamEvent | null {
    const shell = parseSseDataJson(frame.data);
    if (!shell) return null;

    // Prefer shell.event; fall back to SSE event: line
    const eventType = (shell.event || frame.event) as string;
    const { run_id: runId, event_id: eventId, object_id: objectId, payload } = shell;
    const data = payload.data;

    switch (eventType) {
        case 'progress':
            return {
                type: 'progress',
                runId,
                eventId,
                objectId,
                text: payload.text,
                step: asString(data.step),
                toolName:
                    asString(data.tool_name) ??
                    asString(data.tool) ??
                    asString(data.mcp_tool),
                toolStatus: asString(data.tool_status) ?? asString(data.status),
                detail: asString(data.detail) ?? asString(data.summary),
            };
        case 'tool_call': {
            const toolName = asString(data.tool_name);
            const toolStatus =
                payload.status ||
                asString(data.tool_status) ||
                asString(data.status) ||
                'running';
            return {
                type: 'progress',
                runId,
                eventId,
                objectId,
                text: payload.text ?? fallbackToolProgressText(toolStatus),
                step: toolName ? `tool:${toolName}` : 'tool:unknown',
                toolName,
                toolStatus,
            };
        }
        case 'message_delta':
            return {
                type: 'message_delta',
                runId,
                eventId,
                messageId: payload.message_id ?? '',
                delta: asString(data.delta) ?? payload.text ?? '',
            };
        case 'message_completed':
            return {
                type: 'message_completed',
                runId,
                eventId,
                messageId: payload.message_id ?? '',
                content: asString(data.content) ?? payload.text ?? '',
                entityList: normalizeAgentEntityList(data.entity_list),
            };
        case 'error':
            return {
                type: 'run_completed',
                runId,
                eventId,
                status: 'failed',
                error: payload.error ?? {
                    code: 'STREAM_ERROR',
                    message: payload.text || 'Codrive Agent stream failed',
                    retryable: true,
                },
            };
        case 'confirm_required': {
            const target = asRecord(data.target);
            const targetType = asString(target.type);
            const targetId = asString(target.id);
            const targetTitle = asString(target.title);
            return {
                type: 'confirm_required',
                runId,
                eventId,
                messageId: payload.message_id,
                text: payload.text,
                actionId: asString(data.action_id) ?? '',
                token: asString(data.token) ?? '',
                interactionId:
                    asString(data.interaction_id) ??
                    asString(data.token) ??
                    '',
                expiresAt: asString(data.expires_at) ?? '',
                target: targetType && (targetId || targetTitle)
                    ? {
                          type: targetType,
                          ...(targetId ? { id: targetId } : {}),
                          ...(targetTitle ? { title: targetTitle } : {}),
                      }
                    : undefined,
            };
        }
        case 'clarification_required': {
            const candidatesRaw = Array.isArray(data.candidates) ? data.candidates : [];
            const candidates = candidatesRaw
                .map((c) => {
                    const o = asRecord(c);
                    const label = asString(o.label);
                    const value = asString(o.value);
                    const choiceId = asString(o.choice_id);
                    return label && value
                        ? { label, value, ...(choiceId ? { choiceId } : {}) }
                        : null;
                })
                .filter(
                    (
                        c,
                    ): c is {
                        label: string;
                        value: string;
                        choiceId?: string;
                    } => c != null,
                );
            const missing = Array.isArray(data.missing_fields)
                ? (data.missing_fields as unknown[]).filter((x): x is string => typeof x === 'string')
                : undefined;
            return {
                type: 'clarification_required',
                runId,
                eventId,
                messageId: payload.message_id,
                text: payload.text,
                missingFields: missing,
                interactionId: asString(data.interaction_id),
                candidates: candidates.length ? candidates : undefined,
            };
        }
        case 'action_result': {
            const wrappedResult = asRecord(data.result);
            const legacyWrappedSuccess = payload.status === 'completed' && data.ok === true;
            return {
                type: 'action_result',
                runId,
                eventId,
                messageId: payload.message_id,
                text: payload.text,
                status: legacyWrappedSuccess
                    ? asString(wrappedResult.status) || 'succeeded'
                    : payload.status || asString(data.status) || 'succeeded',
                actionId:
                    asString(data.action_id) || asString(wrappedResult.action_id) || '',
                error: payload.error,
                result: legacyWrappedSuccess ? wrappedResult.result : data.result,
            };
        }
        case 'chips': {
            const chipsRaw = Array.isArray(data.chips) ? data.chips : [];
            const chips: AgentChip[] = chipsRaw.map((c) => {
                const o = asRecord(c);
                return {
                    chip_key: asString(o.chip_key),
                    label: asString(o.label) ?? '',
                    message: asString(o.message),
                    intent: asString(o.intent),
                    skill: asString(o.skill),
                    action_type: asString(o.action_type),
                    payload: asRecord(o.payload),
                    source: 'server',
                };
            });
            return { type: 'chips', runId, eventId, chips };
        }
        case 'navigation_open': {
            const target = asRecord(data.target);
            const paramsRaw = asRecord(data.params);
            const params: Record<string, string> = {};
            for (const [k, v] of Object.entries(paramsRaw)) {
                if (typeof v === 'string') params[k] = v;
            }
            return {
                type: 'navigation_open',
                runId,
                eventId,
                routeKey: asString(data.route_key) ?? '',
                target: asString(target.type) && asString(target.id)
                    ? {
                          type: asString(target.type)!,
                          id: asString(target.id)!,
                          title: asString(target.title),
                      }
                    : undefined,
                params: Object.keys(params).length ? params : undefined,
            };
        }
        case 'thread_bound': {
            const entityRaw = asRecord(data.entity);
            const entity: PageEntity | undefined =
                asString(entityRaw.type) && asString(entityRaw.id)
                    ? {
                          type: asString(entityRaw.type)!,
                          id: asString(entityRaw.id)!,
                          title: asString(entityRaw.title),
                          version: asString(entityRaw.version),
                      }
                    : undefined;
            return {
                type: 'thread_bound',
                runId,
                eventId,
                objectId: asString(data.object_id) ?? objectId,
                pageType: asString(data.page_type) ?? '',
                pageContextId: asString(data.page_context_id) ?? '',
                entity,
                text: payload.text,
            };
        }
        case 'run_completed':
            return {
                type: 'run_completed',
                runId,
                eventId,
                status: asString(data.run_status) ?? payload.status ?? 'completed',
                error: payload.error,
            };
        default:
            return {
                type: 'unknown',
                runId,
                eventId,
                event: eventType,
                raw: shell,
            };
    }
}

export function isActiveRunConflictEvent(
    event: AgentStreamEvent,
): event is Extract<AgentStreamEvent, { type: 'run_completed' }> & {
    error: AgentError;
} {
    return (
        event.type === 'run_completed' &&
        event.status === 'failed' &&
        event.error?.code === 'ACTIVE_RUN_EXISTS'
    );
}
