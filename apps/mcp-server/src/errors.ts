import { McpError, ErrorCode } from '@modelcontextprotocol/sdk/types.js';

const BEARER_PATTERN = /\bBearer\s+[^\s"',;]+/gi;
const MCP_TOKEN_PATTERN = /\bshmcp_[A-Za-z0-9._-]+/g;

export function redactSensitiveText(input: string, secrets: readonly string[] = []): string {
    let output = input;
    for (const secret of secrets) {
        if (secret) {
            output = output.split(secret).join('[REDACTED]');
        }
    }
    output = output.replace(BEARER_PATTERN, 'Bearer [REDACTED]');
    output = output.replace(MCP_TOKEN_PATTERN, '[REDACTED]');
    return output;
}

export class ConfigError extends Error {
    constructor(message: string) {
        super(redactSensitiveText(message));
        this.name = 'ConfigError';
    }
}

export class BackendUnavailableError extends McpError {
    constructor(cause?: unknown, secrets: readonly string[] = [], timeoutMs?: number) {
        const isTimeout =
            cause instanceof Error && (cause.name === 'TimeoutError' || cause.name === 'AbortError');
        const rawDetail = cause instanceof Error ? cause.message : String(cause ?? 'unknown');
        const detail = redactSensitiveText(rawDetail, secrets);
        const message = isTimeout
            ? `Backend service is unavailable (request timed out${timeoutMs ? ` after ${timeoutMs}ms` : ''}): ${detail}`
            : `Backend service is unavailable: ${detail}`;
        super(ErrorCode.InternalError, message);
        this.name = 'BackendUnavailableError';
    }
}

export class BackendAuthError extends McpError {
    readonly status = 401;

    constructor(detail: string, secrets: readonly string[] = []) {
        const sanitized = redactSensitiveText(detail.trim(), secrets);
        const suffix = sanitized ? `: ${sanitized}` : '';
        super(
            ErrorCode.InternalError,
            `MCP authentication failed (401)${suffix}. Verify that SHIPHELM_MCP_TOKEN is valid, active, and not revoked or expired.`,
        );
        this.name = 'BackendAuthError';
    }
}

export class BackendForbiddenError extends McpError {
    readonly status = 403;

    constructor(detail: string, secrets: readonly string[] = []) {
        const sanitized = redactSensitiveText(detail.trim(), secrets);
        const suffix = sanitized ? `: ${sanitized}` : '';
        super(
            ErrorCode.InternalError,
            `MCP access denied (403)${suffix}. The configured SHIPHELM_MCP_TOKEN does not have permission for this space or resource.`,
        );
        this.name = 'BackendForbiddenError';
    }
}

export class BackendApiError extends McpError {
    readonly status: number;

    constructor(status: number, body: string, secrets: readonly string[] = []) {
        const sanitized = redactSensitiveText(body.trim(), secrets);
        super(ErrorCode.InternalError, `Backend returned ${status}: ${sanitized}`);
        this.status = status;
        this.name = 'BackendApiError';
    }
}
