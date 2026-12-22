import { describe, expect, it, vi } from 'vitest';
import { userContext } from './user-context';
import { UserTokenGuard } from './user-token.guard';
import { AgentApiError } from '../backend/agent-api-error';

describe('UserTokenGuard', () => {
  const probes = { tryAcquire: vi.fn(() => true), release: vi.fn() };

  it('validates the platform session, stores user id, and caches successful validation', async () => {
    const api = {
      validateCurrentSession: vi.fn().mockResolvedValue({
        userId: 'user-1',
        authMode: 'platform_session',
        scopes: [],
      }),
    };
    const guard = new UserTokenGuard(api as never, { mcpAuthCacheTtlMs: 5_000 } as never, probes as never);
    const context = { token: 'valid-token', requestId: 'request-1', backendCredential: { token: 'valid-token', source: 'authorization_bearer' as const } };

    await expect(userContext.run(context, () => guard.canActivate())).resolves.toBe(true);
    await expect(userContext.run(context, () => guard.canActivate())).resolves.toBe(true);

    expect(api.validateCurrentSession).toHaveBeenCalledOnce();
    expect(context).toMatchObject({
      userId: 'user-1',
      authMode: 'platform_session',
      scopes: [],
      backendCredential: { type: 'platform_session' },
    });
  });

  it('stores credential metadata for API-credential auth mode', async () => {
    const api = {
      validateCurrentSession: vi.fn().mockResolvedValue({
        userId: 'user-1',
        authMode: 'api_credential',
        credentialId: 'cred-1',
        scopes: ['codrive:read'],
      }),
    };
    const guard = new UserTokenGuard(api as never, { mcpAuthCacheTtlMs: 0 } as never, probes as never);
    const context = { token: 'amcp-secret', requestId: 'request-1', backendCredential: { token: 'amcp-secret', source: 'authorization_bearer' as const } };

    await expect(userContext.run(context, () => guard.canActivate())).resolves.toBe(true);

    expect(context).toMatchObject({
      userId: 'user-1',
      authMode: 'api_credential',
      credentialId: 'cred-1',
      scopes: ['codrive:read'],
      backendCredential: { type: 'api_credential' },
    });
  });

  it('does not cache successful API-credential validations', async () => {
    const api = {
      validateCurrentSession: vi.fn().mockResolvedValue({
        userId: 'user-1',
        authMode: 'api_credential',
        credentialId: 'cred-1',
        scopes: ['codrive:read'],
      }),
    };
    const guard = new UserTokenGuard(api as never, { mcpAuthCacheTtlMs: 5_000 } as never, probes as never);
    const context = { token: 'amcp-secret', requestId: 'request-1', backendCredential: { token: 'amcp-secret', source: 'authorization_bearer' as const, type: 'api_credential' as const } };

    await expect(userContext.run(context, () => guard.canActivate())).resolves.toBe(true);
    await expect(userContext.run(context, () => guard.canActivate())).resolves.toBe(true);

    expect(api.validateCurrentSession).toHaveBeenCalledTimes(2);
  });

  it('rejects an invalid or expired token', async () => {
    const api = {
      validateCurrentSession: vi.fn().mockRejectedValue(
        new AgentApiError('AUTH_REQUIRED', 'expired', 401),
      ),
    };
    const guard = new UserTokenGuard(api as never, { mcpAuthCacheTtlMs: 0 } as never, probes as never);

    await expect(userContext.run(
      { token: 'expired-token', requestId: 'request-1' },
      () => guard.canActivate(),
    )).rejects.toMatchObject({ status: 401 });
  });

  it('reports backend unavailability separately from an invalid session', async () => {
    const api = {
      validateCurrentSession: vi.fn().mockRejectedValue(
        new AgentApiError('BACKEND_UNAVAILABLE', 'unavailable', 503),
      ),
    };
    const guard = new UserTokenGuard(api as never, { mcpAuthCacheTtlMs: 0 } as never, probes as never);

    await expect(userContext.run(
      { token: 'valid-token', requestId: 'request-1' },
      () => guard.canActivate(),
    )).rejects.toMatchObject({ status: 503 });
  });

  it.each([
    ['INTERNAL_ERROR', 500, 503],
    ['MCP_SERVICE_UNAUTHORIZED', 401, 503],
    ['RATE_LIMITED', 429, 429],
  ])('preserves session-probe %s without reporting an invalid user login', async (code, status, expectedStatus) => {
    const api = {
      validateCurrentSession: vi.fn().mockRejectedValue(
        new AgentApiError(code, 'session probe failed', status),
      ),
    };
    const guard = new UserTokenGuard(api as never, { mcpAuthCacheTtlMs: 0 } as never, probes as never);

    await expect(userContext.run(
      { token: 'valid-token', requestId: 'request-1' },
      () => guard.canActivate(),
    )).rejects.toMatchObject({
      status: expectedStatus,
      response: { code, message: 'session probe failed' },
    });
  });

  it('reports USER_NOT_FOUND as an authentication failure with backend diagnostics', async () => {
    const api = {
      validateCurrentSession: vi.fn().mockRejectedValue(
        new AgentApiError('USER_NOT_FOUND', 'platform user was deleted', 401, { user_key: 'u-1' }),
      ),
    };
    const guard = new UserTokenGuard(api as never, { mcpAuthCacheTtlMs: 0 } as never, probes as never);

    await expect(userContext.run(
      { token: 'deleted-user-token', requestId: 'request-1' },
      () => guard.canActivate(),
    )).rejects.toMatchObject({
      status: 401,
      response: {
        code: 'USER_NOT_FOUND',
        message: 'platform user was deleted',
        data: { user_key: 'u-1' },
      },
    });
  });

  it('keeps unexpected session-probe exception diagnostics', async () => {
    const api = { validateCurrentSession: vi.fn().mockRejectedValue(new Error('secret stack detail')) };
    const guard = new UserTokenGuard(api as never, { mcpAuthCacheTtlMs: 0 } as never, probes as never);

    await expect(userContext.run(
      { token: 'valid-token', requestId: 'request-1' },
      () => guard.canActivate(),
    )).rejects.toMatchObject({
      status: 503,
      response: {
        code: 'BACKEND_UNAVAILABLE',
        message: 'secret stack detail',
        data: { name: 'Error' },
      },
    });
  });

  it('rejects a cold session probe when the process concurrency budget is exhausted', async () => {
    const api = { validateCurrentSession: vi.fn() };
    const saturated = { tryAcquire: vi.fn(() => false), release: vi.fn() };
    const guard = new UserTokenGuard(api as never, { mcpAuthCacheTtlMs: 0 } as never, saturated as never);

    await expect(userContext.run(
      { token: 'valid-token', requestId: 'request-1' },
      () => guard.canActivate(),
    )).rejects.toMatchObject({ status: 503, response: { code: 'MCP_SERVER_BUSY' } });
    expect(api.validateCurrentSession).not.toHaveBeenCalled();
    expect(saturated.release).not.toHaveBeenCalled();
  });
});
