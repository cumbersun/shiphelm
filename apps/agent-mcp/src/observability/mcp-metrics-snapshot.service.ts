import { Injectable, Logger, type OnModuleDestroy, type OnModuleInit } from '@nestjs/common';
import { AppConfigService } from '../config/config.service';
import { McpMetricsService } from './mcp-metrics.service';

/** 日志前缀。**接告警时按这两个串匹配即可，不用再改代码。** */
export const MCP_METRICS_SNAPSHOT_EVENT = 'mcp.metrics.snapshot';
export const MCP_METRICS_PRESSURE_EVENT = 'mcp.metrics.pressure';

/**
 * 定期把指标快照打成一行日志。
 *
 * **为什么需要**：`/agent-mcp/metrics` 上的计数器全是进程内变量，Pod 一重启就归零，
 * 而目前没有任何东西在抓取存档。2026-09-20 生产槽位耗尽全站 503，事后想复盘
 * 「什么时候开始涨的、涨得多快」——查不到，因为重启已经把现场清掉了。
 *
 * **为什么打日志而不是另起一套抓取**：Nimbus 的日志系统已经有约一个月留存、
 * 全文检索和 Dashboard，这条链路是现成的。每 5 分钟一行、一天 288 行，
 * 相对该服务日均几十万行日志可以忽略。零新基建。
 *
 * **为什么现在不接告警**：还不知道正常范围。没有基线就定阈值，第一周一定被噪音淹没，
 * 然后大家学会忽略它——比没有告警更糟。所以这里只负责**把数据留下来**，
 * 并在超过保守阈值时额外打一条 `mcp.metrics.pressure`。
 * 等攒够两周真实数据、能从数据里读出阈值之后，告警直接指向这个串，不必再改代码。
 */
@Injectable()
export class McpMetricsSnapshotService implements OnModuleInit, OnModuleDestroy {
  private readonly logger = new Logger(McpMetricsSnapshotService.name);
  private timer?: ReturnType<typeof setInterval>;
  private readonly startedAtMs = Date.now();

  /**
   * 上一条快照的累计值与时刻，用来算区间增量。
   *
   * **为什么必须有增量**：下面那些 `*_total` 都是进程启动以来的累加值。
   * 告警规则只看单行日志时，分不出「历史攒了 2620 次拒绝」和「刚刚新增了 5 次」——
   * 前者是陈年旧账，后者是正在出事。没有增量就只能人工把相邻两行相减，
   * 大多数告警平台做不了这件事。
   */
  private previous?: { at: number; s: ReturnType<McpMetricsService['snapshot']> };

  constructor(
    private readonly metrics: McpMetricsService,
    private readonly config: AppConfigService,
  ) {}

  onModuleInit(): void {
    const intervalMs = this.config.mcpMetricsSnapshotIntervalMs;
    if (intervalMs <= 0) return; // 配 0 即关闭，不需要改代码
    this.timer = setInterval(() => this.emit(), intervalMs);
    // 不要因为这个定时器拖住进程退出
    this.timer.unref?.();
    this.emit(); // 启动时先打一条，便于在日志里定位「这个 Pod 从哪一刻开始计数」
  }

  onModuleDestroy(): void {
    if (this.timer) clearInterval(this.timer);
  }

  /** 打一行快照。异常一律吞掉——可观测性绝不能把主流程带崩。 */
  emit(): void {
    try {
      const now = Date.now();
      const s = this.metrics.snapshot();
      const limit = this.config.mcpMaxInFlightRequests;
      // uptime 一起打出来：计数器会随 Pod 重启归零，有它才看得出断点在哪，
      // 不会把「重启导致的回落」误读成「问题自己好了」。
      const uptimeS = Math.round((now - this.startedAtMs) / 1000);

      // 区间长度。第一条没有前值，打 0 表示「这一条的增量不可比」，
      // 不要写成 300 假装有区间。
      const prev = this.previous;
      const deltaS = prev ? Math.round((now - prev.at) / 1000) : 0;
      const d = (pick: (x: typeof s) => number): number =>
        (prev ? Math.max(0, pick(s) - pick(prev.s)) : 0);

      const mem = process.memoryUsage();
      const mb = (bytes: number): number => Math.round(bytes / 1024 / 1024);

      const avg = (totalMs: number, count: number): number =>
        (count > 0 ? Math.round(totalMs / count) : 0);

      const line = [
        MCP_METRICS_SNAPSHOT_EVENT,
        // 进口流量放在最前：回答「整体调用量/频次」靠它，不是靠 tool_calls
        // （tools/call 一个请求只调一个工具，而 initialize / tools/list 根本不算工具调用）。
        `requests=${s.requests}`,
        `requests_delta=${d((x) => x.requests)}`,
        `requests_by_method=${formatByMethod(s.requestsByMethod)}`,
        `in_flight=${s.inFlight}`,
        `in_flight_limit=${limit}`,
        `in_flight_pct=${limit > 0 ? Math.round((s.inFlight / limit) * 100) : 0}`,
        `in_flight_sse=${s.sseInFlight}`,
        `in_flight_age_rpc_s=${Math.round(s.maxRpcInFlightAgeMs / 1000)}`,
        `in_flight_age_s=${Math.round(s.maxInFlightAgeMs / 1000)}`,
        `concurrency_rejections=${s.concurrencyRejections}`,
        `concurrency_rejections_delta=${d((x) => x.concurrencyRejections)}`,
        `rate_limit_rejections=${s.rateLimitRejections}`,
        `rate_limit_rejections_delta=${d((x) => x.rateLimitRejections)}`,
        `transport_errors=${s.transportErrors}`,
        `transport_errors_delta=${d((x) => x.transportErrors)}`,
        `tool_requests=${s.toolRequests}`,
        `tool_requests_delta=${d((x) => x.toolRequests)}`,
        // 到达传输层却没能执行的：SDK schema 校验挡掉的，加上并发满被 503 的
        // （后者可用 concurrency_rejections 扣掉）。**这两类此前整类不可见**——
        // schema 挡掉时工具 handle() 不执行，连一行日志都没有。
        `tool_not_executed=${Math.max(0, s.toolRequests - s.toolCalls)}`,
        `tool_calls=${s.toolCalls}`,
        `tool_calls_delta=${d((x) => x.toolCalls)}`,
        `tool_failures=${s.toolFailures}`,
        `tool_failures_delta=${d((x) => x.toolFailures)}`,
        `tool_avg_ms=${avg(s.toolDurationMs, s.toolCalls)}`,
        `backend_calls=${s.backendCalls}`,
        `backend_calls_delta=${d((x) => x.backendCalls)}`,
        `backend_failures=${s.backendFailures}`,
        `backend_failures_delta=${d((x) => x.backendFailures)}`,
        `backend_avg_ms=${avg(s.backendDurationMs, s.backendCalls)}`,
        // 内存：槽位泄漏修好之后还有一条已知残留——卡住的那个 Promise 仍在，
        // 泄漏从「槽位」变成「内存」，慢得多但非零。没有这两个字段就验证不了它。
        `rss_mb=${mb(mem.rss)}`,
        `heap_used_mb=${mb(mem.heapUsed)}`,
        `heap_total_mb=${mb(mem.heapTotal)}`,
        `delta_s=${deltaS}`,
        `uptime_s=${uptimeS}`,
        `top_tool_failures=${formatTopToolFailures(s.topToolFailures)}`,
      ].join(' ');
      this.logger.log(line);

      this.previous = { at: now, s };

      const reasons = this.pressureReasons(s, limit);
      if (reasons.length > 0) {
        // 单独一条、固定串，方便以后直接拿它接告警。
        this.logger.warn(`${MCP_METRICS_PRESSURE_EVENT} reasons=${reasons.join(',')} ${line}`);
      }
    } catch {
      // 可观测性不得影响主流程。
    }
  }

  /**
   * 保守阈值——**宁可漏报也不要在还没有基线的时候制造噪音**。
   * 正常情况下这三条都不该出现：真实并发离上限差得远，两个拒绝计数应长期为 0。
   */
  private pressureReasons(
    s: ReturnType<McpMetricsService['snapshot']>,
    limit: number,
  ): string[] {
    const reasons: string[] = [];
    if (limit > 0 && s.inFlight >= limit * 0.5) reasons.push('in_flight_over_half');
    if (s.concurrencyRejections > 0) reasons.push('concurrency_rejected');
    // **只看非 SSE 槽位。** `GET /mcp` 的事件流只要页面开着就一直占槽，年龄无上界，
    // 拿全量年龄判会在健康环境里长期为真：2026-09-21 test 上 37 个窗口误报 31 个（84%）。
    if (s.maxRpcInFlightAgeMs >= this.config.mcpInFlightStaleMs
      && this.config.mcpInFlightStaleMs > 0) reasons.push('stale_slot');
    return reasons;
  }
}

/** `method:次数` 逗号分隔，按次数降序；没有请求时是 `-`。值里不留空格。 */
function formatByMethod(byMethod: Record<string, number>): string {
  const entries = Object.entries(byMethod).sort((a, b) => b[1] - a[1]);
  if (entries.length === 0) return '-';
  return entries.map(([m, c]) => `${m}:${c}`).join(',').replace(/\s+/g, '_');
}

/**
 * `tool/ERROR_CODE:次数` 逗号分隔；没有失败时是 `-`。
 * 字段值里不留空格，否则按空格切 key=value 的那一套（包括我自己写的分析脚本）会散架。
 */
function formatTopToolFailures(
  top: ReadonlyArray<{ tool: string; errorCode: string; count: number }>,
): string {
  if (top.length === 0) return '-';
  return top
    .map((t) => `${t.tool}/${t.errorCode || 'NONE'}:${t.count}`)
    .join(',')
    .replace(/\s+/g, '_');
}
