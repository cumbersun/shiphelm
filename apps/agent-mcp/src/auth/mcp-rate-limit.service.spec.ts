import { describe, expect, it } from 'vitest';
import { McpRateLimitService } from './mcp-rate-limit.service';

function createLimiter(overrides: Record<string, number> = {}): McpRateLimitService {
  return new McpRateLimitService({
    mcpRateLimitWindowMs: 1_000,
    mcpRateLimitMaxRequests: 2,
    mcpRateLimitGlobalMaxRequests: 100,
    mcpRateLimitMaxKeys: 20_000,
    ...overrides,
  } as never);
}

describe('McpRateLimitService', () => {
  it('limits each identity within a fixed window and resets without Redis', () => {
    const limiter = createLimiter();

    expect(limiter.consume('user-a', 1, 1_000).allowed).toBe(true);
    expect(limiter.consume('user-a', 1, 1_100).allowed).toBe(true);
    expect(limiter.consume('user-a', 1, 1_200)).toEqual({
      allowed: false,
      retryAfterSeconds: 1,
    });
    expect(limiter.consume('user-b', 1, 1_200).allowed).toBe(true);
    expect(limiter.consume('user-a', 1, 2_000).allowed).toBe(true);
  });

  it('enforces a network-source cap even when callers rotate credentials', () => {
    const limiter = createLimiter({
      mcpRateLimitMaxRequests: 10,
      mcpRateLimitGlobalMaxRequests: 3,
    });

    expect(limiter.consume('token-a', 1, 1_000, '10.0.0.1').allowed).toBe(true);
    expect(limiter.consume('token-b', 1, 1_100, '10.0.0.1').allowed).toBe(true);
    expect(limiter.consume('token-c', 1, 1_200, '10.0.0.1').allowed).toBe(true);
    expect(limiter.consume('token-d', 1, 1_300, '10.0.0.1')).toEqual({
      allowed: false,
      retryAfterSeconds: 1,
    });
    expect(limiter.consume('token-d', 1, 2_000, '10.0.0.1').allowed).toBe(true);
  });

  it('does not let one network source exhaust another source allowance', () => {
    const limiter = createLimiter({
      mcpRateLimitMaxRequests: 10,
      mcpRateLimitGlobalMaxRequests: 2,
    });

    expect(limiter.consume('fake-a', 1, 1_000, '10.0.0.1').allowed).toBe(true);
    expect(limiter.consume('fake-b', 1, 1_100, '10.0.0.1').allowed).toBe(true);
    expect(limiter.consume('fake-c', 1, 1_200, '10.0.0.1').allowed).toBe(false);
    expect(limiter.consume('valid', 1, 1_200, '10.0.0.2').allowed).toBe(true);
  });

  it('does not let per-identity rejections consume the shared allowance', () => {
    const limiter = createLimiter({ mcpRateLimitGlobalMaxRequests: 3 });

    expect(limiter.consume('token-a', 1, 1_000).allowed).toBe(true);
    expect(limiter.consume('token-a', 1, 1_100).allowed).toBe(true);
    expect(limiter.consume('token-a', 1, 1_200).allowed).toBe(false);
    expect(limiter.consume('token-b', 1, 1_300).allowed).toBe(true);
    expect(limiter.consume('token-b', 1, 1_400)).toEqual({
      allowed: false,
      retryAfterSeconds: 1,
    });
  });

  it('charges the whole batch atomically', () => {
    const limiter = createLimiter({
      mcpRateLimitMaxRequests: 3,
      mcpRateLimitGlobalMaxRequests: 10,
    });

    expect(limiter.consume('token-a', 2, 1_000).allowed).toBe(true);
    expect(limiter.consume('token-a', 2, 1_100).allowed).toBe(false);
    expect(limiter.consume('token-a', 1, 1_200).allowed).toBe(true);
  });

  it('rejects new keys when cardinality reaches the configured cap', () => {
    const limiter = createLimiter({
      mcpRateLimitMaxRequests: 10,
      mcpRateLimitMaxKeys: 2,
    });

    expect(limiter.consume('token-a', 1, 1_000, 'network-a').allowed).toBe(true);
    expect(limiter.consume('token-b', 1, 1_100, 'network-b').allowed).toBe(true);
    expect(limiter.consume('token-c', 1, 1_200, 'network-c')).toEqual({
      allowed: false,
      retryAfterSeconds: 1,
    });
  });

  it('reclaims expired keys before enforcing the cardinality cap', () => {
    const limiter = createLimiter({
      mcpRateLimitMaxRequests: 10,
      mcpRateLimitMaxKeys: 1,
    });

    expect(limiter.consume('token-a', 1, 1_000, 'network-a').allowed).toBe(true);
    expect(limiter.consume('token-b', 1, 2_000, 'network-b').allowed).toBe(true);
  });
});
