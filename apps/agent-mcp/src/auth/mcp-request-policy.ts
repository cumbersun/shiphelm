import { HttpException } from '@nestjs/common';
import { isAgentMcpWriteTool } from '../tools/tool-catalog';

export class McpJSONRPCRequestException extends HttpException {
  constructor(
    readonly rpcCode: number,
    readonly rpcMessage: string,
    status = 400,
  ) {
    super(rpcMessage, status);
  }
}

export function mcpRequestCost(body: unknown, maxBatchSize: number): number {
  if (!Array.isArray(body)) return 1;
  if (body.length > maxBatchSize) {
    throw new McpJSONRPCRequestException(-32600, `Batch size must not exceed ${maxBatchSize}`);
  }
  if (body.some(isWriteToolCall)) {
    throw new McpJSONRPCRequestException(-32600, 'Write tools must be called outside JSON-RPC batch');
  }
  return Math.max(1, body.length);
}

export function jsonRpcRequestIds(body: unknown): Array<string | number | null> {
  const values = Array.isArray(body) ? body : [body];
  return values.flatMap((value) => {
    if (!value || typeof value !== 'object' || Array.isArray(value)) return [];
    if (!Object.prototype.hasOwnProperty.call(value, 'id')) return [];
    const id = (value as Record<string, unknown>).id;
    return typeof id === 'string' || typeof id === 'number' || id === null ? [id] : [];
  });
}

function isWriteToolCall(value: unknown): boolean {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return false;
  const request = value as Record<string, unknown>;
  if (request.method !== 'tools/call') return false;
  const params = request.params;
  return !!params
    && typeof params === 'object'
    && !Array.isArray(params)
    && isAgentMcpWriteTool((params as Record<string, unknown>).name);
}
