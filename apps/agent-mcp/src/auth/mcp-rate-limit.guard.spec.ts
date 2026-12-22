import { describe, expect, it, vi } from 'vitest';
import { McpJSONRPCRequestException } from './mcp-request-policy';
import { McpRateLimitGuard } from './mcp-rate-limit.guard';
import { userContext } from './user-context';

describe('McpRateLimitGuard', () => {
  it('uses a token hash, sets Retry-After, and records rejected requests', async () => {
    const limiter = {
      consume: vi.fn().mockReturnValue({ allowed: false, retryAfterSeconds: 7 }),
    };
    const metrics = { recordRateLimitRejection: vi.fn() };
    const header = vi.fn();
    const executionContext = {
      switchToHttp: () => ({
        getResponse: () => ({ header }),
        getRequest: () => ({ body: [{ id: 1 }, { id: 2 }], ip: '10.0.0.8' }),
      }),
    } as never;
    const guard = new McpRateLimitGuard(limiter as never, metrics as never, {
      mcpMaxBatchSize: 20,
    } as never);

    let thrown: unknown;
    await userContext.run({
      token: 'raw-user-token',
      requestId: 'request-1',
    }, async () => {
      try {
        guard.canActivate(executionContext);
      } catch (error) {
        thrown = error;
      }
    });

    expect(thrown).toBeInstanceOf(McpJSONRPCRequestException);
    expect((thrown as McpJSONRPCRequestException).getStatus()).toBe(429);
    expect((thrown as McpJSONRPCRequestException).rpcCode).toBe(-32002);
    expect(limiter.consume).toHaveBeenCalledWith(
      expect.stringMatching(/^[a-f0-9]{64}$/),
      2,
      expect.any(Number),
      '10.0.0.8',
    );
    expect(limiter.consume.mock.calls[0]?.[0]).not.toContain('raw-user-token');
    expect(header).toHaveBeenCalledWith('Retry-After', '7');
    expect(metrics.recordRateLimitRejection).toHaveBeenCalledOnce();
  });

  it('allows requests within the configured window', () => {
    const limiter = { consume: vi.fn().mockReturnValue({ allowed: true, retryAfterSeconds: 0 }) };
    const guard = new McpRateLimitGuard(limiter as never, {
      recordRateLimitRejection: vi.fn(),
    } as never, { mcpMaxBatchSize: 20 } as never);

    const allowed = userContext.run({ token: 'user-token', requestId: 'request-1' }, () =>
      guard.canActivate({
        switchToHttp: () => ({ getRequest: () => ({ body: {}, ip: '10.0.0.1' }) }),
      } as never));
    expect(allowed).toBe(true);
  });

  it('charges anonymous requests to the Fastify connection IP bucket', () => {
    const limiter = { consume: vi.fn().mockReturnValue({ allowed: true, retryAfterSeconds: 0 }) };
    const guard = new McpRateLimitGuard(limiter as never, {
      recordRateLimitRejection: vi.fn(),
    } as never, { mcpMaxBatchSize: 20 } as never);

    const allowed = userContext.run({ token: '', requestId: 'request-1' }, () =>
      guard.canActivate({
        switchToHttp: () => ({
          getRequest: () => ({
            body: {},
            ip: '10.0.0.8',
            headers: { 'x-forwarded-for': '198.51.100.7' },
          }),
        }),
      } as never));

    expect(allowed).toBe(true);
    expect(limiter.consume).toHaveBeenCalledWith(
      expect.stringMatching(/^[a-f0-9]{64}$/),
      1,
      expect.any(Number),
      '10.0.0.8',
    );
    expect(limiter.consume.mock.calls[0]?.[0]).not.toContain('10.0.0.8');
  });

  it('charges a base unit even when the JSON-RPC batch policy rejects the request', () => {
    const limiter = { consume: vi.fn().mockReturnValue({ allowed: true, retryAfterSeconds: 0 }) };
    const guard = new McpRateLimitGuard(limiter as never, {
      recordRateLimitRejection: vi.fn(),
    } as never, { mcpMaxBatchSize: 1 } as never);

    expect(() => userContext.run({ token: 'user-token', requestId: 'request-1' }, () => (
      guard.canActivate({
        switchToHttp: () => ({
          getRequest: () => ({ body: [{ id: 1 }, { id: 2 }], ip: '10.0.0.1' }),
        }),
      } as never)
    ))).toThrow('Batch size must not exceed 1');
    expect(limiter.consume).toHaveBeenCalledWith(
      expect.any(String),
      1,
      expect.any(Number),
      '10.0.0.1',
    );
  });
});
