import { describe, expect, it } from 'vitest';
import {
    AgentApiError,
    errorCodeForHttpStatus,
    isStableAgentErrorCode,
    normalizeAgentErrorCode,
} from './agent-api-error';

describe('Agent error contract', () => {
    it.each([
        [400, 'VALIDATION_FAILED'],
        [401, 'AUTH_REQUIRED'],
        [403, 'PERMISSION_DENIED'],
        [404, 'OBJECT_NOT_FOUND'],
        [409, 'OBJECT_VERSION_CONFLICT'],
        [413, 'RESPONSE_TOO_LARGE'],
        [429, 'RATE_LIMITED'],
        [502, 'BACKEND_UNAVAILABLE'],
        [503, 'BACKEND_UNAVAILABLE'],
        [500, 'PLATFORM_5XX'],
    ])('maps HTTP %s to %s', (status, code) => {
        expect(errorCodeForHttpStatus(status)).toBe(code);
    });

    it('preserves unknown uppercase backend codes but rejects malformed codes', () => {
        expect(normalizeAgentErrorCode('SQL_DRIVER_ERROR', 500)).toBe('SQL_DRIVER_ERROR');
        expect(normalizeAgentErrorCode(' sql_driver_error ', 503)).toBe('BACKEND_UNAVAILABLE');
        expect(new AgentApiError('', 'failed', 409).code).toBe('OBJECT_VERSION_CONFLICT');
    });

    it('uses one stable-code catalog for typing and safe logging', () => {
        expect(isStableAgentErrorCode('INTEGRATION_FAILED')).toBe(true);
        expect(isStableAgentErrorCode('USER_NOT_FOUND')).toBe(true);
        expect(isStableAgentErrorCode('REQUEST_CANCELLED')).toBe(true);
        expect(isStableAgentErrorCode('CURSOR_INVALID')).toBe(true);
        expect(isStableAgentErrorCode('CURSOR_EXPIRED')).toBe(true);
        expect(isStableAgentErrorCode('STALE_EVIDENCE')).toBe(true);
        expect(isStableAgentErrorCode('CONTENT_UNSUPPORTED')).toBe(true);
        expect(isStableAgentErrorCode('SOURCE_UNAVAILABLE')).toBe(true);
        expect(isStableAgentErrorCode('SQL_DRIVER_ERROR')).toBe(false);
    });
});
