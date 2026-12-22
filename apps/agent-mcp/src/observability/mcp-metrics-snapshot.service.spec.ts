import { Test } from '@nestjs/testing';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { AppConfigService } from '../config/config.service';
import { McpMetricsService } from './mcp-metrics.service';
import {
  MCP_METRICS_PRESSURE_EVENT,
  MCP_METRICS_SNAPSHOT_EVENT,
  McpMetricsSnapshotService,
} from './mcp-metrics-snapshot.service';

/**
 * 这一套钉的是「事后能不能复盘」。
 *
 * 2026-09-20 生产槽位耗尽全站 503，事后想看「什么时候开始涨、涨多快」——查不到，
 * 因为计数器是进程内变量、重启即归零，而没有任何东西在抓取存档。
 * 快照日志就是补这个洞，所以它**必须真的打出来、字段必须齐**，否则等于没做。
 */
describe('McpMetricsSnapshotService', () => {
  afterEach(() => vi.restoreAllMocks());

  it('打出的快照带齐排查要用的字段', () => {
    const { service, logs } = harness();

    service.emit();

    expect(logs.log).toHaveLength(1);
    const line = logs.log[0] as string;
    expect(line).toContain(MCP_METRICS_SNAPSHOT_EVENT);
    for (const field of [
      'in_flight=', 'in_flight_limit=', 'in_flight_pct=', 'in_flight_age_s=',
      'concurrency_rejections=', 'rate_limit_rejections=', 'transport_errors=',
      'tool_calls=', 'tool_failures=', 'backend_calls=', 'backend_failures=',
      'uptime_s=',
    ]) {
      expect(line, `缺字段 ${field}`).toContain(field);
    }
  });

  it('uptime 必须打出来——没有它就分不清「问题好了」和「Pod 刚重启」', () => {
    const { service, logs } = harness();
    service.emit();
    expect(logs.log[0]).toMatch(/uptime_s=\d+/);
  });

  it('工具调用与失败数按状态正确聚合', () => {
    const { service, metrics, logs } = harness();
    metrics.recordTool('codrive.bug.save', 'succeeded', 10);
    metrics.recordTool('codrive.bug.save', 'failed', 10, 'VALIDATION_FAILED');
    metrics.recordTool('codrive.bug.save', 'exception', 10);

    service.emit();

    expect(logs.log[0]).toContain('tool_calls=3');
    expect(logs.log[0]).toContain('tool_failures=2');
  });

  it('一切正常时不打压力日志——没基线就制造噪音比不报还糟', () => {
    const { service, logs } = harness();
    service.emit();
    expect(logs.warn).toHaveLength(0);
  });

  it('并发被拒过就打一条压力日志（固定串，日后直接拿它接告警）', () => {
    const { service, metrics, logs } = harness();
    metrics.recordConcurrencyRejection();

    service.emit();

    expect(logs.warn).toHaveLength(1);
    expect(logs.warn[0]).toContain(MCP_METRICS_PRESSURE_EVENT);
    expect(logs.warn[0]).toContain('concurrency_rejected');
  });

  /**
   * 2026-09-21 在 test 上实测：37 个快照窗口报了 31 次 stale_slot（84%），
   * 全部来自 3 条正常的 SSE 长连接；同一时段 pre 一条没报，只因为没人开着页面。
   * 健康时天天响、真出事被淹掉的告警比没有告警更糟，所以判据必须扣掉 SSE。
   */
  it('SSE 长连接再老也不算槽位卡死', () => {
    const { service, metrics, logs } = harness();
    metrics.registerInFlightAgeSupplier(() => 6_104_000); // 全量年龄 1.7 小时
    metrics.registerRpcInFlightSupplier(() => ({
      sseInFlight: 3,
      maxRpcInFlightAgeMs: 0, // 但一个非 SSE 槽位都没有
    }));
    metrics.setInFlight(3);

    service.emit();

    expect(logs.warn, 'SSE 占槽被误判成卡死').toHaveLength(0);
  });

  it('扣掉 SSE 之后仍有老槽位，才算卡死', () => {
    const { service, metrics, logs } = harness();
    metrics.registerRpcInFlightSupplier(() => ({
      sseInFlight: 3,
      maxRpcInFlightAgeMs: 900_000, // 15 分钟没归还的普通请求
    }));
    metrics.setInFlight(4);

    service.emit();

    expect(logs.warn).toHaveLength(1);
    expect(logs.warn[0]).toContain('stale_slot');
  });

  it('快照要能分开看 SSE 与非 SSE，否则人工也判不了', () => {
    const { service, metrics, logs } = harness();
    metrics.registerRpcInFlightSupplier(() => ({
      sseInFlight: 3,
      maxRpcInFlightAgeMs: 12_000,
    }));

    service.emit();

    const line = logs.log[0] as string;
    expect(line).toContain('in_flight_sse=3');
    expect(line).toContain('in_flight_age_rpc_s=12');
  });

  /**
   * tool_requests 与 tool_calls 的差额，是"到达了却没能执行"的那些——SDK schema
   * 校验挡掉的占大头，而它们此前整类不可见。没有这个字段，接告警时会把
   * "模型一直把参数写错"看成"一切正常"。
   */
  it('快照要能看出「到达了但没执行」', () => {
    const { service, metrics, logs } = harness();
    metrics.recordToolRequest('codrive.requirement.save');
    metrics.recordToolRequest('codrive.requirement.save');
    metrics.recordToolRequest('codrive.requirement.list');
    metrics.recordTool('codrive.requirement.save', 'succeeded', 10);

    service.emit();

    const line = logs.log[0] as string;
    expect(line).toContain('tool_requests=3');
    expect(line).toContain('tool_calls=1');
    expect(line, '差额没算出来').toContain('tool_not_executed=2');
  });

  /** 等确认不是失败，别让它抬高失败率。 */
  it('等用户确认不计入 tool_failures', () => {
    const { service, metrics, logs } = harness();
    metrics.recordTool('codrive.requirement.save', 'input_required', 5, 'CONFIRM_REQUIRED');
    metrics.recordTool('codrive.requirement.save', 'failed', 5, 'PLATFORM_5XX');

    service.emit();

    const line = logs.log[0] as string;
    expect(line).toContain('tool_calls=2');
    expect(line, '把等确认算成失败了').toContain('tool_failures=1');
  });

  it('占用过半也算压力', () => {
    const { service, metrics, logs } = harness({ limit: 10 });
    metrics.setInFlight(5);

    service.emit();

    expect(logs.warn[0]).toContain('in_flight_over_half');
  });

  it('间隔配 0 就不起定时器（不用改代码即可关掉）', () => {
    const { service } = harness({ intervalMs: 0 });
    const spy = vi.spyOn(globalThis, 'setInterval');

    service.onModuleInit();

    expect(spy).not.toHaveBeenCalled();
  });

  it('取指标抛异常也不能把主流程带崩', () => {
    const { service, metrics } = harness();
    vi.spyOn(metrics, 'snapshot').mockImplementation(() => { throw new Error('boom'); });

    expect(() => service.emit()).not.toThrow();
  });

  it('DI 冒烟：Nest 容器能解析出来', async () => {
    // 2026-09-21 教训：带默认值的构造参数 Nest 一样会去解析，能编译能单测、一启动就死。
    const moduleRef = await Test.createTestingModule({
      providers: [
        McpMetricsSnapshotService,
        McpMetricsService,
        { provide: AppConfigService, useValue: configStub() },
      ],
    }).compile();

    expect(moduleRef.get(McpMetricsSnapshotService)).toBeInstanceOf(McpMetricsSnapshotService);
  });
});

function configStub(overrides: Partial<Record<string, number>> = {}) {
  return {
    mcpMaxInFlightRequests: overrides.limit ?? 64,
    mcpInFlightStaleMs: 600_000,
    mcpMetricsSnapshotIntervalMs: overrides.intervalMs ?? 300_000,
  };
}

function harness(options: { limit?: number; intervalMs?: number } = {}) {
  const metrics = new McpMetricsService();
  const service = new McpMetricsSnapshotService(
    metrics,
    configStub(options) as never,
  );
  const logs = { log: [] as unknown[], warn: [] as unknown[] };
  (service as unknown as { logger: unknown }).logger = {
    log: (m: unknown) => logs.log.push(m),
    warn: (m: unknown) => logs.warn.push(m),
  };
  return { service, metrics, logs };
}
