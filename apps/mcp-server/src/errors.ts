import { McpError, ErrorCode } from '@modelcontextprotocol/sdk/types.js';

export class BackendUnavailableError extends McpError {
    constructor(cause?: unknown) {
        const detail = cause instanceof Error ? cause.message : String(cause ?? 'unknown');
        super(ErrorCode.InternalError, `Backend service is unavailable: ${detail}`);
    }
}

export class BackendApiError extends McpError {
    constructor(status: number, body: string) {
        super(ErrorCode.InternalError, `Backend returned ${status}: ${body}`);
    }
}
