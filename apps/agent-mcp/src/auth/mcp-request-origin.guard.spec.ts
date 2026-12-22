import { describe, expect, it, vi } from 'vitest';
import { McpJSONRPCRequestException } from './mcp-request-policy';
import { McpRequestOriginGuard } from './mcp-request-origin.guard';

describe('McpRequestOriginGuard', () => {
  it('accepts requests without an origin regardless of host', () => {
    const config = {
      isMcpOriginAllowed: vi.fn(),
    };
    const guard = new McpRequestOriginGuard(config as never);

    expect(guard.canActivate(executionContext({
      host: 'any.internal.host:3200',
    }))).toBe(true);
    expect(config.isMcpOriginAllowed).not.toHaveBeenCalled();
  });

  it('accepts an optional allowed origin without validating the host', () => {
    const config = {
      isMcpOriginAllowed: vi.fn().mockReturnValue(true),
    };
    const guard = new McpRequestOriginGuard(config as never);

    expect(guard.canActivate(executionContext({
      host: 'mcp.example.com',
      origin: 'https://client.example.com',
    }))).toBe(true);
    expect(config.isMcpOriginAllowed).toHaveBeenCalledWith('https://client.example.com');
  });

  it('returns a JSON-RPC-aware forbidden exception for a rejected origin', () => {
    const guard = new McpRequestOriginGuard({
      isMcpOriginAllowed: () => false,
    } as never);

    expect(() => guard.canActivate(executionContext({ origin: 'https://attacker.example' })))
      .toThrow(McpJSONRPCRequestException);
    try {
      guard.canActivate(executionContext({ origin: 'https://attacker.example' }));
    } catch (error) {
      expect(error).toMatchObject({ rpcCode: -32000, rpcMessage: 'Forbidden request origin' });
      expect((error as McpJSONRPCRequestException).getStatus()).toBe(403);
    }
  });
});

function executionContext(headers: Record<string, string>) {
  return {
    switchToHttp: () => ({ getRequest: () => ({ headers }) }),
  } as never;
}
