import { describe, expect, it, vi } from 'vitest';
import { HealthController } from './health.controller';

describe('HealthController', () => {
  it('returns ok status with service name', () => {
    const controller = new HealthController({} as never);
    const res = controller.health();
    expect(res.status).toBe('ok');
    expect(res.service).toBe('agent-mcp');
  });

  it('returns dependency readiness and changes the HTTP status when backend is unavailable', async () => {
    const status = vi.fn();
    const controller = new HealthController({
      checkReadiness: async () => ({
        ready: false,
        backendReachable: false,
        serviceCredentialConfigured: true,
        serviceCredentialVerified: false,
      }),
    } as never);

    await expect(controller.readiness({ status } as never)).resolves.toMatchObject({
      status: 'not_ready',
      dependencies: {
        backend: 'unavailable',
        mcp_service_credential: 'rejected_or_unavailable',
      },
    });
    expect(status).toHaveBeenCalledWith(503);
  });

  it('stays not ready when the backend is reachable but the service credential is missing', async () => {
    const status = vi.fn();
    const controller = new HealthController({
      checkReadiness: async () => ({
        ready: false,
        backendReachable: true,
        serviceCredentialConfigured: false,
        serviceCredentialVerified: false,
      }),
    } as never);

    await expect(controller.readiness({ status } as never)).resolves.toMatchObject({
      status: 'not_ready',
      dependencies: { backend: 'ok', mcp_service_credential: 'missing' },
    });
    expect(status).toHaveBeenCalledWith(503);
  });
});
