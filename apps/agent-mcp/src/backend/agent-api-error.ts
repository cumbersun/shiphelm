export const STABLE_AGENT_ERROR_CODES = [
    'AUTH_REQUIRED',
    'USER_NOT_FOUND',
    'MCP_SERVICE_UNAUTHORIZED',
    'PERMISSION_DENIED',
    'OBJECT_NOT_FOUND',
    'OBJECT_NOT_FOUND_OR_FORBIDDEN',
    'ACTION_NOT_FOUND',
    'TARGET_NOT_FOUND',
    'NODE_NOT_FOUND',
    'PROJECT_NOT_FOUND',
    'SPACE_NOT_FOUND',
    'ENTITY_AMBIGUOUS',
    'VALIDATION_FAILED',
    'PRECONDITION_FAILED',
    'OBJECT_VERSION_CONFLICT',
    'VERSION_CONFLICT',
    'BUSINESS_RULE_BLOCKED',
    'RATE_LIMITED',
    'AUDIT_WRITE_FAILED',
    'DELIVERY_STATUS_UNKNOWN',
    'INTEGRATION_FAILED',
    'BACKEND_UNAVAILABLE',
    'MCP_TIMEOUT',
    'REQUEST_CANCELLED',
    'RESPONSE_TOO_LARGE',
    'CURSOR_INVALID',
    'CURSOR_EXPIRED',
    'SEARCH_NOT_READY',
    'SEARCH_CURSOR_INVALID',
    'SEARCH_CURSOR_EXPIRED',
    'EVIDENCE_INVALID',
    'EVIDENCE_EXPIRED',
    'STALE_EVIDENCE',
    'RANGE_INVALID',
    'CONTENT_UNSUPPORTED',
    'DOWNLOAD_TRANSPORT_UNSUPPORTED',
    'SOURCE_UNAVAILABLE',
    'INTERNAL_ERROR',
    'PLATFORM_5XX',
] as const;

export type StableAgentErrorCode = typeof STABLE_AGENT_ERROR_CODES[number];

/**
 * 未知但格式合法的后端错误码也必须透传，避免后端先发布新错误码时 MCP
 * 把诊断信息降级成 INTERNAL_ERROR。
 */
export type AgentErrorCode = StableAgentErrorCode | (string & Record<never, never>);

const STABLE_AGENT_ERROR_CODE_SET: ReadonlySet<string> = new Set(STABLE_AGENT_ERROR_CODES);
const BACKEND_ERROR_CODE_PATTERN = /^[A-Z][A-Z0-9_]{1,63}$/;

export function isStableAgentErrorCode(value: unknown): value is StableAgentErrorCode {
    return typeof value === 'string' && STABLE_AGENT_ERROR_CODE_SET.has(value);
}

export function errorCodeForHttpStatus(status: number): StableAgentErrorCode {
    if (status === 400 || status === 422) return 'VALIDATION_FAILED';
    if (status === 401) return 'AUTH_REQUIRED';
    if (status === 403) return 'PERMISSION_DENIED';
    if (status === 404) return 'OBJECT_NOT_FOUND';
    if (status === 409) return 'OBJECT_VERSION_CONFLICT';
    if (status === 413) return 'RESPONSE_TOO_LARGE';
    if (status === 429) return 'RATE_LIMITED';
    if (status === 502 || status === 503 || status === 504) return 'BACKEND_UNAVAILABLE';
    if (status >= 500) return 'PLATFORM_5XX';
    return 'INTERNAL_ERROR';
}

export function normalizeAgentErrorCode(value: unknown, status: number): AgentErrorCode {
    if (typeof value === 'string') {
        const code = value.trim();
        if (BACKEND_ERROR_CODE_PATTERN.test(code)) return code;
    }
    return errorCodeForHttpStatus(status);
}

export class AgentApiError extends Error {
    readonly code: AgentErrorCode;

    constructor(
        code: unknown,
        message: string,
        readonly status: number,
        readonly details: unknown = null,
        readonly actionId?: string,
    ) {
        super(message);
        this.name = 'AgentApiError';
        this.code = normalizeAgentErrorCode(code, status);
    }
}
