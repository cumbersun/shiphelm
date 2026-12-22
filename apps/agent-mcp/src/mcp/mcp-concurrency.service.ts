import { Injectable, Logger } from '@nestjs/common';
import { AppConfigService } from '../config/config.service';
import { McpMetricsService } from '../observability/mcp-metrics.service';

/** 槽位句柄。归还时必须带回来——见 release() 的注释。 */
export type McpSlotId = number;

/**
 * 槽位种类。**只为把 SSE 长连接从"卡死"判据里摘出去而存在。**
 *
 * `GET /mcp` 是 MCP streamable HTTP 的事件流：只要页面开着就一直占着一个槽位，
 * 年龄可以是几小时，这是**正常**的。而卡死槽位的表现同样是"年龄很大"——
 * 两者在 `maxInFlightAgeMs()` 里长得一模一样。
 *
 * 2026-09-21 实测：test 上 37 个快照窗口有 31 个报 stale_slot（84%），
 * 全部是那 3 条 SSE 连接造成的误报；同一时段 pre 一条没报，只因为没人开着页面。
 * 这种"健康时天天响、真出事反而淹掉"的告警比没有告警更糟，所以判据必须只看 rpc。
 */
export type McpSlotKind = 'rpc' | 'sse';

/**
 * 传输层的并发槽位。计数是进程内内存值，没有自愈——**槽位一旦漏掉就永久少一个，
 * 攒满即整个 MCP 端点对所有调用方 503，只能重启恢复**（2026-09-20 生产真实发生过一次）。
 *
 * 所以这里额外记录每个槽位的取用时刻：正常请求以秒计，长期占着不放的一定是泄漏。
 * `agent_mcp_in_flight_age_seconds_max` 就是给这件事留的信号——
 * 只靠 `agent_mcp_in_flight_requests` 看不出"41 个里有几个是活的"。
 *
 * 年龄只做观测与告警，**不做强制回收**：回收要与 controller 的 release 去重，
 * 一旦两边都动同一个槽位，计数会往另一个方向漂，比泄漏更难查。
 */
@Injectable()
export class McpConcurrencyService {
  private readonly logger = new Logger(McpConcurrencyService.name);

  /** 每个在飞槽位的取用时刻（毫秒）与种类，键是发给调用方的句柄。 */
  private readonly slots = new Map<McpSlotId, { at: number; kind: McpSlotKind }>();
  private nextSlotId: McpSlotId = 1;

  constructor(
    private readonly config: AppConfigService,
    private readonly metrics: McpMetricsService,
  ) {
    // 年龄必须是**现场问**出来的：推送式的值在"漏掉之后没有新请求"时会永远冻在 ≈0，
    // 而那正是泄漏唯一看得出来的场景。详见 registerInFlightAgeSupplier 的注释。
    this.metrics.registerInFlightAgeSupplier(() => this.maxInFlightAgeMs());
    // 告警要用的是"扣掉 SSE 之后"的数，同样必须现场问。
    this.metrics.registerRpcInFlightSupplier(() => ({
      sseInFlight: this.sseInUse(),
      maxRpcInFlightAgeMs: this.maxRpcInFlightAgeMs(),
    }));
  }

  /**
   * 取当前时刻。**故意不做构造注入**：带默认值的构造参数 Nest 一样会按
   * design:paramtypes 去解析，`() => number` 会被当成 `Function` 令牌，
   * 容器里没有这个 provider，整个应用启动即失败（2026-09-21 在 test 上
   * 表现为 CrashLoopBackOff）。测试里用 vi.spyOn 改写这个方法即可。
   */
  protected now(): number {
    return Date.now();
  }

  /**
   * 取一个槽位；满了返回 null。返回值是归还时要带回来的句柄。
   *
   * **两类各算各的上限,不共用一个计数器。**
   *
   * 这里原先是两类合在一起比 `mcpMaxInFlightRequests`,那是个归类错误:
   * 那个上限保护的是**同时在干多少活**(后端调用、CPU、内存),而一条闲置的
   * SSE 长连接不干活,它占的只是一个 socket 和一点内存。混在一起的后果是
   * 2026-09-21 生产上 64 格被 41 条闲置长连接占掉 64%,等于把"同时能处理多少请求"
   * 压成了"最多几个人开着客户端"——后者根本不该有 64 这个量级的上限。
   *
   * 所以 RPC 只跟 RPC 比,SSE 只跟 SSE 比(`mcpMaxSseStreams`,量级高得多)。
   * SSE 仍然要有上限:不设就是 socket/内存耗尽的另一个坑。
   */
  acquire(kind: McpSlotKind = 'rpc'): McpSlotId | null {
    const used = kind === 'sse' ? this.sseInUse() : this.rpcInUse();
    const limit = kind === 'sse'
      ? this.config.mcpMaxSseStreams
      : this.config.mcpMaxInFlightRequests;
    if (used >= limit) {
      this.metrics.recordConcurrencyRejection();
      return null;
    }
    const id = this.nextSlotId;
    this.nextSlotId += 1;
    this.slots.set(id, { at: this.now(), kind });
    this.publish();
    return id;
  }

  /**
   * 归还指定槽位。**必须带句柄。**
   *
   * 早先的实现是把记录时刻的数组 shift() 掉最早的那一条。没有泄漏时这没差别，
   * 但这个记录存在的全部意义就是发现泄漏，而一旦真有槽位漏掉，摘最早的就正好摘错人：
   * 每个正常请求结束时都会摘走一条**泄漏槽位**的时刻，把自己的留下。
   * 于是 in_flight 居高不下，而"最老槽位年龄"被正常流量一点点洗回 0，
   * 泄漏唯一的证据被自己的正常流量抹掉。
   *
   * 2026-09-21 在 test 上实测到这个现象：同一时刻两条 stale_slot warn，
   * in_flight 分别是 1 和 2，oldest_age_ms 却都是 1117 秒——
   * 一次正常归还摘掉的是一个陈旧槽位，留下的还是另一个陈旧槽位。
   *
   * 按句柄删顺带让归还变幂等：重复归还找不到键就直接返回，不会去减别人的槽位。
   */
  release(id: McpSlotId | null | undefined): void {
    if (id === null || id === undefined) return;
    if (!this.slots.delete(id)) return;
    this.publish();
  }

  /** 当前在飞槽位数。 */
  inUse(): number {
    return this.slots.size;
  }

  /** 当前被普通 RPC 请求占着的槽位数。**RPC 的上限只跟它比。** */
  rpcInUse(): number {
    let n = 0;
    for (const slot of this.slots.values()) {
      if (slot.kind === 'rpc') n += 1;
    }
    return n;
  }

  /** 当前被 SSE 长连接占着的槽位数。 */
  sseInUse(): number {
    let n = 0;
    for (const slot of this.slots.values()) {
      if (slot.kind === 'sse') n += 1;
    }
    return n;
  }

  /** 最老的在飞槽位已占用多久；没有在飞槽位时为 0。含 SSE，口径不变。 */
  maxInFlightAgeMs(): number {
    return this.oldestAgeMs(null);
  }

  /**
   * 最老的**非 SSE** 在飞槽位已占用多久；没有这类槽位时为 0。
   * 判"槽位卡死"只能用这个值，理由见 McpSlotKind 的注释。
   */
  maxRpcInFlightAgeMs(): number {
    return this.oldestAgeMs('rpc');
  }

  private oldestAgeMs(kind: McpSlotKind | null): number {
    let oldest = Number.POSITIVE_INFINITY;
    for (const slot of this.slots.values()) {
      if (kind !== null && slot.kind !== kind) continue;
      if (slot.at < oldest) oldest = slot.at;
    }
    if (oldest === Number.POSITIVE_INFINITY) return 0;
    return Math.max(0, this.now() - oldest);
  }

  private publish(): void {
    const ageMs = this.maxInFlightAgeMs();
    this.metrics.setInFlight(this.slots.size);
    this.metrics.setMaxInFlightAgeMs(ageMs);
    const staleMs = this.config.mcpInFlightStaleMs;
    // 只看非 SSE 槽位：开着页面的 SSE 年龄天然无上界，拿它报警等于每请求刷屏。
    const rpcAgeMs = this.maxRpcInFlightAgeMs();
    if (staleMs > 0 && rpcAgeMs > staleMs) {
      // 正常请求到不了这个量级；持续打出来就是又漏了，别等攒满 503 才发现。
      this.logger.warn(
        `mcp.concurrency.stale_slot in_flight=${this.slots.size} `
        + `in_flight_sse=${this.sseInUse()} `
        + `limit=${this.config.mcpMaxInFlightRequests} `
        + `oldest_age_ms=${ageMs} oldest_rpc_age_ms=${rpcAgeMs}`,
      );
    }
  }
}
