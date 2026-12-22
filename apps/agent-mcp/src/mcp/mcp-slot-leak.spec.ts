import { EventEmitter } from 'node:events';
import { Test } from '@nestjs/testing';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { AppConfigService } from '../config/config.service';
import { McpMetricsService } from '../observability/mcp-metrics.service';
import { McpServerFactory } from './mcp-server.factory';
import { McpTransportControllerSupport } from './mcp.controller';
import { McpConcurrencyService } from './mcp-concurrency.service';

/**
 * transport 由 controller 内部 new 出来，注入不进去，所以在模块层替掉。
 * `transportBehaviour` 让每条用例各自决定 handleRequest / close 的行为。
 */
const transportBehaviour: {
  handleRequestNeverResolves: boolean;
  closeNeverResolves: boolean;
  resolveHandleRequest: () => void;
} = {
  handleRequestNeverResolves: false,
  closeNeverResolves: false,
  resolveHandleRequest: () => undefined,
};

vi.mock('@modelcontextprotocol/sdk/server/streamableHttp.js', () => ({
  StreamableHTTPServerTransport: class {
    handleRequest(): Promise<void> {
      if (!transportBehaviour.handleRequestNeverResolves) return Promise.resolve();
      return new Promise<void>((resolve) => {
        transportBehaviour.resolveHandleRequest = resolve;
      });
    }

    close(): Promise<void> {
      if (transportBehaviour.closeNeverResolves) return new Promise<void>(() => undefined);
      return Promise.resolve();
    }
  },
}));

// vi.mock 会被 vitest 提升到 import 之前，所以这里用普通静态导入即可
// （顶层 await 过不了仓库的 tsc 配置）。

/**
 * 2026-09-20 生产事故的回归：agent-mcp 并发槽位泄漏，攒满 64 个后整个 MCP 端点
 * 对所有调用方返回 503，只能重启 Pod 恢复。
 *
 * 机理（已读 SDK 1.30 源码确认）：`release()` 原本排在
 * `await transport.handleRequest(...)` 之后的 finally 里。handleRequest 内部是
 * Hono 的 getRequestListener，要等响应写完才 resolve；客户端在响应写到一半断开时
 * （tools/list 响应 ~515KB，很容易写不完）它不返回，finally 进不去，槽位永久丢失。
 * **不是"关闭挂住"**——transport.close() 内部是纯同步的，挂不住。
 *
 * 这几条钉的是同一件事：**槽位归还不得依赖任何可能不返回的 await**。
 */
describe('MCP 传输层并发槽位不会泄漏', () => {
  beforeEach(() => {
    transportBehaviour.handleRequestNeverResolves = false;
    transportBehaviour.closeNeverResolves = false;
    transportBehaviour.resolveHandleRequest = () => undefined;
  });

  it('handleRequest 永不返回时，连接关闭就把槽位还回来', async () => {
    transportBehaviour.handleRequestNeverResolves = true;
    const h = harness();

    const inflight = h.support.handleTransport(h.req, h.reply);
    await tick();
    expect(h.concurrency.inUse()).toBe(1);

    // 客户端断开：Node 一定会在响应上发 'close'
    h.rawResponse.emit('close');
    await tick();
    expect(h.concurrency.inUse()).toBe(0);

    // 事后 handler 终于返回，不得重复归还同一个槽位
    transportBehaviour.resolveHandleRequest();
    await inflight;
    expect(h.concurrency.inUse()).toBe(0);
  });

  it('关闭资源永不 resolve 时，handler 返回后仍然归还槽位', async () => {
    transportBehaviour.closeNeverResolves = true;
    const h = harness();

    await h.support.handleTransport(h.req, h.reply);

    expect(h.concurrency.inUse()).toBe(0);
  });

  it('连续 N 次"关闭挂起"之后仍取得到槽位（不会攒满 503）', async () => {
    transportBehaviour.closeNeverResolves = true;
    const limit = 4;
    const concurrency = new CountingConcurrency(limit);

    for (let i = 0; i < limit * 3; i += 1) {
      const h = harness({ concurrency });
      await h.support.handleTransport(h.req, h.reply);
    }

    expect(concurrency.inUse()).toBe(0);
    expect(concurrency.acquire()).not.toBeNull();
  });

  it('创建 server 就失败时，也要把刚取的槽位还回去', async () => {
    const h = harness({ factoryThrows: true });
    await expect(h.support.handleTransport(h.req, h.reply)).rejects.toThrow('boom');
    expect(h.concurrency.inUse()).toBe(0);
  });
});

/**
 * 进口计数必须发生在**取槽位之前**：被 503 挡掉的也是真实到达的请求，
 * 漏掉它们会让「压力有多大」这个问题恰好在出事时失真。
 */
describe('进口请求计数', () => {
  it('普通请求按 method 记一次', async () => {
    const h = harness();
    const metrics = fakeMetrics();
    const support = new McpTransportControllerSupport(
      { create: () => ({ connect: () => Promise.resolve(), close: () => Promise.resolve() }) } as never,
      metrics as never,
      h.concurrency as never,
      { mcpTransportCloseTimeoutMs: 5, mcpSseStreamEnabled: true, mcpMaxSseStreams: 512 } as never,
    );

    await support.handleTransport(
      { headers: { host: 'x' }, body: { jsonrpc: '2.0', id: 1, method: 'tools/call' }, raw: {}, method: 'POST', url: '/agent-mcp/mcp' } as never,
      h.reply,
    );

    expect(metrics.recordRequest).toHaveBeenCalledWith('tools/call');
  });

  /**
   * MCP SDK 按 inputSchema 校验，不过就直接回 -32602，**工具 handle() 压根不执行**，
   * ToolExecutionLogger 不会被调用 → 这类失败在 tool_calls_total 里整类隐形，连一行
   * 日志都没有（2026-09-21 pre 实测：11 次参数写错，日志里 0 条 Input validation error）。
   * 而"模型把参数写错"是 MCP 最高频的失败模式，所以要在**进到 SDK 之前**按工具名记一笔。
   */
  it('tools/call 在进口按工具名记一笔——SDK 挡掉的才看得见', async () => {
    const h = harness();
    const metrics = fakeMetrics();
    const support = new McpTransportControllerSupport(
      { create: () => ({ connect: () => Promise.resolve(), close: () => Promise.resolve() }) } as never,
      metrics as never,
      h.concurrency as never,
      { mcpTransportCloseTimeoutMs: 5, mcpSseStreamEnabled: true, mcpMaxSseStreams: 512 } as never,
    );

    await support.handleTransport(
      { headers: { host: 'x' }, body: { jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name: 'codrive.requirement.save', arguments: {} } }, raw: {}, method: 'POST', url: '/agent-mcp/mcp' } as never,
      h.reply,
    );

    expect(metrics.recordToolRequest).toHaveBeenCalledWith('codrive.requirement.save');
  });

  /** 基数兜死：认不出的工具名不能进标签，否则畸形入参能把标签打爆。 */
  it('不在目录里的工具名归 other', async () => {
    const h = harness();
    const metrics = fakeMetrics();
    const support = new McpTransportControllerSupport(
      { create: () => ({ connect: () => Promise.resolve(), close: () => Promise.resolve() }) } as never,
      metrics as never,
      h.concurrency as never,
      { mcpTransportCloseTimeoutMs: 5, mcpSseStreamEnabled: true, mcpMaxSseStreams: 512 } as never,
    );

    await support.handleTransport(
      { headers: { host: 'x' }, body: { jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name: '../../etc/passwd' } }, raw: {}, method: 'POST', url: '/agent-mcp/mcp' } as never,
      h.reply,
    );

    expect(metrics.recordToolRequest).toHaveBeenCalledWith('other');
  });

  /** 非 tools/call 不该记工具名。 */
  it('tools/list 不记工具名', async () => {
    const h = harness();
    const metrics = fakeMetrics();
    const support = new McpTransportControllerSupport(
      { create: () => ({ connect: () => Promise.resolve(), close: () => Promise.resolve() }) } as never,
      metrics as never,
      h.concurrency as never,
      { mcpTransportCloseTimeoutMs: 5, mcpSseStreamEnabled: true, mcpMaxSseStreams: 512 } as never,
    );

    await support.handleTransport(
      { headers: { host: 'x' }, body: { jsonrpc: '2.0', id: 1, method: 'tools/list' }, raw: {}, method: 'POST', url: '/agent-mcp/mcp' } as never,
      h.reply,
    );

    expect(metrics.recordToolRequest).not.toHaveBeenCalled();
  });

  /**
   * 2026-09-21 上线首日实测：生产 in_flight=36 且 sse_stream=36——64 格并发里 36 格
   * 被闲着的 SSE 占死（56%），而 2026-09-20 那次正是攒满后整个端点 503、只能重启。
   * 但查到这一步就卡住：**建连不落任何日志，能数出条数、数不出归属**，调容量只能拍脑袋。
   * 建连/断连各留一条，按 client 累计 open 减 close 才算得出各客户端各占几格。
   */
  it('SSE 建连要留痕，且带上是谁连的', async () => {
    const h = harness();
    const logs: string[] = [];
    const support = new McpTransportControllerSupport(
      { create: () => ({ connect: () => Promise.resolve(), close: () => Promise.resolve() }) } as never,
      fakeMetrics() as never,
      h.concurrency as never,
      { mcpTransportCloseTimeoutMs: 5, mcpSseStreamEnabled: true, mcpMaxSseStreams: 512 } as never,
    );
    (support as unknown as { logger: unknown }).logger = {
      log: (m: string) => logs.push(m), warn: (m: string) => logs.push(m),
    };

    await support.handleTransport(
      {
        headers: { host: 'x', 'x-mcp-client-id': 'cursor' },
        body: undefined, raw: {}, method: 'GET', url: '/agent-mcp/mcp',
      } as never,
      h.reply,
    );

    const open = logs.find((l) => l.includes('mcp.sse.open'));
    expect(open, '建连没留痕').toBeTruthy();
    expect(open).toContain('client=cursor');
    expect(open).toContain('in_flight_sse=');
  });

  /** 断连那条**必须也带 client**，否则 open/close 配不成对，算不出各客户端各占几格。 */
  it('SSE 断连留痕同样要带 client', async () => {
    const h = harness();
    const logs: string[] = [];
    const support = new McpTransportControllerSupport(
      { create: () => ({ connect: () => Promise.resolve(), close: () => Promise.resolve() }) } as never,
      fakeMetrics() as never,
      h.concurrency as never,
      { mcpTransportCloseTimeoutMs: 5, mcpSseStreamEnabled: true, mcpMaxSseStreams: 512 } as never,
    );
    (support as unknown as { logger: unknown }).logger = {
      log: (m: string) => logs.push(m), warn: (m: string) => logs.push(m),
    };

    await support.handleTransport(
      {
        headers: { host: 'x', 'x-mcp-client-id': 'claude-code' },
        body: undefined, raw: {}, method: 'GET', url: '/agent-mcp/mcp',
      } as never,
      h.reply,
    );

    const close = logs.find((l) => l.includes('mcp.sse.close'));
    expect(close, '断连没留痕').toBeTruthy();
    expect(close, 'close 少了 client，就配不成对').toContain('client=claude-code');
  });

  /**
   * **默认不提供常驻推送通道,GET 直接 405。**
   *
   * 我们的 MCP 是单向的:agent 来读写 Codrive,服务端没有任何要主动推给客户端的东西
   * (transport 是无状态 + JSON 响应模式,全仓也没有 notification/elicitation/sampling
   * 的发送点)。这条通道一个字节都不传,客户端却会一直挂着——2026-09-21 生产上 41 条
   * 常驻连接全是它。按 MCP 规范,不提供该通道就回 405 + Allow: POST。
   */
  it('默认对 GET 回 405，一个槽位都不占，并留下带 client 的痕迹', async () => {
    const h = harness();
    const logs: string[] = [];
    const support = new McpTransportControllerSupport(
      { create: () => ({ connect: () => Promise.resolve(), close: () => Promise.resolve() }) } as never,
      fakeMetrics() as never,
      h.concurrency as never,
      // 不传 mcpSseStreamEnabled = 用默认值（关闭）
      { mcpTransportCloseTimeoutMs: 5 } as never,
    );
    (support as unknown as { logger: unknown }).logger = {
      log: (m: string) => logs.push(m), warn: (m: string) => logs.push(m),
    };

    await support.handleTransport(
      {
        headers: { host: 'x', 'x-mcp-client-id': 'codex' },
        body: undefined, raw: {}, method: 'GET', url: '/agent-mcp/mcp',
      } as never,
      h.reply,
    );

    expect(h.rawResponse.statusCode, 'GET 该回 405').toBe(405);
    expect(h.rawResponse.setHeader).toHaveBeenCalledWith('Allow', 'POST');
    expect(h.concurrency.inUse(), '回 405 还占着槽位就白改了').toBe(0);
    const refused = logs.find((l) => l.includes('mcp.sse.refused'));
    expect(refused, '拒绝了要留痕，否则看不出谁在开流').toBeTruthy();
    expect(refused).toContain('client=codex');
  });

  /** POST 不受影响——工具调用本来就走这条,结果在响应体里回完就释放。 */
  it('关掉常驻通道不影响 POST', async () => {
    const h = harness();
    const support = new McpTransportControllerSupport(
      { create: () => ({ connect: () => Promise.resolve(), close: () => Promise.resolve() }) } as never,
      fakeMetrics() as never,
      h.concurrency as never,
      { mcpTransportCloseTimeoutMs: 5 } as never,
    );

    await support.handleTransport(
      { headers: { host: 'x' }, body: {}, raw: {}, method: 'POST', url: '/agent-mcp/mcp' } as never,
      h.reply,
    );

    expect(h.rawResponse.statusCode, 'POST 不该被 405').not.toBe(405);
    expect(h.concurrency.inUse(), 'POST 结束要还槽位').toBe(0);
  });

  /** 开关要能真的打开——这是出问题时一秒回滚的唯一手段,不能是摆设。 */
  it('开关打开时 GET 照旧建流并占 SSE 的额度', async () => {
    const h = harness();

    await h.support.handleTransport(
      { headers: { host: 'x' }, body: undefined, raw: {}, method: 'GET', url: '/agent-mcp/mcp' } as never,
      h.reply,
    );

    expect(h.rawResponse.statusCode).not.toBe(405);
  });

  /**
   * 半开连接（合盖、断网、NAT 超时）不发 FIN，响应的 'close' 永远不来，那一格就占到重启为止。
   * 2026-09-21 生产上累计建连 47、只释放过 7，占住的就是这类。开 keepalive 让内核判死，
   * 回到已有的归还路径。
   */
  it('SSE 建连要打开 TCP keepalive，且用配置的空闲时长', async () => {
    const h = harness();

    await h.support.handleTransport(
      { headers: { host: 'x' }, body: undefined, raw: {}, method: 'GET', url: '/agent-mcp/mcp' } as never,
      h.reply,
    );

    expect(h.setKeepAlive, 'SSE 没开 keepalive，半开连接就还是占到重启').toHaveBeenCalledWith(true, 60_000);
  });

  /** 普通 POST 是短连接，开 keepalive 没意义，只会多做一次系统调用。 */
  it('非 SSE 请求不开 keepalive', async () => {
    const h = harness();

    await h.support.handleTransport(
      { headers: { host: 'x' }, body: {}, raw: {}, method: 'POST', url: '/agent-mcp/mcp' } as never,
      h.reply,
    );

    expect(h.setKeepAlive).not.toHaveBeenCalled();
  });

  /** 配 0 要能真的关掉——线上出问题时这是唯一的回退手段，不能是摆设。 */
  it('配成 0 就不开 keepalive', async () => {
    const h = harness();
    const support = new McpTransportControllerSupport(
      { create: () => ({ connect: () => Promise.resolve(), close: () => Promise.resolve() }) } as never,
      fakeMetrics() as never,
      h.concurrency as never,
      { mcpTransportCloseTimeoutMs: 5, mcpSseKeepAliveMs: 0, mcpSseStreamEnabled: true, mcpMaxSseStreams: 512 } as never,
    );

    await support.handleTransport(
      { headers: { host: 'x' }, body: undefined, raw: {}, method: 'GET', url: '/agent-mcp/mcp' } as never,
      h.reply,
    );

    expect(h.setKeepAlive).not.toHaveBeenCalled();
  });

  /**
   * 配置项没配（undefined）时必须当成"不开"，不能把 undefined 当时长传进内核。
   * 写成 `idleMs <= 0` 就会漏——`undefined <= 0` 是 false，会一路走到 setKeepAlive。
   */
  it('配置缺失时不开 keepalive，也不炸', async () => {
    const h = harness();
    const support = new McpTransportControllerSupport(
      { create: () => ({ connect: () => Promise.resolve(), close: () => Promise.resolve() }) } as never,
      fakeMetrics() as never,
      h.concurrency as never,
      { mcpTransportCloseTimeoutMs: 5, mcpSseStreamEnabled: true, mcpMaxSseStreams: 512 } as never,
    );

    await support.handleTransport(
      { headers: { host: 'x' }, body: undefined, raw: {}, method: 'GET', url: '/agent-mcp/mcp' } as never,
      h.reply,
    );

    expect(h.setKeepAlive).not.toHaveBeenCalled();
  });

  /**
   * socket 可能已经没了（客户端在这之前就断开）。注意**兜住它的是 try/catch 不是判空**：
   * 把 `if (!socket)` 删掉这条用例照样绿。判空只是少走一次异常，别当成防线。
   */
  it('拿不到 socket 时不炸，槽位照常归还', async () => {
    const h = harness();
    delete (h.rawResponse as Record<string, unknown>).socket;

    await h.support.handleTransport(
      { headers: { host: 'x' }, body: undefined, raw: {}, method: 'GET', url: '/agent-mcp/mcp' } as never,
      h.reply,
    );

    expect(h.concurrency.inUse(), '槽位没还').toBe(0);
  });

  /**
   * keepalive 只是兜底，设不上（socket 已进入某些状态时内核会拒）**不能反过来
   * 把这条连接本身搞挂**——那就从"少回收一格"变成"直接少一个可用连接"了。
   * 这条是 try/catch 唯一的守卫者，判空覆盖不到。
   */
  it('setKeepAlive 抛异常时请求照常完成，槽位照常归还', async () => {
    const h = harness();
    (h.rawResponse as Record<string, unknown>).socket = {
      setKeepAlive: () => { throw new Error('ENOTCONN'); },
    };

    await expect(h.support.handleTransport(
      { headers: { host: 'x' }, body: undefined, raw: {}, method: 'GET', url: '/agent-mcp/mcp' } as never,
      h.reply,
    )).resolves.toBeUndefined();

    expect(h.concurrency.inUse(), '槽位没还').toBe(0);
  });

  /** 普通 POST 不该留 SSE 痕迹，否则日志量白白翻倍。 */
  it('非 SSE 请求不留 SSE 痕迹', async () => {
    const h = harness();
    const logs: string[] = [];
    const support = new McpTransportControllerSupport(
      { create: () => ({ connect: () => Promise.resolve(), close: () => Promise.resolve() }) } as never,
      fakeMetrics() as never,
      h.concurrency as never,
      { mcpTransportCloseTimeoutMs: 5, mcpSseStreamEnabled: true, mcpMaxSseStreams: 512 } as never,
    );
    (support as unknown as { logger: unknown }).logger = {
      log: (m: string) => logs.push(m), warn: (m: string) => logs.push(m),
    };

    await support.handleTransport(
      {
        headers: { host: 'x', 'x-mcp-client-id': 'cursor' },
        body: { jsonrpc: '2.0', id: 1, method: 'tools/list' },
        raw: {}, method: 'POST', url: '/agent-mcp/mcp',
      } as never,
      h.reply,
    );

    expect(logs.filter((l) => l.includes('mcp.sse.'))).toHaveLength(0);
  });

  it('batch 请求逐条计数——一个 HTTP 请求里多条调用，只记一次就低估了', async () => {
    const h = harness();
    const metrics = fakeMetrics();
    const support = new McpTransportControllerSupport(
      { create: () => ({ connect: () => Promise.resolve(), close: () => Promise.resolve() }) } as never,
      metrics as never,
      h.concurrency as never,
      { mcpTransportCloseTimeoutMs: 5, mcpSseStreamEnabled: true, mcpMaxSseStreams: 512 } as never,
    );

    await support.handleTransport(
      { headers: { host: 'x' }, body: [
        { jsonrpc: '2.0', id: 1, method: 'tools/call' },
        { jsonrpc: '2.0', id: 2, method: 'tools/list' },
      ], raw: {}, method: 'POST', url: '/agent-mcp/mcp' } as never,
      h.reply,
    );

    expect(metrics.recordRequest).toHaveBeenCalledTimes(2);
  });

  it('GET 长连接单独记成 sse_stream——混进 other 会把常驻 in_flight 误判成泄漏', async () => {
    const h = harness();
    const metrics = fakeMetrics();
    const support = new McpTransportControllerSupport(
      { create: () => ({ connect: () => Promise.resolve(), close: () => Promise.resolve() }) } as never,
      metrics as never,
      h.concurrency as never,
      { mcpTransportCloseTimeoutMs: 5, mcpSseStreamEnabled: true, mcpMaxSseStreams: 512 } as never,
    );

    await support.handleTransport(
      { headers: { host: 'x' }, body: undefined, raw: {}, method: 'GET', url: '/agent-mcp/mcp' } as never,
      h.reply,
    );

    expect(metrics.recordRequest).toHaveBeenCalledWith('sse_stream');
  });

  it('DELETE 记成 session_delete', async () => {
    const h = harness();
    const metrics = fakeMetrics();
    const support = new McpTransportControllerSupport(
      { create: () => ({ connect: () => Promise.resolve(), close: () => Promise.resolve() }) } as never,
      metrics as never,
      h.concurrency as never,
      { mcpTransportCloseTimeoutMs: 5, mcpSseStreamEnabled: true, mcpMaxSseStreams: 512 } as never,
    );

    await support.handleTransport(
      { headers: { host: 'x' }, body: undefined, raw: {}, method: 'DELETE', url: '/agent-mcp/mcp' } as never,
      h.reply,
    );

    expect(metrics.recordRequest).toHaveBeenCalledWith('session_delete');
  });

  it('body 畸形也要记一次，不能因为计数失败而影响请求本身', async () => {
    const h = harness();
    const metrics = fakeMetrics();
    const support = new McpTransportControllerSupport(
      { create: () => ({ connect: () => Promise.resolve(), close: () => Promise.resolve() }) } as never,
      metrics as never,
      h.concurrency as never,
      { mcpTransportCloseTimeoutMs: 5, mcpSseStreamEnabled: true, mcpMaxSseStreams: 512 } as never,
    );

    await support.handleTransport(
      { headers: { host: 'x' }, body: 'not json rpc', raw: {}, method: 'POST', url: '/agent-mcp/mcp' } as never,
      h.reply,
    );

    expect(metrics.recordRequest).toHaveBeenCalledWith('unknown');
  });
});

describe('McpConcurrencyService 槽位年龄', () => {
  /** 时钟用 spyOn 改写，不走构造注入——见 service 里 now() 的注释。 */
  function serviceWithClock(staleMs: number, clock: () => number) {
    const service = new McpConcurrencyService(
      { mcpMaxInFlightRequests: 8, mcpInFlightStaleMs: staleMs } as never,
      fakeMetrics() as never,
    );
    vi.spyOn(service as unknown as { now: () => number }, 'now').mockImplementation(clock);
    return service;
  }

  it('最老槽位的年龄随时间增长，释放后归零', () => {
    let now = 1_000;
    const service = serviceWithClock(600_000, () => now);

    const slotId = service.acquire();
    now = 61_000;
    expect(service.maxInFlightAgeMs()).toBe(60_000);

    service.release(slotId);
    expect(service.maxInFlightAgeMs()).toBe(0);
  });

  it('槽位占用超过阈值要打 warn——不打就只能等攒满 503 才发现', () => {
    let now = 0;
    const warn = vi.fn();
    const service = serviceWithClock(1_000, () => now);
    (service as unknown as { logger: { warn: unknown } }).logger = { warn };

    service.acquire();
    now = 5_000;
    service.acquire();

    expect(warn).toHaveBeenCalledOnce();
    expect(String(warn.mock.calls[0]?.[0])).toContain('mcp.concurrency.stale_slot');
  });
});

/**
 * 2026-09-21：给 McpConcurrencyService 加了个带默认值的第三构造参数
 * （`now: () => number = () => Date.now()`），单测里用 `new` 直接构造，跑得好好的；
 * 一上 test 就 CrashLoopBackOff——Nest 照样按 design:paramtypes 去解析它，
 * `Function` 这个令牌容器里没有，**整个应用起不来**。
 *
 * 当时仓库里唯一的 McpModule 测试只调 `configure()`，从不建容器，所以这类问题
 * 在测试里完全看不见。这条就是补这个洞：**真的让 Nest 解析一次**。
 */
describe('DI 冒烟：Nest 容器能解析出这些 provider', () => {
  it('McpConcurrencyService', async () => {
    const moduleRef = await Test.createTestingModule({
      providers: [
        McpConcurrencyService,
        {
          provide: AppConfigService,
          useValue: { mcpMaxInFlightRequests: 64, mcpInFlightStaleMs: 600_000 },
        },
        { provide: McpMetricsService, useValue: fakeMetrics() },
      ],
    }).compile();

    expect(moduleRef.get(McpConcurrencyService)).toBeInstanceOf(McpConcurrencyService);
  });

  it('McpTransportControllerSupport', async () => {
    const moduleRef = await Test.createTestingModule({
      providers: [
        McpTransportControllerSupport,
        McpConcurrencyService,
        { provide: McpServerFactory, useValue: { create: () => ({}) } },
        {
          provide: AppConfigService,
          useValue: {
            mcpMaxInFlightRequests: 64,
            mcpInFlightStaleMs: 600_000,
            mcpTransportCloseTimeoutMs: 5_000,
          },
        },
        { provide: McpMetricsService, useValue: fakeMetrics() },
      ],
    }).compile();

    expect(moduleRef.get(McpTransportControllerSupport))
      .toBeInstanceOf(McpTransportControllerSupport);
  });
});

/**
 * 2026-09-21 在 test 上实测到的洞：两条相邻快照（up=300s / up=600s）
 * `in_flight` 都是 3、`backend_calls` 都是 3（期间没有任何新请求），
 * 而 `in_flight_age_s` 两条都是 0——占了五分钟的槽位不可能零岁。
 *
 * 原因是年龄只在 acquire/release 时算一次**推**给 metrics，之后再无人更新。
 * 于是泄漏之后只要没有新流量，年龄就永远冻在漏掉那一刻的 ≈0，
 * `agent_mcp_in_flight_age_seconds_max`、`stale_slot` warn、快照里的
 * `in_flight_age_s` 会同时失灵——**恰恰是在唯一能看出泄漏的场景下全部失灵**。
 *
 * 所以年龄必须是读的时候现场问出来的。这两条就钉这件事。
 */
describe('在飞槽位年龄必须是现场问出来的', () => {
  /** 真 metrics + 真 concurrency，链路完整；只把时钟换掉。 */
  function wired() {
    const metrics = new McpMetricsService();
    const concurrency = new McpConcurrencyService(
      { mcpMaxInFlightRequests: 64, mcpInFlightStaleMs: 600_000 } as never,
      metrics,
    );
    let now = 1_000_000;
    vi.spyOn(concurrency as unknown as { now: () => number }, 'now')
      .mockImplementation(() => now);
    return { metrics, concurrency, advance: (ms: number) => { now += ms; } };
  }

  it('槽位漏掉后即使再无任何请求，快照里的年龄照样在涨', () => {
    const { metrics, concurrency, advance } = wired();

    concurrency.acquire(); // 这个槽位不再归还——模拟泄漏
    expect(metrics.snapshot().maxInFlightAgeMs).toBe(0);

    // 关键：此后不再 acquire / release，只是时间过去
    advance(300_000);
    expect(metrics.snapshot().maxInFlightAgeMs).toBe(300_000);
    advance(300_000);
    expect(metrics.snapshot().maxInFlightAgeMs).toBe(600_000);

    expect(metrics.snapshot().inFlight).toBe(1);
  });

  it('正常请求归还时，不得摘走陈旧槽位的时刻', () => {
    // 这条钉的是 2026-09-21 在 test 上实测到的第二个缺陷：
    // 旧实现归还时摘记录里最早的一条，于是正常流量会把泄漏槽位的时刻一条条洗掉，
    // in_flight 居高不下而年龄回到 0——泄漏唯一的证据被正常流量抹平。
    const { metrics, concurrency, advance } = wired();

    const leaked = concurrency.acquire(); // 漏掉的那一个，永不归还
    expect(leaked).not.toBeNull();
    advance(1_200_000); // 陈旧槽位已经 20 分钟

    // 之后来了三个正常请求，各自有借有还
    for (let i = 0; i < 3; i += 1) {
      const slotId = concurrency.acquire();
      advance(1_000);
      concurrency.release(slotId);
    }

    // 陈旧槽位还在，年龄照样是真实的——没有被正常流量洗掉
    expect(metrics.snapshot().inFlight).toBe(1);
    expect(metrics.snapshot().maxInFlightAgeMs).toBe(1_203_000);
  });

  it('重复归还同一个句柄不会误减别人的槽位', () => {
    const { metrics, concurrency } = wired();

    const a = concurrency.acquire();
    concurrency.acquire(); // b：还占着
    concurrency.release(a);
    concurrency.release(a); // 重复归还

    expect(metrics.snapshot().inFlight).toBe(1);
  });

  it('Prometheus 端点上的 gauge 同样现算', () => {
    const { metrics, concurrency, advance } = wired();

    concurrency.acquire();
    advance(120_000);

    const line = metrics.renderPrometheus()
      .split('\n')
      .find((l) => l.startsWith('agent_mcp_in_flight_age_seconds_max '));
    expect(line).toBe('agent_mcp_in_flight_age_seconds_max 120.000');
  });

  it('没有在飞槽位时是 0，不是上一次的残值', () => {
    const { metrics, concurrency, advance } = wired();

    const slotId = concurrency.acquire();
    advance(120_000);
    concurrency.release(slotId);
    advance(120_000);

    expect(metrics.snapshot().maxInFlightAgeMs).toBe(0);
  });
});

// ---------------------------------------------------------------- 脚手架

function tick(): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, 0));
}

/**
 * **由真实类的原型反射出来，不要手写方法清单。**
 *
 * 手写过三次，每次给 McpMetricsService 加一个新的协作方法（recordRequest、
 * registerInFlightAgeSupplier、registerRpcInFlightSupplier），这里就静默少一个，
 * 四个槽位泄漏用例一起 TypeError 挂掉；而报错栈指向**被测代码**那一行，
 * 看上去像是被测代码坏了，实际只是替身过期。反射出来就不会再错位。
 */
function fakeMetrics(): Record<string, ReturnType<typeof vi.fn>> {
  const stub: Record<string, ReturnType<typeof vi.fn>> = {};
  for (const name of Object.getOwnPropertyNames(McpMetricsService.prototype)) {
    if (name === 'constructor') continue;
    stub[name] = vi.fn();
  }
  return stub;
}

/** 只关心"占了几个槽位"，但按句柄记账——归还错人就会被抓出来。 */
/**
 * 只关心"占了几个槽位"，但按句柄记账——归还错人就会被抓出来。
 *
 * **kind 必须真的记下来**，别只接收不存：被测代码按 sseInUse() 打日志、判卡死，
 * 替身若把两类混成一个计数，用例就测不出"SSE 有没有被单独算"。
 * 这是本文件第四次因为替身缺一个协作方法而集体 TypeError——报错栈指向被测代码，
 * 看上去像被测代码坏了，实际只是替身过期。加方法时务必同步这里。
 */
class CountingConcurrency {
  private readonly held = new Map<number, 'rpc' | 'sse'>();
  private nextId = 1;
  constructor(private readonly limit: number) {}
  acquire(kind: 'rpc' | 'sse' = 'rpc'): number | null {
    if (this.held.size >= this.limit) return null;
    const id = this.nextId;
    this.nextId += 1;
    this.held.set(id, kind);
    return id;
  }
  release(id: number | null | undefined): void {
    if (id === null || id === undefined) return;
    this.held.delete(id);
  }
  inUse(): number {
    return this.held.size;
  }
  sseInUse(): number {
    return [...this.held.values()].filter((kind) => kind === 'sse').length;
  }
}

function harness(options: { factoryThrows?: boolean; concurrency?: CountingConcurrency } = {}) {
  const concurrency = options.concurrency ?? new CountingConcurrency(64);

  const rawResponse = new EventEmitter() as EventEmitter & Record<string, unknown>;
  rawResponse.writableEnded = false;
  rawResponse.destroyed = false;
  rawResponse.headersSent = false;
  rawResponse.destroy = vi.fn();
  rawResponse.end = vi.fn();
  rawResponse.setHeader = vi.fn();
  // 半开连接兜底要拿 socket 打 keepalive；给个假的，顺便记下被怎么调的。
  const setKeepAlive = vi.fn();
  rawResponse.socket = { setKeepAlive };

  const factory = {
    create: options.factoryThrows
      ? () => { throw new Error('boom'); }
      : () => ({ connect: () => Promise.resolve(), close: () => Promise.resolve() }),
  };

  const support = new McpTransportControllerSupport(
    factory as never,
    fakeMetrics() as never,
    concurrency as never,
    { mcpTransportCloseTimeoutMs: 5, mcpSseKeepAliveMs: 60_000, mcpSseStreamEnabled: true, mcpMaxSseStreams: 512 } as never,
  );

  return {
    support,
    concurrency,
    rawResponse,
    setKeepAlive,
    reply: { hijack: vi.fn(), raw: rawResponse } as never,
    req: { headers: { host: 'x' }, body: {}, raw: {}, method: 'POST', url: '/agent-mcp/mcp' } as never,
  };
}
