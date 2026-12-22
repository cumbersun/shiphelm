import { describe, expect, it } from 'vitest';
import { validateConfig } from './config.schema';

describe('Agent MCP logging config', () => {
  it('disables backend start events by default and parses explicit booleans', () => {
    expect(validateConfig({}).MCP_LOG_START_EVENTS).toBe(false);
    expect(validateConfig({ MCP_LOG_START_EVENTS: 'true' }).MCP_LOG_START_EVENTS).toBe(true);
    expect(validateConfig({ MCP_LOG_START_EVENTS: 'false' }).MCP_LOG_START_EVENTS).toBe(false);
  });

  it('rejects ambiguous boolean values', () => {
    expect(() => validateConfig({ MCP_LOG_START_EVENTS: '1' })).toThrow();
    expect(() => validateConfig({ MCP_LOG_START_EVENTS: 'yes' })).toThrow();
  });

  it('provides positive independent MCP rate-limit defaults', () => {
    const config = validateConfig({});
    expect(config.MCP_RATE_LIMIT_WINDOW_MS).toBe(60_000);
    expect(config.MCP_RATE_LIMIT_MAX_REQUESTS).toBe(120);
    expect(config.MCP_RATE_LIMIT_GLOBAL_MAX_REQUESTS).toBe(2_000);
    expect(config.MCP_RATE_LIMIT_MAX_KEYS).toBe(20_000);
    expect(config.MCP_MAX_BATCH_SIZE).toBe(20);
    expect(config.MCP_AUTH_CACHE_TTL_MS).toBe(5_000);
    expect(config.MCP_MAX_IN_FLIGHT_REQUESTS).toBe(64);
    expect(() => validateConfig({ MCP_RATE_LIMIT_MAX_REQUESTS: '0' })).toThrow();
    expect(() => validateConfig({
      MCP_RATE_LIMIT_MAX_REQUESTS: '121',
      MCP_RATE_LIMIT_GLOBAL_MAX_REQUESTS: '120',
    })).toThrow();
    expect(() => validateConfig({
      MCP_RATE_LIMIT_MAX_REQUESTS: '10',
      MCP_MAX_BATCH_SIZE: '11',
    })).toThrow();
    expect(() => validateConfig({ MCP_RATE_LIMIT_MAX_KEYS: '0' })).toThrow();
  });

  it('bounds backend response memory usage', () => {
    expect(validateConfig({}).BACKEND_MAX_RESPONSE_BYTES).toBe(10 * 1024 * 1024);
    expect(() => validateConfig({ BACKEND_MAX_RESPONSE_BYTES: '0' })).toThrow();
    expect(() => validateConfig({ BACKEND_MAX_RESPONSE_BYTES: String(101 * 1024 * 1024) })).toThrow();
  });

  it('uses the documented local backend and accepts production without a host allowlist', () => {
    expect(validateConfig({}).BACKEND_API_URL).toBe('http://127.0.0.1:3460');
    expect(validateConfig({}).MCP_MAX_RESPONSE_BYTES).toBe(10 * 1024 * 1024);
    expect(() => validateConfig({ MCP_MAX_RESPONSE_BYTES: '100' })).toThrow();
    expect(validateConfig({
      NODE_ENV: 'production',
      BACKEND_MCP_SERVICE_TOKEN: 'service-token',
    }).NODE_ENV).toBe('production');
  });

  it('accepts only a credential-free HTTP(S) backend origin', () => {
    expect(validateConfig({ BACKEND_API_URL: 'https://backend.internal/' }).BACKEND_API_URL)
      .toBe('https://backend.internal');
    for (const value of [
      'ftp://backend.internal',
      'https://backend.internal/base',
      'https://backend.internal?token=secret',
      'http://user:password@backend.internal',
    ]) {
      expect(() => validateConfig({ BACKEND_API_URL: value })).toThrow();
    }
  });
});
