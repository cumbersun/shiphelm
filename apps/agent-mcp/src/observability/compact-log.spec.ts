import { describe, expect, it } from 'vitest';
import { formatBackendLog, formatToolLog } from './compact-log';

describe('compact log formatting', () => {
  it('formats a compact tool completion', () => {
    expect(formatToolLog({
      phase: 'finish',
      tool: 'codrive.requirement.context',
      status: 'succeeded',
      durationMs: 42,
      requestId: 'local-test-1',
      clientId: 'agent-orchestrator',
    })).toBe('codrive.requirement.context -> succeeded 42ms req=local-test-1');
  });

  it('formats a compact backend failure', () => {
    expect(formatBackendLog({
      phase: 'finish',
      method: 'PATCH',
      path: '/api/agent/requirements/req-1?token=secret',
      status: 'failed',
      httpStatus: 409,
      durationMs: 38,
      requestId: 'local-test-1',
      clientId: 'agent-orchestrator',
      errorCode: 'OBJECT_VERSION_CONFLICT',
    })).toBe(
      'PATCH /api/agent/requirements/req-1 -> 409 failed 38ms '
        + 'req=local-test-1 error=OBJECT_VERSION_CONFLICT',
    );
  });

  it('logs only whether the current Lark message coordinate is present', () => {
    const line = formatBackendLog({
      phase: 'finish',
      method: 'GET',
      path: '/api/agent/abee-daily-summaries',
      status: 'failed',
      httpStatus: 403,
      durationMs: 8,
      requestId: 'request-1',
      clientId: 'codex',
      larkMessageIdPresent: true,
    });
    expect(line).toContain('lark_message_id=present');
    expect(line).not.toContain('7694376770144849432');
  });

  it('keeps Artifact IDs but strips the signed-download query from backend logs', () => {
    expect(formatBackendLog({
      phase: 'finish',
      method: 'GET',
      path: '/api/agent/artifacts/artifact-1?content_mode=download',
      status: 'succeeded',
      httpStatus: 200,
      durationMs: 8,
      requestId: 'request-1',
      clientId: 'codex',
    })).toBe('GET /api/agent/artifacts/artifact-1 -> 200 succeeded 8ms req=request-1');
  });

  it('includes client only on start and redacts unsafe values', () => {
    const line = formatBackendLog({
      phase: 'start',
      method: 'GET',
      path: '/api/agent/requirements/req%2Fsecret/context?token=secret',
      requestId: 'request Bearer-secret',
      clientId: 'agent-orchestrator',
    });

    expect(line).toBe(
      'GET /api/agent/requirements/:redacted/context started client=agent-orchestrator',
    );
    expect(line).not.toContain('Bearer');
    expect(line).not.toContain('token=');
  });

  it('keeps only safe optional identifiers and error metadata', () => {
    const line = formatToolLog({
      phase: 'finish',
      tool: 'codrive.requirement.update',
      status: 'failed',
      durationMs: 10.8,
      requestId: 'request-1',
      runId: 'run-1',
      clientId: 'agent-orchestrator',
      actionId: 'act_1721030400000_00000000-0000-4000-8000-000000000001',
      errorCode: 'OBJECT_VERSION_CONFLICT',
    });

    expect(line).toBe(
      'codrive.requirement.update -> failed 10ms req=request-1 run=run-1 '
        + 'action=act_1721030400000_00000000-0000-4000-8000-000000000001 '
        + 'error=OBJECT_VERSION_CONFLICT',
    );
  });

  it('omits unsafe metadata and escapes control characters', () => {
    const line = formatToolLog({
      phase: 'exception',
      tool: 'codrive.audit.list\nforged=true',
      status: 'exception',
      durationMs: Number.NaN,
      requestId: 'request Bearer-secret',
      clientId: 'client=secret',
      actionId: 'act_secret',
      errorCode: 'SECRET_CODE',
      errorName: 'Bearer secret',
    });

    expect(line).toContain('"codrive.audit.list\\nforged=true" -> exception 0ms');
    expect(line).toContain('error=UnknownError');
    expect(line).not.toContain('req=');
    expect(line).not.toContain('action=');
    expect(line).not.toContain('SECRET_CODE');
    expect(line.split('\n')).toHaveLength(1);
  });
});
