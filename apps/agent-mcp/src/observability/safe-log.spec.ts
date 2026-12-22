import { describe, expect, it } from 'vitest';
import {
  formatSafeLog,
  sanitizeActionId,
  sanitizeAgentPath,
  sanitizeClientId,
  sanitizeErrorCode,
  sanitizeErrorName,
  sanitizeTraceId,
} from './safe-log';

const actionId = 'act_1721030400000_00000000-0000-4000-8000-000000000001';

describe('safe log formatting', () => {
  it('prints only supplied scalar fields and escapes control characters', () => {
    const line = formatSafeLog('mcp.tool.start', {
      tool: 'codrive.user.search\nforged=true',
      request_id: 'request-1',
      run_id: undefined,
    });

    expect(line).toBe(
      'mcp.tool.start tool="codrive.user.search\\nforged=true" request_id="request-1"',
    );
  });

  it('omits field keys outside the closed log schema at runtime', () => {
    const line = formatSafeLog('mcp.tool.start', {
      tool: 'codrive.user.search',
      password: 'Bearer secret-token',
    } as never);

    expect(line).toBe('mcp.tool.start tool="codrive.user.search"');
    expect(line).not.toContain('secret-token');
  });

  it('removes query string and fragment from a known backend path', () => {
    expect(sanitizeAgentPath('/api/agent/users:search?q=password%3Dsecret#x'))
      .toBe('/api/agent/users:search');
  });

  it.each([
    '/api/agent/users:search',
    '/api/agent/entities:resolve',
    '/api/agent/requirements',
    '/api/agent/requirements:search',
    '/api/agent/projects:search',
    '/api/agent/templates:search',
    '/api/agent/spaces:search',
    '/api/agent/businesses:search',
    '/api/agent/requirements/req-1',
    '/api/agent/requirements/req-1/context',
    '/api/agent/work-items:search',
    '/api/agent/work-items',
    '/api/agent/work-items/work-1',
    '/api/agent/bugs:search',
    '/api/agent/bugs',
    '/api/agent/bugs/bug-1',
    '/api/agent/projects',
    '/api/agent/projects/project-1',
    '/api/agent/requirements/req-1/nodes:assign',
    '/api/agent/requirements/req-1/nodes/node-1:complete',
    '/api/agent/requirements/req-1/stages:advance',
    '/api/agent/requirements/req-1/gates/node-1:pass',
    '/api/agent/notifications:urge',
    '/api/agent/audit-logs:search',
    '/api/agent/context/v1/browse',
    '/api/agent/context/v1/read',
    `/api/agent/actions/${actionId}/result`,
  ])('retains the known Agent route %s', (path) => {
    expect(sanitizeAgentPath(path)).toBe(path);
  });

  it.each([
    [
      '/api/agent/requirements/req%2Fsecret/context?token=query-secret',
      '/api/agent/requirements/:redacted/context',
    ],
    [
      '/api/agent/work-items/work%3Dsecret',
      '/api/agent/work-items/:redacted',
    ],
    [
      '/api/agent/requirements/req-1/nodes/node%2Fsecret:complete',
      '/api/agent/requirements/req-1/nodes/:redacted:complete',
    ],
    [
      '/api/agent/requirements/req-1/gates/node%2Fsecret:pass',
      '/api/agent/requirements/req-1/gates/:redacted:pass',
    ],
    [
      '/api/agent/bugs/bug%2Fsecret',
      '/api/agent/bugs/:redacted',
    ],
    [
      '/api/agent/projects/project%2Fsecret',
      '/api/agent/projects/:redacted',
    ],
    [
      '/api/agent/actions/act_secret_Bearer-token/result',
      '/api/agent/actions/:redacted/result',
    ],
    [
      '/api/agent/requirements/req-1/private/Bearer-secret',
      '/api/agent/:redacted',
    ],
    [
      '/private/Bearer-secret',
      '/api/agent/:redacted',
    ],
  ])('redacts unsafe or unknown Agent path %s', (path, expected) => {
    expect(sanitizeAgentPath(path)).toBe(expected);
    expect(sanitizeAgentPath(path)).not.toContain('secret');
    expect(sanitizeAgentPath(path)).not.toContain('Bearer');
  });

  it('retains only bounded trace and client identifier syntax', () => {
    const maxLength = `r${'a'.repeat(127)}`;
    expect(sanitizeTraceId('request_1.trace:part-2')).toBe('request_1.trace:part-2');
    expect(sanitizeClientId('agent-orchestrator.1')).toBe('agent-orchestrator.1');
    expect(sanitizeTraceId(maxLength)).toBe(maxLength);
    expect(sanitizeTraceId(`r${'a'.repeat(128)}`)).toBeUndefined();
    expect(sanitizeTraceId('_leading-underscore')).toBeUndefined();
    expect(sanitizeClientId('client=Bearer-secret')).toBeUndefined();
  });

  it('retains only production action IDs', () => {
    expect(sanitizeActionId(actionId)).toBe(actionId);
    expect(sanitizeActionId('act-1-confirmation-secret')).toBeUndefined();
    expect(sanitizeActionId('act_172103040000_00000000-0000-4000-8000-000000000001'))
      .toBeUndefined();
    expect(sanitizeActionId('act_1721030400000_00000000-0000-1000-8000-000000000001'))
      .toBeUndefined();
    expect(sanitizeActionId('act_1721030400000_00000000-0000-4000-7000-000000000001'))
      .toBeUndefined();
    expect(sanitizeActionId('act_1721030400000_00000000-0000-4000-8000-00000000000A'))
      .toBeUndefined();
  });

  it('retains only stable public error codes and built-in error names', () => {
    expect(sanitizeErrorCode('OBJECT_VERSION_CONFLICT')).toBe('OBJECT_VERSION_CONFLICT');
    expect(sanitizeErrorCode('INTEGRATION_FAILED')).toBe('INTEGRATION_FAILED');
    expect(sanitizeErrorCode('USER_NOT_FOUND')).toBe('USER_NOT_FOUND');
    expect(sanitizeErrorCode('RESPONSE_TOO_LARGE')).toBe('RESPONSE_TOO_LARGE');
    expect(sanitizeErrorCode('STALE_EVIDENCE')).toBe('STALE_EVIDENCE');
    expect(sanitizeErrorCode('CONTENT_UNSUPPORTED')).toBe('CONTENT_UNSUPPORTED');
    expect(sanitizeErrorCode('PLATFORM_5XX')).toBe('PLATFORM_5XX');
    expect(sanitizeErrorCode('SECRET_BEARER_TOKEN')).toBeUndefined();
    expect(sanitizeErrorName('TypeError')).toBe('TypeError');
    expect(sanitizeErrorName('Bearer secret-token')).toBe('UnknownError');
  });
});
