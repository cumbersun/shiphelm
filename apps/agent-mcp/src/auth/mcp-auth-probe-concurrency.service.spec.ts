import { describe, expect, it, vi } from 'vitest';
import { McpAuthProbeConcurrencyService } from './mcp-auth-probe-concurrency.service';

describe('McpAuthProbeConcurrencyService', () => {
    it('bounds cold platform-session probes and releases capacity', () => {
        const metrics = { recordConcurrencyRejection: vi.fn() };
        const service = new McpAuthProbeConcurrencyService(
            { mcpMaxInFlightRequests: 1 } as never,
            metrics as never,
        );

        expect(service.tryAcquire()).toBe(true);
        expect(service.tryAcquire()).toBe(false);
        expect(metrics.recordConcurrencyRejection).toHaveBeenCalledOnce();
        service.release();
        expect(service.tryAcquire()).toBe(true);
    });
});
