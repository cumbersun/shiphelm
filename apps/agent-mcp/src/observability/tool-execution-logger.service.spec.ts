import { Logger } from '@nestjs/common';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ToolExecutionLogger } from './tool-execution-logger.service';

const context = {
  clientId: 'agent-orchestrator',
  requestId: 'request-1',
  runId: 'run-1',
};
const actionId = 'act_1721030400000_00000000-0000-4000-8000-000000000001';

function createObserver(): ToolExecutionLogger {
  return new ToolExecutionLogger();
}

describe('ToolExecutionLogger', () => {
  afterEach(() => vi.restoreAllMocks());

  it('keeps submitted daily Markdown out of MCP logs', () => {
    const log = vi.spyOn(Logger.prototype, 'log').mockImplementation(() => undefined);
    const observer = createObserver();
    const body = 'PRIVATE_DAILY_MARKDOWN_BODY';
    const startedAt = observer.start('codrive.abee.daily.submit', context, { decision: 'publish', markdown: body });
    observer.finish('codrive.abee.daily.submit', context, startedAt, {
      content: [{ type: 'text', text: JSON.stringify({ ok: true, status: 'succeeded', result: { accepted: true }, error: null }) }],
    });
    const output = log.mock.calls.flat().join(' ');
    expect(output).toContain('codrive.abee.daily.submit');
    expect(output).not.toContain(body);
    expect(output).not.toContain('params:');
  });

  /**
   * 写操作的"要确认票"那一半：envelope 里 status 确实是 failed（给模型看的"本次没写入"），
   * 但它不是故障。原先按 failed 记，`tool_calls_total` 的失败率被确认票流程系统性抬高——
   * 2026-09-21 pre 实测：发起 3 次 save + 1 次建 + 1 次删，凭空多出 5 条 failed，
   * 而且 error_code 还是空串（CONFIRM_REQUIRED 不在白名单里被 sanitize 掉了）。
   * 接告警时这会直接把阈值带偏。
   */
  it('等用户确认不算失败，且错误码要看得见', () => {
    const metrics = { recordTool: vi.fn() };
    vi.spyOn(Logger.prototype, 'log').mockImplementation(() => undefined);
    const warn = vi.spyOn(Logger.prototype, 'warn').mockImplementation(() => undefined);
    const observer = new ToolExecutionLogger(metrics as never);

    const startedAt = observer.start('codrive.requirement.save', context);
    observer.finish('codrive.requirement.save', context, startedAt, {
      content: [{
        type: 'text',
        text: JSON.stringify({
          ok: false,
          status: 'failed',
          resultType: 'input_required',
          result: null,
          error: { code: 'CONFIRM_REQUIRED', message: '需要用户确认', details: null },
        }),
      }],
    });

    expect(metrics.recordTool).toHaveBeenCalledWith(
      'codrive.requirement.save', 'input_required', expect.any(Number), 'CONFIRM_REQUIRED',
    );
    expect(warn, '等确认被当成故障打了 warn').not.toHaveBeenCalled();
  });

  /** 真失败仍然是 failed，别把这条修成"什么都不算失败"。 */
  it('真失败仍记成 failed', () => {
    const metrics = { recordTool: vi.fn() };
    vi.spyOn(Logger.prototype, 'warn').mockImplementation(() => undefined);
    const observer = new ToolExecutionLogger(metrics as never);

    const startedAt = observer.start('codrive.requirement.save', context);
    observer.finish('codrive.requirement.save', context, startedAt, {
      content: [{
        type: 'text',
        text: JSON.stringify({
          ok: false,
          status: 'failed',
          result: null,
          error: { code: 'PLATFORM_5XX', message: 'boom', details: null },
        }),
      }],
    });

    expect(metrics.recordTool).toHaveBeenCalledWith(
      'codrive.requirement.save', 'failed', expect.any(Number), 'PLATFORM_5XX',
    );
  });

  /** 确认票漂移（2026-09-04 生产那次要查的码）与本批新加的超时码，都必须看得见。 */
  it.each(['CONFIRM_PARAMS_DRIFTED', 'TOOL_TIMEOUT'])('%s 要进错误码标签', (code) => {
    const metrics = { recordTool: vi.fn() };
    vi.spyOn(Logger.prototype, 'warn').mockImplementation(() => undefined);
    const observer = new ToolExecutionLogger(metrics as never);

    const startedAt = observer.start('codrive.work_item.save', context);
    observer.finish('codrive.work_item.save', context, startedAt, {
      content: [{ type: 'text', text: JSON.stringify({ ok: false, status: 'failed', result: null, error: { code } }) }],
    });

    expect(metrics.recordTool).toHaveBeenCalledWith(
      'codrive.work_item.save', 'failed', expect.any(Number), code,
    );
  });

  it('logs a readable successful response with the business result', () => {
    const log = vi.spyOn(Logger.prototype, 'log').mockImplementation(() => undefined);
    vi.spyOn(Date, 'now').mockReturnValueOnce(1000).mockReturnValueOnce(1017);
    const observer = createObserver();

    const startedAt = observer.start('codrive.requirement.context', context);
    observer.finish('codrive.requirement.context', context, startedAt, {
      content: [{
        type: 'text',
        text: JSON.stringify({
          ok: true,
          status: 'succeeded',
          result: { description: 'must-not-log' },
          error: null,
        }),
      }],
    });

    expect(log).toHaveBeenCalledTimes(2);
    const output = log.mock.calls.flat().join(' ');
    expect(output).toContain('[MCP response] codrive.requirement.context -> succeeded 17ms');
    expect(output).toContain('result:');
    expect(output).toContain('"description": "must-not-log"');
  });

  it('logs readable request parameters and redacts sensitive fields', () => {
    const log = vi.spyOn(Logger.prototype, 'log').mockImplementation(() => undefined);
    vi.spyOn(Date, 'now').mockReturnValue(1000);
    const observer = createObserver();

    observer.start('codrive.requirement.context', context, {
      title: 'Improve Agent logging',
      access_token: 'secret-access-token',
      nested: { password: 'secret-password' },
      headers: { 'X-MCP-Service-Token': 'service-value-123' },
      businessAccessToken: 'business-value-456',
      apiKey: 'api-value-789',
    });

    expect(log).toHaveBeenCalledOnce();
    const output = log.mock.calls.flat().join(' ');
    expect(output).toContain(
      '[MCP request] codrive.requirement.context started req=request-1 run=run-1 client=agent-orchestrator',
    );
    expect(output).toContain('params:');
    expect(output).toContain('"title": "Improve Agent logging"');
    expect(output).toContain('"access_token": "[REDACTED]"');
    expect(output).toContain('"password": "[REDACTED]"');
    expect(output).toContain('"X-MCP-Service-Token": "[REDACTED]"');
    expect(output).toContain('"businessAccessToken": "[REDACTED]"');
    expect(output).toContain('"apiKey": "[REDACTED]"');
    expect(output).not.toContain('secret-access-token');
    expect(output).not.toContain('secret-password');
    expect(output).not.toContain('service-value-123');
    expect(output).not.toContain('business-value-456');
    expect(output).not.toContain('api-value-789');
  });

  it('never logs Context request or response payloads', () => {
    const log = vi.spyOn(Logger.prototype, 'log').mockImplementation(() => undefined);
    vi.spyOn(Date, 'now').mockReturnValueOnce(1000).mockReturnValueOnce(1010);
    const observer = createObserver();

    const startedAt = observer.start('codrive.context.search', context, {
      query: 'must-not-log-query',
      cursor: 'scur2_must-not-log',
    });
    observer.finish('codrive.context.search', context, startedAt, {
      content: [{
        type: 'text',
        text: JSON.stringify({
          ok: true,
          status: 'succeeded',
          result: {
            hits: [{ snippet: 'must-not-log-snippet', evidence_handle: 'evh2_must-not-log' }],
          },
          error: null,
        }),
      }],
    });

    const output = log.mock.calls.flat().join(' ');
    expect(output).toContain('codrive.context.search started');
    expect(output).toContain('codrive.context.search -> succeeded 10ms');
    expect(output).not.toContain('params:');
    expect(output).not.toContain('result:');
    expect(output).not.toContain('must-not-log');
  });

  it('never logs payloads for Cursor Context aliases', () => {
    const log = vi.spyOn(Logger.prototype, 'log').mockImplementation(() => undefined);
    const observer = createObserver();

    observer.start('codrive_context_read', context, {
      evidence_handle: 'evh2_must-not-log',
    });

    const output = log.mock.calls.flat().join(' ');
    expect(output).toContain('codrive_context_read started');
    expect(output).not.toContain('evh2_must-not-log');
    expect(output).not.toContain('params:');
  });

  it('bounds large request values so one call cannot flood logs', () => {
    const log = vi.spyOn(Logger.prototype, 'log').mockImplementation(() => undefined);
    const observer = createObserver();

    observer.start('codrive.requirement.context', context, {
      description: 'x'.repeat(20_000),
      items: Array.from({ length: 100 }, (_, index) => ({ index })),
    });

    const output = String(log.mock.calls[0]?.[0]);
    expect(output.length).toBeLessThan(12_000);
    expect(output).toContain('[TRUNCATED');
  });

  it('degrades hostile payloads without affecting tool execution', () => {
    const log = vi.spyOn(Logger.prototype, 'log').mockImplementation(() => undefined);
    const observer = createObserver();
    const hostile = Object.defineProperty({}, 'value', {
      enumerable: true,
      get: () => { throw new Error('payload getter failed'); },
    });

    expect(() => observer.start('codrive.requirement.context', context, hostile)).not.toThrow();
    expect(String(log.mock.calls[0]?.[0])).toContain('[UNSERIALIZABLE]');
  });

  it('omits secret-bearing request, run, and client identifiers', () => {
    const log = vi.spyOn(Logger.prototype, 'log').mockImplementation(() => undefined);
    const observer = createObserver();
    const unsafeContext = {
      clientId: 'client=Bearer-client-secret',
      requestId: 'request Bearer-request-secret',
      runId: 'run?confirmation-secret',
    };

    observer.start('codrive.requirement.context', unsafeContext);

    const output = log.mock.calls.flat().join(' ');
    expect(output).toContain('[MCP request] codrive.requirement.context started');
    expect(output).not.toContain('req=');
    expect(output).not.toContain('run=');
    expect(output).not.toContain('client=');
    expect(output).not.toContain('Bearer');
    expect(output).not.toContain('confirmation-secret');
  });

  it('warns with stable action and error codes but omits sensitive details', () => {
    const warn = vi.spyOn(Logger.prototype, 'warn').mockImplementation(() => undefined);
    vi.spyOn(Date, 'now').mockReturnValue(2000);
    const observer = createObserver();
    const secret = 'confirmation-token=secret';

    observer.finish('codrive.requirement.update', context, 1990, {
      isError: true,
      content: [{
        type: 'text',
        text: JSON.stringify({
          ok: false,
          status: 'failed',
          action_id: actionId,
          error: { code: 'OBJECT_VERSION_CONFLICT', details: secret },
          result: null,
        }),
      }],
    });

    expect(warn).toHaveBeenCalledWith(expect.stringContaining(
      `-> failed 10ms req=request-1 run=run-1 action=${actionId} error=OBJECT_VERSION_CONFLICT`,
    ));
    expect(warn.mock.calls.flat().join(' ')).not.toContain(secret);
  });

  it('omits malformed action IDs and arbitrary result error codes', () => {
    const warn = vi.spyOn(Logger.prototype, 'warn').mockImplementation(() => undefined);
    vi.spyOn(Date, 'now').mockReturnValue(2010);
    const observer = createObserver();

    observer.finish('codrive.requirement.update', context, 2000, {
      isError: true,
      content: [{
        type: 'text',
        text: JSON.stringify({
          ok: false,
          status: 'failed',
          action_id: 'act_secret_confirmation-token',
          error: { code: 'SECRET_BEARER_TOKEN' },
        }),
      }],
    });

    const output = warn.mock.calls.flat().join(' ');
    expect(output).toContain('-> failed 10ms req=request-1 run=run-1');
    expect(output).not.toContain('action=');
    expect(output).not.toContain('error=');
    expect(output).not.toContain('confirmation-token');
    expect(output).not.toContain('SECRET_BEARER_TOKEN');
  });

  it('warns with exception type without logging its message', () => {
    const warn = vi.spyOn(Logger.prototype, 'warn').mockImplementation(() => undefined);
    vi.spyOn(Date, 'now').mockReturnValue(3005);
    const observer = createObserver();

    observer.exception(
      'codrive.audit.list',
      context,
      3000,
      new TypeError('Bearer secret-token'),
    );

    expect(warn).toHaveBeenCalledWith(expect.stringContaining(
      '-> exception 5ms req=request-1 run=run-1 error=TypeError',
    ));
    expect(warn.mock.calls.flat().join(' ')).not.toContain('secret-token');
  });

  it('replaces a secret-bearing mutable Error.name with UnknownError', () => {
    const warn = vi.spyOn(Logger.prototype, 'warn').mockImplementation(() => undefined);
    vi.spyOn(Date, 'now').mockReturnValue(3010);
    const observer = createObserver();
    const error = new Error('safe message is also omitted');
    error.name = 'Bearer confirmation-secret';

    observer.exception('codrive.audit.list', context, 3000, error);

    const output = warn.mock.calls.flat().join(' ');
    expect(output).toContain('error=UnknownError');
    expect(output).not.toContain('Bearer');
    expect(output).not.toContain('confirmation-secret');
    expect(output).not.toContain('safe message');
  });
});

it('logs privileged BUG reads as credential metadata without payloads', () => {
    const log = vi.spyOn(Logger.prototype, 'log').mockImplementation(() => undefined);
    const observer = createObserver();
    const ctx = { ...context, metadataOnly: true, credentialId: 'cred-8592', userId: 'recipient-8592' };
    const started = observer.start('codrive.bug.search', ctx, { keyword: 'PRIVATE_QUERY' });
    observer.finish('codrive.bug.search', ctx, started, {
        content: [{ type: 'text', text: JSON.stringify({ ok: true, status: 'succeeded', result: { items: [{ description: 'PRIVATE_BUG_BODY' }], total: 125 } }) }],
    });
    const output = log.mock.calls.flat().join(' ');
    expect(output).not.toContain('PRIVATE_');
    expect(output).toContain('cred-8592');
    expect(output).toContain('recipient-8592');
    expect(output).toContain('result_count=1');
    log.mockRestore();
});
