import {
  Controller,
  Get,
  Inject,
  Injectable,
  Logger,
  Post,
  Req,
  Res,
  UseGuards,
} from '@nestjs/common';
import { StreamableHTTPServerTransport } from '@modelcontextprotocol/sdk/server/streamableHttp.js';
import type { FastifyReply, FastifyRequest } from 'fastify';
import { Statistics, observeResponse } from '../observability/statistics';
import { UserTokenGuard } from '../auth/user-token.guard';
import { McpRateLimitGuard } from '../auth/mcp-rate-limit.guard';
import { McpRequestOriginGuard } from '../auth/mcp-request-origin.guard';
import { getUserContext } from '../auth/user-context';
import { jsonRpcRequestIds, McpJSONRPCRequestException } from '../auth/mcp-request-policy';
import { McpMetricsService } from '../observability/mcp-metrics.service';
import { formatSafeLog, sanitizeClientId, sanitizeErrorName, sanitizeTraceId } from '../observability/safe-log';
import { formatToolLog } from '../observability/compact-log';
import { CONTEXT_MCP_TOOL, type McpTool } from '../tools/mcp-tool.interface';
import { AppConfigService } from '../config/config.service';
import { McpConcurrencyService, type McpSlotKind } from './mcp-concurrency.service';
import { AGENT_MCP_TOOL_NAMES } from '../tools/tool-catalog';
import {
  type McpServerCreateOptions,
  McpServerFactory,
} from './mcp-server.factory';
import {
  CONTEXT_MCP_HTTP_ROUTE,
  CONTEXT_MCP_SERVER_NAME,
  CURSOR_MCP_HTTP_ROUTE,
  MCP_HTTP_ROUTE,
  mcpSurfaceForPath,
} from './mcp-routes';

const CONTEXT_MCP_INSTRUCTIONS = [
  'Codrive Context MCP exposes exactly three tools: codrive.context.browse, codrive.context.search, and codrive.context.read.',
  'Use browse to navigate an authorized directory without reading content.',
  'Use search then read when finding evidence by text; pass only the returned evidence_handle to read.',
  'Put status, assignee, time, and object type constraints in search filters rather than the natural-language query.',
  'If read returns STALE_EVIDENCE, run search again.',
  'When both text and structuredContent are present, treat structuredContent as authoritative.',
].join(' ');

@Injectable()
export class McpTransportControllerSupport {
  private readonly logger = new Logger(McpTransportControllerSupport.name);

  constructor(
    private readonly factory: McpServerFactory,
    private readonly metrics: McpMetricsService,
    private readonly concurrency: McpConcurrencyService,
    private readonly config: AppConfigService,
  ) {}

  async handleTransport(
    req: FastifyRequest,
    reply: FastifyReply,
    createOptions: McpServerCreateOptions = {},
  ): Promise<void> {
    // 先记进口流量，**放在取槽位之前**——被 503 挡掉的也是真实到达的请求，
    // 漏掉它们会让「压力有多大」这个问题恰好在出事时失真。
    for (const method of requestLabelsOf(req.method, req.body)) this.metrics.recordRequest(method);
    // 工具名单独记一笔：SDK 的 schema 校验不过时工具 handle() 压根不执行，
    // tool_calls_total 看不到这类失败（见 recordToolRequest 的注释）。
    for (const tool of toolNamesOf(req.body)) this.metrics.recordToolRequest(tool);

    const host = req.headers.host ?? '';
    const origin = typeof req.headers.origin === 'string' ? req.headers.origin : undefined;
    const slotKind = slotKindOf(req.method);
    // 我们不提供服务端主动推送的常驻通道,按规范对 GET 回 405。
    //
    // **为什么要关掉它**:transport 是无状态 + JSON 响应模式,工具结果在 POST 响应体里
    // 就回完了;全仓没有任何 notification / elicitation / sampling / progress 的发送点。
    // 这条通道对我们一个字节都不传,客户端却会一直挂着——2026-09-21 生产上 41 条常驻连接
    // 全是它,把 64 格并发占掉 64%,等于把"同时能处理多少请求"变成了"最多几个人开着客户端"。
    //
    // 而且它连着的是一份**建连那一刻**校验过的凭据:流一旦开着,后续不再校验,
    // 用户把 token 删了那条连接照样活着。不提供这条通道,这个问题一并没有了。
    if (slotKind === 'sse' && !this.config.mcpSseStreamEnabled) {
      // 留一条痕：谁在试图开这条流。这既是"关掉之后有没有客户端不适应"的观测点，
      // 也顺手回答"Abee/limen 到底会不会来开流"——之前那句只是猜的。
      const refusedClient = sanitizeClientId(req.headers['x-mcp-client-id']);
      const refusedRequestId = sanitizeTraceId(req.headers['x-request-id']);
      this.logger.log(
        'mcp.sse.refused sse_stream -> 405'
        + (refusedClient ? ` client=${refusedClient}` : '')
        + (refusedRequestId ? ` request_id=${refusedRequestId}` : ''),
      );
      reply.raw.statusCode = 405;
      reply.raw.setHeader('Allow', 'POST');
      reply.raw.setHeader('Content-Type', 'application/json; charset=utf-8');
      reply.hijack();
      reply.raw.end(JSON.stringify({
        jsonrpc: '2.0',
        id: null,
        error: {
          code: -32000,
          message: 'This server does not offer a standalone SSE stream; use POST.',
        },
      }));
      return;
    }
    // 开着的时候才占槽,且占的是 SSE 自己那份额度,不跟 RPC 抢。
    const slotId = this.concurrency.acquire(slotKind);
    if (slotId === null) {
      throw new McpJSONRPCRequestException(-32001, 'MCP server is busy', 503);
    }
    // 建连/断连各留一条，**只为回答"这些常驻连接是谁的"**。
    //
    // 2026-09-21 上线首日实测：生产 in_flight=36 且 sse_stream=36——64 格并发里
    // 有 36 格被闲着的 SSE 占死（56%），余量不到一半，而 2026-09-20 那次正是攒满后
    // 整个端点对所有调用方 503、只能重启。但查到这一步就卡住了：**建连不落任何日志，
    // 能数出条数、数不出归属**，调容量只能拍脑袋。
    //
    // 只打 client_id（已在 safe-log 白名单里）与当下的占用数；**不打凭据 id**——
    // 那是能定位到具体人的标识，进日志是另一个性质的决定，不在本次范围。
    // 按 client_id 累计 open 减 close，就能算出各类客户端各占几格。
    const sseClientId = slotKind === 'sse'
      ? sanitizeClientId(req.headers['x-mcp-client-id'])
      : undefined;
    const sseOpenedAt = Date.now();
    if (slotKind === 'sse') {
      // 半开连接的兜底：没有它，合盖/断网这类不发 FIN 的断开会让这一格占到重启为止。
      this.enableSseKeepAlive(reply.raw);
      this.logger.log(`mcp.sse.open ${formatToolLog({
        phase: 'start',
        tool: 'sse_stream',
        clientId: sseClientId,
        requestId: sanitizeTraceId(req.headers['x-request-id']),
      })} in_flight=${this.concurrency.inUse()} in_flight_sse=${this.concurrency.sseInUse()}`);
    }

    // 槽位只还一次，且**不依赖 handleRequest 是否返回**。
    //
    // 2026-09-20 生产事故：槽位攒到上限后整个 MCP 端点对所有调用方 503，只能重启恢复。
    // 原因是 release() 排在 `await transport.handleRequest(...)` 之后的 finally 里——
    // handleRequest 内部是 Hono 的 getRequestListener，等响应写完才 resolve；
    // 客户端在响应写到一半断开时（tools/list 响应 ~515KB，很容易写不完）它不返回，
    // finally 根本进不去，槽位永久丢失。
    //
    // 注意不是"关闭挂住"：transport.close() 内部是纯同步的，server.close() 只是
    // await 它，两者都挂不住（已读 SDK 1.30 源码确认）。所以修法不是给关闭加超时，
    // 而是让释放由**响应关闭**与**handler 返回**两个事件里先到的那个触发。
    // 响应的 'close' 事件在连接结束/中断时一定会发，这条路不会漏。
    let slotReleased = false;
    const releaseSlot = (): void => {
      if (slotReleased) return;
      slotReleased = true;
      // 带句柄归还：摘掉的必须是**这个请求自己**占的那一格。
      // 早先无参的 release() 摘的是最早的一格，有泄漏时会摘走陈旧槽位的时刻，
      // 把"最老槽位年龄"洗回 0，抹掉泄漏唯一的证据。
      this.concurrency.release(slotId);
      if (slotKind === 'sse') {
        // 断连也要留痕：只有成对才能算出"此刻各客户端各占几格"。
        // 这里不走 formatToolLog：它的 appendTrace 只在 phase='start' 时打 client=，
        // 而断连这条**必须带 client**，否则 open/close 配不成对，就算不出各客户端各占几格。
        this.logger.log(
          `mcp.sse.close sse_stream -> closed ${Date.now() - sseOpenedAt}ms`
          + (sseClientId ? ` client=${sseClientId}` : '')
          + ` in_flight=${this.concurrency.inUse()} in_flight_sse=${this.concurrency.sseInUse()}`,
        );
      }
    };

    let server: ReturnType<McpServerFactory['create']>;
    let transport: StreamableHTTPServerTransport;
    try {
      server = this.factory.create(createOptions);
      transport = new StreamableHTTPServerTransport({
        sessionIdGenerator: undefined,
        enableJsonResponse: true,
        allowedHosts: [host],
        ...(origin ? { allowedOrigins: [origin] } : {}),
        enableDnsRebindingProtection: true,
      });
    } catch (error) {
      releaseSlot();
      throw error;
    }

    let closing: Promise<void> | undefined;
    const closeResources = (): Promise<void> => {
      if (!closing) {
        closing = Promise.allSettled([
          Promise.resolve().then(() => transport.close()),
          Promise.resolve().then(() => server.close()),
        ]).then(() => undefined);
      }
      return closing;
    };
    // 连接断了就立刻还槽位：此刻请求已经结束，再等 handleRequest 没有意义，
    // 而它恰恰可能永远不返回。
    const onResponseClose = (): void => {
      void closeResources();
      releaseSlot();
    };
    reply.raw.once('close', onResponseClose);

    try {
      const context = getUserContext();
      if (context && typeof transport.send === 'function') {
        const send = transport.send.bind(transport);
        transport.send = async (message, options) => {
          try {
            if ('id' in message) observeResponse(context, message as Parameters<typeof observeResponse>[1]);
          } catch { /* Observability cannot change the protocol response. */ }
          return send(message, options);
        };
      }
      await server.connect(transport);
      reply.hijack();
      await transport.handleRequest(req.raw, reply.raw, req.body);
    } catch (error) {
      try {
        this.metrics.recordTransportError();
        this.logger.warn(formatSafeLog('mcp.transport.error', {
          request_id: getUserContext()?.requestId,
          error_name: sanitizeErrorName(error instanceof Error ? error.name : undefined),
        }));
      } catch {
        // Observability must never change the protocol response.
      }
      writeMcpTransportError(reply.raw, req, req.body);
    } finally {
      reply.raw.off('close', onResponseClose);
      // 关闭当前挂不住，这里的超时是防未来 SDK 改成异步后又把释放卡在这一行之前。
      try {
        await this.closeWithTimeout(closeResources);
      } finally {
        releaseSlot();
      }
    }
  }

  /**
   * 给 SSE 长连接打开 TCP keepalive，让**半开**连接也能走到已有的槽位归还路径上。
   *
   * 归还挂在响应的 'close' 上，而 'close' 要等 socket 真的结束。客户端正常退出会发 FIN，
   * 这条没问题；但笔记本合盖、VPN 断、NAT 表项过期都**不发 FIN**，socket 停在半开状态，
   * 'close' 永远不来——2026-09-21 生产上累计建连 47、只释放过 7，占住的那些就是这么来的。
   * 内核探测判死后触发 'close'，剩下的路径一行都不用改。
   *
   * 只设空闲时长，探测间隔与次数用系统默认（Linux 75s × 9），不额外暴露成配置：
   * 那两个旋钮调错会误杀正常连接，而空闲时长足够把"多久发现死连接"控制在可接受范围。
   */
  private enableSseKeepAlive(response: FastifyReply['raw']): void {
    const idleMs = this.config.mcpSseKeepAliveMs;
    // 写成 >0 而不是 <=0：配置缺失时是 undefined，`undefined <= 0` 为 false 会一路走下去。
    if (!(idleMs > 0)) return;
    // socket 可能已经没了（客户端在这之前就断开）；拿不到就算了，'close' 会照常触发。
    const socket = response.socket;
    if (!socket || typeof socket.setKeepAlive !== 'function') return;
    try {
      socket.setKeepAlive(true, idleMs);
    } catch {
      // keepalive 是兜底，设不上不能影响这条连接本身。
    }
  }

  /** 关闭传输资源，但绝不因此阻塞槽位归还。超时只打 warn，不改协议响应。 */
  private async closeWithTimeout(closeResources: () => Promise<void>): Promise<void> {
    const timeoutMs = this.config.mcpTransportCloseTimeoutMs;
    if (timeoutMs <= 0) {
      await closeResources().catch(() => undefined);
      return;
    }
    let timer: ReturnType<typeof setTimeout> | undefined;
    const timedOut = new Promise<'timeout'>((resolve) => {
      timer = setTimeout(() => resolve('timeout'), timeoutMs);
      timer.unref?.();
    });
    try {
      const outcome = await Promise.race([
        closeResources().then(() => 'closed' as const).catch(() => 'closed' as const),
        timedOut,
      ]);
      if (outcome === 'timeout') {
        // 留痕：不打的话下次还是只能靠猜"关闭是不是卡住了"。
        // duration_ms 是 formatSafeLog 白名单里的键，这里放超时阈值。
        this.logger.warn(formatSafeLog('mcp.transport.close_timeout', {
          request_id: getUserContext()?.requestId,
          duration_ms: timeoutMs,
        }));
      }
    } finally {
      if (timer) clearTimeout(timer);
    }
  }
}

/** Public MCP endpoint with canonical codrive.* tool names. */
@Controller([MCP_HTTP_ROUTE, 'external/mcp'])
export class McpController {
  constructor(private readonly transportSupport: McpTransportControllerSupport) {}

  @Post()
  @UseGuards(Statistics, McpRequestOriginGuard, McpRateLimitGuard, UserTokenGuard)
  async handlePost(
    @Req() req: FastifyRequest,
    @Res() reply: FastifyReply,
  ): Promise<void> {
    await this.transportSupport.handleTransport(req, reply, { surface: 'standard' });
  }

  @Get()
  @UseGuards(Statistics, McpRequestOriginGuard, McpRateLimitGuard, UserTokenGuard)
  async handleGet(
    @Req() req: FastifyRequest,
    @Res() reply: FastifyReply,
  ): Promise<void> {
    await this.transportSupport.handleTransport(req, reply, { surface: 'standard' });
  }
}

/** Cursor compatibility endpoint exposing underscore aliases only. */
@Controller([CURSOR_MCP_HTTP_ROUTE, 'external/cursor/mcp'])
export class CursorMcpController {
  constructor(private readonly transportSupport: McpTransportControllerSupport) {}

  @Post()
  @UseGuards(Statistics, McpRequestOriginGuard, McpRateLimitGuard, UserTokenGuard)
  async handlePost(
    @Req() req: FastifyRequest,
    @Res() reply: FastifyReply,
  ): Promise<void> {
    await this.transportSupport.handleTransport(req, reply, { surface: 'cursor' });
  }

  @Get()
  @UseGuards(Statistics, McpRequestOriginGuard, McpRateLimitGuard, UserTokenGuard)
  async handleGet(
    @Req() req: FastifyRequest,
    @Res() reply: FastifyReply,
  ): Promise<void> {
    await this.transportSupport.handleTransport(req, reply, { surface: 'cursor' });
  }
}

/** 只暴露统一 browse/search/read 的只读 Context endpoint。 */
@Controller(CONTEXT_MCP_HTTP_ROUTE)
export class ContextMcpController {
  constructor(
    private readonly transportSupport: McpTransportControllerSupport,
    @Inject(CONTEXT_MCP_TOOL) private readonly contextTools: McpTool[],
  ) {}

  @Post()
  @UseGuards(McpRequestOriginGuard, McpRateLimitGuard, UserTokenGuard)
  async handlePost(
    @Req() req: FastifyRequest,
    @Res() reply: FastifyReply,
  ): Promise<void> {
    await this.transportSupport.handleTransport(req, reply, {
      surface: 'standard',
      tools: this.contextTools,
      name: CONTEXT_MCP_SERVER_NAME,
      instructions: CONTEXT_MCP_INSTRUCTIONS,
    });
  }
}

export function writeMcpTransportError(
  response: FastifyReply['raw'],
  request: Pick<FastifyRequest, 'method' | 'url'>,
  body: unknown,
): void {
  if (response.writableEnded || response.destroyed) return;
  if (response.headersSent) {
    response.destroy();
    return;
  }
  const ids = jsonRpcRequestIds(body);
  if (ids.length === 0) {
    const path = request.url.split(/[?#]/, 1)[0];
    if (mcpSurfaceForPath(path) === 'standard' && request.method === 'GET') {
      response.statusCode = 500;
      response.setHeader('Content-Type', 'application/json; charset=utf-8');
      response.end(JSON.stringify({
        jsonrpc: '2.0',
        id: null,
        error: { code: -32603, message: 'Internal error' },
      }));
      return;
    }
    response.statusCode = 202;
    response.end();
    return;
  }
  response.statusCode = 500;
  response.setHeader('Content-Type', 'application/json; charset=utf-8');
  const errors = ids.map((id) => ({
    jsonrpc: '2.0',
    id,
    error: { code: -32603, message: 'Internal error' },
  }));
  response.end(JSON.stringify(Array.isArray(body) ? errors : errors[0]));
}

/**
 * 进口计数的标签：先按 HTTP 方法分流，再从 JSON-RPC 体里取 method。
 *
 * **为什么要先分流**：MCP 的 streamable HTTP 传输里，`GET` 是服务端推送用的**长连接**，
 * `DELETE` 是结束会话，两者都没有请求体。把它们和普通 `POST` 混在一起记，会有两个后果：
 * 一是全部落进 `unknown`/`other`，读数等于什么都没说；
 * 二是更糟——GET 长连接会长期占着并发槽位，
 * **不把它单列出来，就会把「常驻不降的 in_flight」误判成泄漏**。
 */
/**
 * 从 JSON-RPC 体里取出 `tools/call` 的工具名，用于进口侧计数。
 *
 * 基数用工具目录兜死：认不出的一律归 `other`，不让畸形/恶意入参把标签打爆。
 * 与 rpcMethodsOf 一样全程容错——计数失败绝不能影响请求本身。
 */
function toolNamesOf(body: unknown): string[] {
    const one = (item: unknown): string | undefined => {
        if (!item || typeof item !== 'object') return undefined;
        const entry = item as { method?: unknown; params?: unknown };
        if (entry.method !== 'tools/call') return undefined;
        const params = entry.params && typeof entry.params === 'object'
            ? entry.params as { name?: unknown }
            : undefined;
        const name = params?.name;
        if (typeof name !== 'string' || name === '') return 'other';
        return AGENT_MCP_TOOL_NAMES.includes(name as never) ? name : 'other';
    };
    const items = Array.isArray(body) ? body : [body];
    return items.map(one).filter((name): name is string => name !== undefined);
}

/** `GET /mcp` 是 MCP streamable HTTP 的事件流，长期占槽是正常的。见 McpSlotKind。 */
function slotKindOf(httpMethod: unknown): McpSlotKind {
  return (typeof httpMethod === 'string' ? httpMethod.toUpperCase() : '') === 'GET' ? 'sse' : 'rpc';
}

function requestLabelsOf(httpMethod: unknown, body: unknown): string[] {
  const verb = typeof httpMethod === 'string' ? httpMethod.toUpperCase() : '';
  if (verb === 'GET') return ['sse_stream'];
  if (verb === 'DELETE') return ['session_delete'];
  return rpcMethodsOf(body);
}

/**
 * 从 JSON-RPC 请求体里取出 method，用于进口计数。
 *
 * 全程容错：body 可能是对象、可能是 batch 数组、可能压根不是 JSON-RPC
 * （解析失败、空体、畸形输入都可能）。取不到就记 `unknown`，
 * **绝不因为计数失败而影响请求本身**。
 */
function rpcMethodsOf(body: unknown): string[] {
  const one = (item: unknown): string => {
    if (!item || typeof item !== 'object') return 'unknown';
    const method = (item as { method?: unknown }).method;
    return typeof method === 'string' && method ? method : 'unknown';
  };
  if (Array.isArray(body)) {
    // JSON-RPC batch：一个 HTTP 请求里多条调用，逐条计数才对得上真实调用量。
    return body.length > 0 ? body.map(one) : ['unknown'];
  }
  return [one(body)];
}
