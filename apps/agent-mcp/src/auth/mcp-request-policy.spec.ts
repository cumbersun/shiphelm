import { describe, expect, it } from 'vitest';
import { McpJSONRPCRequestException, mcpRequestCost } from './mcp-request-policy';

const call = (id: number, name: string) => ({
  jsonrpc: '2.0', id, method: 'tools/call', params: { name, arguments: {} },
});

describe('MCP request policy', () => {
  it('charges one unit per batch entry', () => {
    expect(mcpRequestCost([call(1, 'codrive.requirement.list'), call(2, 'codrive.bug.search')], 20))
      .toBe(2);
  });

  it('rejects oversized batches', () => {
    expect(() => mcpRequestCost([{}, {}, {}], 2)).toThrow(McpJSONRPCRequestException);
  });

  it('rejects any batch containing a write tool', () => {
    expect(() => mcpRequestCost([
      call(1, 'codrive.requirement.list'),
      call(2, 'codrive.requirement.save'),
    ], 20)).toThrow('Write tools must be called outside JSON-RPC batch');
  });

  it('rejects any batch containing a Cursor write-tool alias', () => {
    expect(() => mcpRequestCost([
      call(1, 'codrive_requirement_list'),
      call(2, 'codrive_requirement_save'),
    ], 20)).toThrow('Write tools must be called outside JSON-RPC batch');
  });

  it('allows a single non-batch write request', () => {
    expect(mcpRequestCost(call(1, 'codrive.requirement.save'), 20)).toBe(1);
  });
});
