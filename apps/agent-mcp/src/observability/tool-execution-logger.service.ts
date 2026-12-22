import { Injectable, Logger, Optional } from '@nestjs/common';
import type { McpToolResult } from '../tools/mcp-tool.interface';
import {
  sanitizeActionId,
  sanitizeErrorCode,
} from './safe-log';
import { formatToolLog } from './compact-log';
import { McpMetricsService } from './mcp-metrics.service';
import { formatReadablePayload } from './readable-payload';
import { isAgentMcpContextTool } from '../tools/tool-catalog';

export interface ToolLogContext {
  metadataOnly?: boolean;
  credentialId?: string;
  userId?: string;
  clientId?: string;
  requestId: string;
  runId?: string;
  rpcRequestId?: string;
}

@Injectable()
export class ToolExecutionLogger {
  private readonly logger = new Logger(ToolExecutionLogger.name);

  constructor(
    @Optional() private readonly metrics?: McpMetricsService,
  ) {}

  start(tool: string, context: ToolLogContext, params: unknown = {}): number {
    const startedAt = Date.now();
    if (context.metadataOnly || isAgentMcpContextTool(tool) || tool === 'codrive.abee.daily.submit') {
      this.logger.log(`[MCP request] ${formatToolLog({
        phase: 'start',
        tool,
        ...compactContext(context),
      })}`);
      return startedAt;
    }
    this.logger.log([
      `[MCP request] ${formatToolLog({
        phase: 'start',
        tool,
        ...compactContext(context),
      })}`,
      'params:',
      formatReadablePayload(params),
    ].join('\n'));
    return startedAt;
  }

  finish(
    tool: string,
    context: ToolLogContext,
    startedAt: number,
    result: McpToolResult,
  ): void {
    const summary = summarizeToolResult(result);
    const durationMs = elapsed(startedAt);
    const summaryLine = `[MCP response] ${formatToolLog({
      phase: 'finish',
      tool,
      ...compactContext(context),
      status: summary.status,
      durationMs,
      actionId: summary.actionId,
      errorCode: summary.errorCode,
      ...(context.metadataOnly ? { resultCount: resultCount(result) } : {}),
    })}`;
    // Context tools carry natural-language queries, snippets, full content and
    // opaque cursors/handles. None of those values may enter application logs.
    const line = context.metadataOnly || isAgentMcpContextTool(tool) || tool === 'codrive.abee.daily.submit'
      ? summaryLine
      : `${summaryLine}\nresult:\n${formatReadablePayload(toolResultPayload(result))}`;
    this.metrics?.recordTool(tool, summary.status, durationMs, summary.errorCode);
    if (summary.status === 'failed') this.logger.warn(line);
    else this.logger.log(line);
  }

  exception(
    tool: string,
    context: ToolLogContext,
    startedAt: number,
    error: unknown,
  ): void {
    const durationMs = elapsed(startedAt);
    this.metrics?.recordTool(tool, 'exception', durationMs);
    this.logger.warn(`[MCP exception] ${formatToolLog({
      phase: 'exception',
      tool,
      ...compactContext(context),
      status: 'exception',
      durationMs,
      errorName: error instanceof Error ? error.name : undefined,
    })}`);
  }
}

function toolResultPayload(result: McpToolResult): unknown {
  if (result.structuredContent !== undefined) return result.structuredContent;
  if (result.content.length === 1) {
    try {
      return JSON.parse(result.content[0]?.text ?? '');
    } catch {
      return result.content[0]?.text ?? '';
    }
  }
  return result.content;
}

function compactContext(context: ToolLogContext) {
  return {
    requestId: context.requestId,
    runId: context.runId,
    clientId: context.clientId,
    rpcRequestId: context.rpcRequestId,
    credentialId: context.credentialId,
    userId: context.userId,
  };
}

function elapsed(startedAt: number): number {
  return Math.max(0, Date.now() - startedAt);
}

function summarizeToolResult(result: McpToolResult): {
  status: 'succeeded' | 'failed' | 'input_required';
  actionId?: string;
  errorCode?: string;
} {
  const fallback = { status: result.isError ? 'failed' : 'succeeded' } as const;
  try {
    const parsed = JSON.parse(result.content[0]?.text ?? '') as Record<string, unknown>;
    const error = parsed.error && typeof parsed.error === 'object'
      ? parsed.error as Record<string, unknown>
      : undefined;
    // resultType === 'input_required' 是 envelope 自己的"待用户确认"信号位
    // （见 result.ts 的 McpEnvelope.resultType）。它的 envelope 里 status 确实是
    // failed——那是给模型看的"本次没写入"，不是给运维看的"出故障了"。
    // 拿它当失败统计，写操作每次都会凭空贡献一条 failed，失败率彻底失真。
    if (parsed.resultType === 'input_required') {
      return {
        status: 'input_required',
        actionId: sanitizeActionId(parsed.action_id),
        errorCode: sanitizeErrorCode(error?.code),
      };
    }
    return {
      status: result.isError || parsed.status === 'failed' ? 'failed' : 'succeeded',
      actionId: sanitizeActionId(parsed.action_id),
      errorCode: sanitizeErrorCode(error?.code),
    };
  } catch {
    return fallback;
  }
}

function resultCount(result: McpToolResult): number {
  const payload = toolResultPayload(result) as { result?: { items?: unknown[]; id?: string } } | undefined;
  if (Array.isArray(payload?.result?.items)) return payload.result.items.length;
  return payload?.result?.id ? 1 : 0;
}
