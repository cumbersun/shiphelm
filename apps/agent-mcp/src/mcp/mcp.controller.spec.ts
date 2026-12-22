import { describe, expect, it, vi } from 'vitest';
import { writeMcpTransportError } from './mcp.controller';

describe('McpController transport failure response', () => {
  it('returns a stable JSON-RPC internal error without exception details', () => {
    const response = fakeResponse();

    writeMcpTransportError(
      response.value,
      { method: 'POST', url: '/agent-mcp/mcp' } as never,
      { jsonrpc: '2.0', id: 7, method: 'tools/list' },
    );

    expect((response.value as unknown as { statusCode: number }).statusCode).toBe(500);
    expect(response.setHeader).toHaveBeenCalledWith(
      'Content-Type',
      'application/json; charset=utf-8',
    );
    expect(response.end).toHaveBeenCalledWith(JSON.stringify({
      jsonrpc: '2.0',
      id: 7,
      error: { code: -32603, message: 'Internal error' },
    }));
  });

  it('does not emit a JSON-RPC body for a notification', () => {
    const response = fakeResponse();

    writeMcpTransportError(
      response.value,
      { method: 'POST', url: '/agent-mcp/mcp' } as never,
      { jsonrpc: '2.0', method: 'notifications/initialized' },
    );

    expect((response.value as unknown as { statusCode: number }).statusCode).toBe(202);
    expect(response.end).toHaveBeenCalledWith();
  });

  it('returns one internal error per request id in a mixed batch', () => {
    const response = fakeResponse();

    writeMcpTransportError(
      response.value,
      { method: 'POST', url: '/agent-mcp/mcp' } as never,
      [
        { jsonrpc: '2.0', id: 7, method: 'tools/list' },
        { jsonrpc: '2.0', method: 'notifications/initialized' },
        { jsonrpc: '2.0', id: null, method: 'tools/list' },
      ],
    );

    expect((response.value as unknown as { statusCode: number }).statusCode).toBe(500);
    expect(response.end).toHaveBeenCalledWith(JSON.stringify([
      { jsonrpc: '2.0', id: 7, error: { code: -32603, message: 'Internal error' } },
      { jsonrpc: '2.0', id: null, error: { code: -32603, message: 'Internal error' } },
    ]));
  });

  it('does not emit a body when a failed batch contains only notifications', () => {
    const response = fakeResponse();

    writeMcpTransportError(
      response.value,
      { method: 'POST', url: '/agent-mcp/mcp' } as never,
      [
        { jsonrpc: '2.0', method: 'notifications/initialized' },
        { jsonrpc: '2.0', method: 'notifications/cancelled' },
      ],
    );

    expect((response.value as unknown as { statusCode: number }).statusCode).toBe(202);
    expect(response.end).toHaveBeenCalledWith();
  });

  it('returns an explicit internal error for standard GET stream setup failures', () => {
    const response = fakeResponse();

    writeMcpTransportError(
      response.value,
      { method: 'GET', url: '/agent-mcp/mcp' } as never,
      undefined,
    );

    expect((response.value as unknown as { statusCode: number }).statusCode).toBe(500);
    expect(response.setHeader).toHaveBeenCalledWith(
      'Content-Type',
      'application/json; charset=utf-8',
    );
    expect(response.end).toHaveBeenCalledWith(JSON.stringify({
      jsonrpc: '2.0',
      id: null,
      error: { code: -32603, message: 'Internal error' },
    }));
  });

  it('destroys a partially written response instead of appending another body', () => {
    const response = fakeResponse({ headersSent: true });

    writeMcpTransportError(
      response.value,
      { method: 'POST', url: '/agent-mcp/mcp' } as never,
      { jsonrpc: '2.0', id: 1 },
    );

    expect(response.destroy).toHaveBeenCalledOnce();
    expect(response.end).not.toHaveBeenCalled();
  });
});

function fakeResponse(initial: { headersSent?: boolean } = {}) {
  const setHeader = vi.fn();
  const end = vi.fn();
  const destroy = vi.fn();
  const value = {
    statusCode: 200,
    writableEnded: false,
    destroyed: false,
    headersSent: initial.headersSent ?? false,
    setHeader,
    end,
    destroy,
  } as never;
  return { value, setHeader, end, destroy };
}
