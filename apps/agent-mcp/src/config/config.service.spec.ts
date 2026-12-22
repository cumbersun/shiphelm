import { describe, expect, it } from 'vitest';
import { validateConfig, type AppConfig } from './config.schema';
import { AppConfigService } from './config.service';

describe('AppConfigService origin allowlist', () => {
  it('accepts any request origin when MCP_ALLOWED_ORIGINS contains a wildcard', () => {
    const service = createConfigService({
      MCP_ALLOWED_ORIGINS: '*',
    });

    expect(service.isMcpOriginAllowed('https://gate-aicp.test.halftrust.xyz')).toBe(true);
    expect(service.isMcpOriginAllowed('https://another-client.example.com')).toBe(true);
    expect(service.isMcpOriginAllowed('null')).toBe(true);
  });

  it('keeps exact matching when MCP_ALLOWED_ORIGINS has no wildcard', () => {
    const service = createConfigService({
      MCP_ALLOWED_ORIGINS: 'https://gate-aicp.test.halftrust.xyz',
    });

    expect(service.isMcpOriginAllowed('https://gate-aicp.test.halftrust.xyz')).toBe(true);
    expect(service.isMcpOriginAllowed('https://another-client.example.com')).toBe(false);
  });
});

function createConfigService(raw: Record<string, unknown>): AppConfigService {
  const config = validateConfig(raw);
  return new AppConfigService({
    get: (key: keyof AppConfig) => config[key],
  } as never);
}
