import { Injectable, Logger, Optional } from '@nestjs/common';
import { getBackendCredentialToken, getUserContext } from '../auth/user-context';
import { AppConfigService } from '../config/config.service';
import {
    formatBackendLog,
    type BackendLogInput,
} from '../observability/compact-log';
import {
    AgentApiError,
    normalizeAgentErrorCode,
    type AgentErrorCode,
} from './agent-api-error';
import { getToolCallContext } from '../mcp/tool-call-context';
import { McpMetricsService } from '../observability/mcp-metrics.service';
import { continueTraceId, formatTraceparent } from '../observability/traceparent';

export interface AgentRequestOptions {
    actionId?: string;
    /** 仅用于最终写请求：网络失败时无法确认动作是否已落库。 */
    deliveryMayHaveOccurred?: boolean;
    /**
     * Context HTTP-first 路由只接受平台用户登录态，不接受 MCP 内部渠道凭证。
     * 其他现有 Agent 私有路由保持默认 include。
     */
    serviceCredential?: 'include' | 'omit';
    signal?: AbortSignal;
}

export interface AgentApiReadiness {
    ready: boolean;
    backendReachable: boolean;
    serviceCredentialConfigured: boolean;
    serviceCredentialVerified: boolean;
}

interface AgentSessionValidationPayload {
    user_id: string;
    auth_mode?: 'platform_session' | 'api_credential';
    credential_id?: string;
    personal_credential?: boolean;
    scopes?: string[];
    // 用例管理能力位（§4.0-5）；可能为 null = 未放量。
    case_capabilities?: { enabled?: boolean; available_business_ids?: string[] } | null;
}

export interface NormalizedSession {
    personalCredential?: boolean;
    userId: string;
    authMode: 'platform_session' | 'api_credential';
    credentialId?: string;
    scopes: string[];
    /** case_capabilities.enabled；字段缺失/为 null 一律按未放量处理。 */
    caseCapabilitiesEnabled: boolean;
}

interface BackendEnvelope<T = unknown> {
    code?: unknown;
    message?: unknown;
    data?: T;
}

const BACKEND_WRAPPER_KEYS = new Set(['code', 'message', 'data']);

@Injectable()
export class AgentApiClient {
    private readonly logger = new Logger(AgentApiClient.name);
    private readonly baseUrl: string;
    private readonly timeoutMs: number;
    private readonly maxResponseBytes: number;
    private readonly serviceToken: string;
    private readonly logStartEvents: boolean;

    constructor(config: AppConfigService, @Optional() private readonly metrics?: McpMetricsService) {
        this.baseUrl = config.backendApiUrl;
        this.timeoutMs = config.backendTimeoutMs;
        this.maxResponseBytes = config.backendMaxResponseBytes ?? 10 * 1024 * 1024;
        this.serviceToken = config.backendMcpServiceToken;
        this.logStartEvents = config.mcpLogStartEvents;
    }

    private debug(input: BackendLogInput): void {
        try {
            this.logger.debug(formatBackendLog(input));
        } catch {
            // Observability must never change the backend request outcome.
        }
    }

    async checkReadiness(): Promise<AgentApiReadiness> {
        const serviceCredentialConfigured = this.serviceToken.trim() !== '';
        let backendReachable = false;
        let serviceCredentialVerified = false;
        try {
            const response = await fetch(new URL('/api/agent/health/ready', this.baseUrl).toString(), {
                method: 'GET',
                headers: {
                    Accept: 'application/json',
                    ...(serviceCredentialConfigured
                        ? { 'X-MCP-Service-Token': this.serviceToken }
                        : {}),
                },
                redirect: 'error',
                signal: AbortSignal.timeout(Math.min(this.timeoutMs, 3_000)),
            });
            try {
                await response.body?.cancel();
            } catch {
                // Readiness depends on the response status; body cleanup is best effort.
            }
            backendReachable = response.status < 500;
            serviceCredentialVerified = serviceCredentialConfigured && response.ok;
        } catch {
            backendReachable = false;
        }
        return {
            ready: backendReachable && serviceCredentialVerified,
            backendReachable,
            serviceCredentialConfigured,
            serviceCredentialVerified,
        };
    }

    async isReady(): Promise<boolean> {
        return (await this.checkReadiness()).ready;
    }

    async validateCurrentSession(): Promise<NormalizedSession> {
        const value = await this.request<AgentSessionValidationPayload>('GET', '/api/agent/session');
        const userId = typeof value?.user_id === 'string' ? value.user_id.trim() : '';
        if (!userId) {
            throw new AgentApiError('AUTH_REQUIRED', 'authentication is required', 401);
        }
        const authMode = value?.auth_mode === 'api_credential' ? 'api_credential' : 'platform_session';
        const credentialId = typeof value?.credential_id === 'string' && value.credential_id.trim()
            ? value.credential_id.trim()
            : undefined;
        const scopes = Array.isArray(value?.scopes)
            ? value.scopes.filter((scope): scope is string => typeof scope === 'string' && scope.trim().length > 0)
            : [];
        const caseCapabilitiesEnabled = value?.case_capabilities?.enabled === true;
        return { userId, authMode, credentialId, scopes, caseCapabilitiesEnabled, ...(value?.personal_credential ? { personalCredential: true } : {}) };
    }

    async request<T>(
        method: 'GET' | 'POST' | 'PATCH' | 'DELETE',
        path: string,
        body?: unknown,
        options: AgentRequestOptions = {},
    ): Promise<T> {
        const context = getUserContext();
        const backendCredential = getBackendCredentialToken(context);
        if (!context || !backendCredential) {
            throw new AgentApiError('AUTH_REQUIRED', 'authentication is required', 401);
        }

        const startedAt = Date.now();
        const logContext = {
            requestId: context.requestId,
            runId: context.runId,
            clientId: context.clientId,
            actionId: options.actionId,
            ...(['/api/agent/abee-daily-summaries', '/api/agent/abee-todos'].includes(path.split(/[?#]/, 1)[0] ?? '')
                ? { larkMessageIdPresent: Boolean(context.larkMessageId) }
                : {}),
        };
        if (this.logStartEvents) {
            this.debug({
                phase: 'start',
                method,
                path,
                ...logContext,
            });
        }
        let httpStatus: number | undefined;
        let requestDispatched = false;
        let timeoutSignal: AbortSignal | undefined;
        let callerSignal: AbortSignal | undefined;

        try {
            const headers: Record<string, string> = {
                Accept: 'application/json',
                Authorization: `Bearer ${backendCredential}`,
                'Content-Type': 'application/json',
                'X-Request-ID': context.requestId,
            };
            if (options.serviceCredential !== 'omit') {
                headers['X-MCP-Service-Token'] = this.serviceToken;
                const callID = getToolCallContext()?.statsCallId;
                if (callID) headers['X-MCP-Statistics-Call'] = callID;
            }
            // P1a：把管道注入的当前空间透传给 backend。backend 优先用它，
            // **取不到则回退模型入参**——前端/limen 未上线时行为与改造前完全一致（零风险）。
            // limen 源码 system_mcp_call_context.py 明确：缺变量时记 warning 并跳过该出站键，
            // 不报错。所以这里必须容忍 header 缺席，不能设计成强依赖。
            if (context.spaceId) headers['X-Codrive-Space-Id'] = context.spaceId;
            if (context.larkMessageId) headers['X-Codrive-Lark-Message-Id'] = context.larkMessageId;
            if (context.clientId) headers['X-MCP-Client-ID'] = context.clientId;
            if (context.runId) headers['X-Agent-Run-ID'] = context.runId;
            // 有上一跳的 trace 就沿用。没有时，32 位 hex 的 turnId 也要写成 traceparent，
            // Go 的 OTel 不看 X-Gate-Trace-Id。
            const trace = context.trace ?? continueTraceId(context.turnId);
            if (trace) {
                headers.traceparent = formatTraceparent(trace);
                headers['X-Gate-Trace-Id'] = trace.traceId;
            }

            const requestUrl = new URL(path, this.baseUrl).toString();
            const requestBody = body === undefined ? undefined : JSON.stringify(body);
            timeoutSignal = AbortSignal.timeout(this.timeoutMs);
            callerSignal = options.signal ?? getToolCallContext()?.signal;
            const signal = combineAbortSignals(timeoutSignal, callerSignal);
            if (callerSignal?.aborted) {
                const cancellation = new Error('request cancelled before dispatch');
                cancellation.name = 'AbortError';
                throw cancellation;
            }
            requestDispatched = true;
            const response = await fetch(requestUrl, {
                method,
                headers,
                body: requestBody,
                redirect: 'error',
                signal,
            });
            httpStatus = response.status;
            let payload: BackendEnvelope;
            try {
                payload = await parseEnvelope(response, this.maxResponseBytes);
            } catch (error) {
                const confirmedActionId = response.headers?.get?.('x-agent-action-id')?.trim();
                const actionResultIsQueryable = options.actionId !== undefined
                    && confirmedActionId === options.actionId;
                const deliveryUnknown = options.deliveryMayHaveOccurred
                    && (response.ok || response.status >= 500 || actionResultIsQueryable);
                const responseTooLarge = error instanceof RangeError;
                const code: AgentErrorCode = deliveryUnknown
                    ? 'DELIVERY_STATUS_UNKNOWN'
                    : responseTooLarge
                        ? 'RESPONSE_TOO_LARGE'
                        : response.ok
                        ? 'INTERNAL_ERROR'
                        : normalizeAgentErrorCode(undefined, response.status);
                throw new AgentApiError(
                    code,
                    code === 'DELIVERY_STATUS_UNKNOWN'
                        ? 'action result is temporarily unavailable; query codrive.action.result'
                        : code === 'RESPONSE_TOO_LARGE'
                            ? `Agent API ${method} ${path} response exceeds the configured size limit`
                            : code === 'INTERNAL_ERROR'
                            ? `Agent API ${method} ${path} returned an invalid response: ${errorMessage(error)}`
                            : `Agent API ${method} ${path} failed`,
                    response.status,
                    { cause: errorMessage(error) },
                    code === 'DELIVERY_STATUS_UNKNOWN' ? options.actionId : undefined,
                );
            }
            if (!response.ok) {
                const code = normalizeAgentErrorCode(payload.code, response.status);
                const confirmedActionId = response.headers?.get?.('x-agent-action-id')?.trim();
                const queryableActionId = confirmedActionId === options.actionId
                    ? options.actionId
                    : undefined;
                throw new AgentApiError(
                    code,
                    backendErrorMessage(payload.message)
                        || `Agent API ${method} ${path} failed with HTTP ${response.status}`,
                    response.status,
                    backendErrorDetails(code, payload),
                    queryableActionId,
                );
            }

            const value = unwrapSuccessfulBackendValue<T>(payload);
            const businessErrorCode = businessFailureErrorCode(value);
            const requestStatus = businessErrorCode !== undefined || isBusinessFailure(value)
                ? 'failed'
                : 'succeeded';
            this.debug({
                phase: 'finish',
                method,
                path,
                ...logContext,
                status: requestStatus,
                httpStatus,
                durationMs: Math.max(0, Date.now() - startedAt),
                errorCode: businessErrorCode,
            });
            this.metrics?.recordBackend(
                method,
                path,
                requestStatus,
                Math.max(0, Date.now() - startedAt),
                businessErrorCode,
            );
            return value;
        } catch (error) {
            const deliveryUnknown = options.deliveryMayHaveOccurred && requestDispatched;
            const transportCode = classifyTransportError(
                error,
                requestDispatched,
                timeoutSignal,
                callerSignal,
            );
            const mapped = error instanceof AgentApiError
                ? error
                : new AgentApiError(
                    deliveryUnknown
                        ? 'DELIVERY_STATUS_UNKNOWN'
                        : transportCode,
                    deliveryUnknown
                        ? 'action result is temporarily unavailable; query codrive.action.result'
                        : transportErrorMessage(transportCode, method, path, error),
                    transportErrorStatus(transportCode),
                    { cause: errorMessage(error) },
                    deliveryUnknown ? options.actionId : undefined,
                );
            this.debug({
                phase: 'finish',
                method,
                path,
                ...logContext,
                status: error instanceof AgentApiError || !requestDispatched ? 'failed' : 'unavailable',
                httpStatus,
                durationMs: Math.max(0, Date.now() - startedAt),
                errorCode: mapped.code,
            });
            this.metrics?.recordBackend(
                method,
                path,
                error instanceof AgentApiError || !requestDispatched ? 'failed' : 'unavailable',
                Math.max(0, Date.now() - startedAt),
                mapped.code,
            );
            throw mapped;
        }
    }
}

function unwrapSuccessfulBackendValue<T>(
    payload: BackendEnvelope,
): T {
    if (!Object.prototype.hasOwnProperty.call(payload, 'data')) return payload as T;
    if (payload.data !== null && payload.data !== undefined) return payload.data as T;
    if (Object.keys(payload).some((key) => !BACKEND_WRAPPER_KEYS.has(key))) return payload as T;
    return payload.data as T;
}

function backendErrorDetails(code: AgentErrorCode, payload: BackendEnvelope): unknown {
    if (code === 'VALIDATION_FAILED') return backendValidationDetails(payload);
    if (payload.data !== undefined && payload.data !== null) return payload.data;
    return null;
}

function backendValidationDetails(payload: BackendEnvelope): unknown {
    // Backend data is already the public Agent API error-detail contract. Keep
    // the complete value so future fields are not reduced to a locally chosen
    // `issues` projection. Only synthesize details when the backend sent none.
    if (payload.data !== undefined && payload.data !== null) return payload.data;

    const reason = backendValidationReason(payload.message);
    if (!reason) return null;
    const path = inferBackendValidationPath(reason);
    return [{
        code: 'backend_validation',
        message: reason,
        ...(path.length > 0 ? { path } : {}),
    }];
}

function backendValidationReason(message: unknown): string | null {
    if (typeof message !== 'string') return null;
    const reason = message.trim()
        .replace(/^agent request validation failed:\s*/i, '')
        .replace(/^invalid action id:\s*/i, '');
    if (!reason) return null;
    return Array.from(reason).slice(0, 1000).join('');
}

function inferBackendValidationPath(reason: string): Array<string | number> {
    const indexed = reason.match(/^([a-z][a-z0-9_]*)(.*?)(?:\s|$)/i);
    if (indexed?.[1] === 'members') {
        const path: Array<string | number> = ['members'];
        for (const token of indexed[2].matchAll(/\[(\d+)\]|\.([a-z][a-z0-9_]*)/gi)) {
            path.push(token[1] === undefined ? token[2] : Number(token[1]));
        }
        return path;
    }

    const explicit = reason.match(/^([a-z][a-z0-9_]*(?:_id|_ids|_at|_from|_to|_go_live)|title|description|priority|query|entity_types|limit)(?:\s|\[|$)/i);
    if (explicit) return [explicit[1]];
    if (/^requirement template\b/i.test(reason) || /^template\b/i.test(reason)) return ['template_id'];
    if (/^project\b/i.test(reason)) return ['project_id'];
    if (/^space\b/i.test(reason)) return ['space_id'];
    if (/^business\b/i.test(reason)) return ['business_id'];
    return [];
}

function combineAbortSignals(timeout: AbortSignal, caller?: AbortSignal): AbortSignal {
    if (!caller) return timeout;
    return AbortSignal.any([timeout, caller]);
}

function classifyTransportError(
    error: unknown,
    requestDispatched: boolean,
    timeoutSignal?: AbortSignal,
    callerSignal?: AbortSignal,
): AgentErrorCode {
    if (callerSignal?.aborted) return 'REQUEST_CANCELLED';
    if (!requestDispatched) return 'INTERNAL_ERROR';
    if (timeoutSignal?.aborted) return 'MCP_TIMEOUT';
    if (errorName(error) === 'TimeoutError') return 'MCP_TIMEOUT';
    if (errorName(error) === 'AbortError') return 'REQUEST_CANCELLED';
    return 'BACKEND_UNAVAILABLE';
}

function transportErrorStatus(code: AgentErrorCode): number {
    if (code === 'MCP_TIMEOUT') return 504;
    if (code === 'REQUEST_CANCELLED') return 499;
    if (code === 'BACKEND_UNAVAILABLE') return 503;
    return 500;
}

function transportErrorMessage(
    code: AgentErrorCode,
    method: string,
    path: string,
    error: unknown,
): string {
    if (code === 'MCP_TIMEOUT') return `Agent API ${method} ${path} timed out`;
    if (code === 'REQUEST_CANCELLED') return `Agent API ${method} ${path} was cancelled`;
    return `Agent API request failed: ${errorMessage(error)}`;
}

function errorName(error: unknown): string {
    return error instanceof Error ? error.name : '';
}

async function parseEnvelope(response: Response, maxBytes: number): Promise<BackendEnvelope> {
    const contentLength = Number(response.headers?.get?.('content-length'));
    if (Number.isFinite(contentLength) && contentLength > maxBytes) {
        throw new RangeError('Agent API response exceeds configured size limit');
    }
    const payload: unknown = response.body && typeof response.body.getReader === 'function'
        ? JSON.parse(await readResponseText(response.body, maxBytes))
        : await response.json();
    if (!payload || typeof payload !== 'object' || Array.isArray(payload)) {
        throw new TypeError('Agent API returned a non-object JSON envelope');
    }
    return payload as BackendEnvelope;
}

export async function readResponseText(body: ReadableStream<Uint8Array>, maxBytes: number): Promise<string> {
    const reader = body.getReader();
    const chunks: Uint8Array[] = [];
    let total = 0;
    try {
        while (true) {
            const { done, value } = await reader.read();
            if (done) break;
            if (!value) continue;
            total += value.byteLength;
            if (total > maxBytes) {
                await reader.cancel('response size limit exceeded');
                throw new RangeError('Agent API response exceeds configured size limit');
            }
            chunks.push(value);
        }
    } finally {
        reader.releaseLock();
    }
    return Buffer.concat(chunks.map((chunk) => Buffer.from(chunk))).toString('utf8');
}

function errorMessage(error: unknown): string {
    return error instanceof Error ? error.message : String(error);
}

function backendErrorMessage(message: unknown): string {
    return typeof message === 'string' ? message.trim() : '';
}

function isBusinessFailure(value: unknown): boolean {
    if (!value || typeof value !== 'object' || Array.isArray(value)) return false;
    const envelope = value as Record<string, unknown>;
    return envelope.ok === false || envelope.status === 'failed';
}

function businessFailureErrorCode(value: unknown): string | undefined {
    if (!isBusinessFailure(value)) return undefined;
    const error = (value as Record<string, unknown>).error;
    if (!error || typeof error !== 'object' || Array.isArray(error)) return undefined;
    const code = (error as Record<string, unknown>).code;
    return typeof code === 'string' && code.trim() ? code.trim() : undefined;
}
