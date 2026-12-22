import { describe, expect, it, vi } from 'vitest';
import { McpMetricsService } from '../observability/mcp-metrics.service';
import { McpConcurrencyService } from './mcp-concurrency.service';

describe('McpConcurrencyService', () => {
  it('rejects work above the local in-flight limit and releases capacity', () => {
    const metrics = fakeMetrics();
    const service = new McpConcurrencyService(
      { mcpMaxInFlightRequests: 1, mcpInFlightStaleMs: 600_000 } as never,
      metrics as never,
    );

    const first = service.acquire();
    expect(first).not.toBeNull();
    expect(service.acquire()).toBeNull();
    expect(metrics.recordConcurrencyRejection).toHaveBeenCalledOnce();
    service.release(first);
    expect(service.acquire()).not.toBeNull();
  });

  /**
   * **两类各算各的额度。** 原先两类合用 `mcpMaxInFlightRequests`,结果 2026-09-21
   * 生产上 41 条闲置 SSE 把 64 格占掉 64%,等于把"同时能处理多少请求"压成了
   * "最多几个人开着客户端"。挂满 SSE 之后 RPC 必须一格不少。
   */
  it('SSE 占满自己的额度，不影响 RPC 还能不能取到槽位', () => {
    const metrics = fakeMetrics();
    const service = new McpConcurrencyService(
      { mcpMaxInFlightRequests: 2, mcpMaxSseStreams: 3, mcpInFlightStaleMs: 600_000 } as never,
      metrics as never,
    );

    // 先把 SSE 额度占满
    expect(service.acquire('sse')).not.toBeNull();
    expect(service.acquire('sse')).not.toBeNull();
    expect(service.acquire('sse')).not.toBeNull();
    expect(service.acquire('sse'), 'SSE 自己的额度该满了').toBeNull();

    // RPC 一格都不该被挤掉
    expect(service.acquire('rpc'), 'SSE 把 RPC 挤没了,正是要修的那个 bug').not.toBeNull();
    expect(service.acquire('rpc')).not.toBeNull();
    expect(service.acquire('rpc'), 'RPC 到自己的上限才该拒').toBeNull();
  });

  /** 反过来也要成立:RPC 打满不能把 SSE 挡在门外。 */
  it('RPC 占满自己的额度，不影响 SSE 建连', () => {
    const metrics = fakeMetrics();
    const service = new McpConcurrencyService(
      { mcpMaxInFlightRequests: 1, mcpMaxSseStreams: 2, mcpInFlightStaleMs: 600_000 } as never,
      metrics as never,
    );

    expect(service.acquire('rpc')).not.toBeNull();
    expect(service.acquire('rpc')).toBeNull();
    expect(service.acquire('sse'), 'RPC 满了不该连带把 SSE 挡住').not.toBeNull();
  });

  /**
   * `GET /mcp` 的事件流只要页面开着就一直占着一格，年龄无上界——这是正常的。
   * 把它算进"最老槽位年龄"，健康环境会每个请求刷一条 stale_slot warn。
   */
  it('SSE 槽位不计入卡死判据，非 SSE 的才计入', () => {
    const metrics = fakeMetrics();
    const service = new McpConcurrencyService(
      { mcpMaxInFlightRequests: 64, mcpInFlightStaleMs: 600_000 } as never,
      metrics as never,
    );
    let clock = 1_000_000;
    vi.spyOn(service as unknown as { now: () => number }, 'now').mockImplementation(() => clock);

    const sse = service.acquire('sse');
    clock += 3_600_000; // SSE 挂了一小时

    expect(service.inUse()).toBe(1);
    expect(service.sseInUse()).toBe(1);
    expect(service.maxInFlightAgeMs()).toBe(3_600_000);
    expect(service.maxRpcInFlightAgeMs(), 'SSE 被算进了 rpc 年龄').toBe(0);

    const rpc = service.acquire('rpc');
    clock += 900_000; // 这个普通请求 15 分钟没归还
    expect(service.maxRpcInFlightAgeMs()).toBe(900_000);

    service.release(rpc);
    expect(service.maxRpcInFlightAgeMs()).toBe(0);
    service.release(sse);
    expect(service.inUse()).toBe(0);
  });

  it('默认取的是 rpc 槽位——调用方不传也不会被当成 SSE 放过', () => {
    const service = new McpConcurrencyService(
      { mcpMaxInFlightRequests: 64, mcpInFlightStaleMs: 600_000 } as never,
      fakeMetrics() as never,
    );
    let clock = 1_000_000;
    vi.spyOn(service as unknown as { now: () => number }, 'now').mockImplementation(() => clock);

    service.acquire();
    clock += 1_200_000;

    expect(service.sseInUse()).toBe(0);
    expect(service.maxRpcInFlightAgeMs()).toBe(1_200_000);
  });
});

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
