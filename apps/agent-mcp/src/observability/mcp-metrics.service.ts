import { Injectable } from '@nestjs/common';

interface ToolMetric {
  tool: string;
  /**
   * input_required 是**等用户确认**，不是失败。写操作的"要确认票"那一半原先被记成
   * failed，`tool_calls_total` 的失败率被确认票流程系统性抬高（pre 实测：发起 3 次
   * save + 1 次建 + 1 次删，就凭空多出 5 条 failed）。接告警时这会直接把阈值带偏。
   */
  status: 'succeeded' | 'failed' | 'exception' | 'input_required';
  errorCode: string;
  count: number;
  durationMs: number;
  buckets: number[];
}

interface BackendMetric {
  method: string;
  route: string;
  status: string;
  errorCode: string;
  count: number;
  durationMs: number;
}

/** 快照里列出的失败工具个数。列太多会把一行日志撑爆，前几名足够指路。 */
const TOP_TOOL_FAILURES = 3;

/**
 * 计数时认识的 JSON-RPC method。**这是标签白名单，不是协议白名单**——
 * 不在表里的请求照常处理，只是计数时归到 `other`，避免标签基数被外部输入撑爆。
 */
const RPC_METHODS = new Set([
  'initialize',
  'notifications/initialized',
  'notifications/cancelled',
  'ping',
  'tools/list',
  'tools/call',
  'resources/list',
  'resources/read',
  'prompts/list',
  'prompts/get',
  'completion/complete',
  'logging/setLevel',
  // 下面三个不是 JSON-RPC method，是**请求形态**。它们必须与 other 区分开：
  // - sse_stream / session_delete 是 GET / DELETE，根本没有 body，
  //   其中 GET 是**长连接**，会长期占着一个并发槽位——把它和普通 POST 混在一起，
  //   就会把「常驻的 in_flight」误判成泄漏。
  // - unknown 表示有 body 但解析不出 method（畸形输入），它自己就是个信号；
  //   一旦并进 other，`requests_by_method=other:3` 这种读数等于什么都没说。
  'sse_stream',
  'session_delete',
  'unknown',
]);

const DURATION_BUCKET_SECONDS = [0.01, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10];

@Injectable()
export class McpMetricsService {
  private readonly toolMetrics = new Map<string, ToolMetric>();
  private rateLimitRejections = 0;
  private transportErrors = 0;
  private concurrencyRejections = 0;
  private inFlight = 0;
  private maxInFlightAgeMs = 0;
  private inFlightAgeSupplier?: () => number;
  private rpcInFlightSupplier?: () => { sseInFlight: number; maxRpcInFlightAgeMs: number };
  /** 进来多少个 MCP 请求，按 JSON-RPC method 分。见 recordRequest。 */
  private readonly requestsByMethod = new Map<string, number>();
  /** 到达传输层的 tools/call，按工具名分。见 recordToolRequest。 */
  private readonly toolRequests = new Map<string, number>();
  private readonly backendMetrics = new Map<string, BackendMetric>();

  /**
   * 给定时快照用的聚合读数。**只读，不重置**——Prometheus 那套是拉模型，
   * 这里只是把同一批数字换个出口打进日志，两边不会互相影响。
   *
   * 为什么要有：这些计数器全是进程内变量，Pod 一重启就归零，
   * 而目前没有任何东西在抓取存档（2026-09-20 生产全挂之后复盘不了当时的曲线，
   * 就是吃了这个亏）。打进日志就能借 Nimbus 日志系统拿到留存与检索。
   */
  snapshot(): {
    inFlight: number;
    maxInFlightAgeMs: number;
    /** 其中被 SSE 长连接占着的槽位数。判泄漏必须先减掉它。 */
    sseInFlight: number;
    /** 最老的**非 SSE** 槽位年龄。`stale_slot` 只能看这个，不能看 maxInFlightAgeMs。 */
    maxRpcInFlightAgeMs: number;
    concurrencyRejections: number;
    rateLimitRejections: number;
    transportErrors: number;
    toolCalls: number;
    toolFailures: number;
    toolDurationMs: number;
    backendCalls: number;
    backendFailures: number;
    backendDurationMs: number;
    /** 失败最多的几个「工具 + 错误码」。只看总失败数说不出该查谁。 */
    topToolFailures: Array<{ tool: string; errorCode: string; count: number }>;
    requests: number;
    requestsByMethod: Record<string, number>;
    /** 到达传输层的 tools/call 总数；与 toolCalls 的差额即"没进到执行的"。 */
    toolRequests: number;
  } {
    let toolCalls = 0;
    let toolFailures = 0;
    let toolDurationMs = 0;
    const failuresByTool = new Map<string, { tool: string; errorCode: string; count: number }>();
    for (const m of this.toolMetrics.values()) {
      toolCalls += m.count;
      toolDurationMs += m.durationMs;
      // input_required（等用户确认）与 succeeded 一样不是失败：它是写流程的正常一步。
      // 算进去的话，每发起一次写操作就凭空多一条 failed，失败率与 top_tool_failures
      // 会被确认票刷屏，真正的故障反而排不进前几名。
      if (m.status === 'succeeded' || m.status === 'input_required') continue;
      toolFailures += m.count;
      // 同一个工具的 failed / exception 分属不同条目，按「工具+错误码」合并，
      // 否则排出来的前几名会被同一个工具的不同状态占满。
      const key = `${m.tool}\u0000${m.errorCode}`;
      const entry = failuresByTool.get(key)
        ?? { tool: m.tool, errorCode: m.errorCode, count: 0 };
      entry.count += m.count;
      failuresByTool.set(key, entry);
    }
    const topToolFailures = [...failuresByTool.values()]
      .sort((a, b) => b.count - a.count)
      .slice(0, TOP_TOOL_FAILURES);
    let backendCalls = 0;
    let backendFailures = 0;
    let backendDurationMs = 0;
    for (const m of this.backendMetrics.values()) {
      backendCalls += m.count;
      backendDurationMs += m.durationMs;
      if (m.status !== 'succeeded') backendFailures += m.count;
    }
    return {
      inFlight: this.inFlight,
      maxInFlightAgeMs: this.currentMaxInFlightAgeMs(),
      sseInFlight: this.currentRpcInFlight().sseInFlight,
      maxRpcInFlightAgeMs: this.currentRpcInFlight().maxRpcInFlightAgeMs,
      concurrencyRejections: this.concurrencyRejections,
      rateLimitRejections: this.rateLimitRejections,
      transportErrors: this.transportErrors,
      toolCalls,
      toolFailures,
      toolDurationMs,
      backendCalls,
      backendFailures,
      backendDurationMs,
      topToolFailures,
      requests: [...this.requestsByMethod.values()].reduce((a, b) => a + b, 0),
      requestsByMethod: Object.fromEntries(this.requestsByMethod),
      toolRequests: [...this.toolRequests.values()].reduce((a, b) => a + b, 0),
    };
  }

  recordTool(
    tool: string,
    status: ToolMetric['status'],
    durationMs: number,
    errorCode?: string,
  ): void {
    const normalizedError = errorCode?.trim() || '';
    const key = `${tool}\u0000${status}\u0000${normalizedError}`;
    const current = this.toolMetrics.get(key) ?? {
      tool,
      status,
      errorCode: normalizedError,
      count: 0,
      durationMs: 0,
      buckets: DURATION_BUCKET_SECONDS.map(() => 0),
    };
    current.count += 1;
    current.durationMs += Math.max(0, durationMs);
    DURATION_BUCKET_SECONDS.forEach((upperBound, index) => {
      if (durationMs / 1000 <= upperBound) current.buckets[index] += 1;
    });
    this.toolMetrics.set(key, current);
  }

  recordRateLimitRejection(): void {
    this.rateLimitRejections += 1;
  }

  recordTransportError(): void {
    this.transportErrors += 1;
  }

  /**
   * 记一个进来的 MCP 请求。
   *
   * **为什么要单独记**：在此之前唯一的 `*_requests_total` 是
   * `agent_mcp_backend_requests_total`——那是**我们打后端**的次数，不是**别人打我们**的次数。
   * `initialize`、`tools/list`、`notifications/*` 一次都不计，于是真实流量被系统性低估，
   * 「整体调用量/频次」这个问题在进口侧根本答不出来。
   *
   * 注意 `tool_calls` 统计的是**工具执行次数**，不是请求数：MCP 的 tools/call 一个请求
   * 只调一个工具，模型一轮想用两个工具就是两个请求。两个数字回答的不是同一个问题。
   *
   * method 走白名单归一化，白名单外一律记成 `other`——标签基数必须可控，
   * 否则构造畸形 method 就能把指标打爆。
   */
  recordRequest(method: string): void {
    const key = RPC_METHODS.has(method) ? method : 'other';
    this.requestsByMethod.set(key, (this.requestsByMethod.get(key) ?? 0) + 1);
  }

  /**
   * 记一次**到达传输层**的 tools/call。
   *
   * **为什么不能只看 tool_calls_total**：MCP SDK 按注册的 inputSchema 校验，
   * 校验不过就直接回 `-32602 Input validation error`，**工具的 handle() 根本不执行**，
   * ToolExecutionLogger 也就不会被调用——这类失败在 tool_calls_total 里整类隐形，
   * 连一行日志都没有（2026-09-21 pre 实测：11 次参数写错，日志里 0 条
   * "Input validation error"，[MCP request] 与 [MCP response] 始终成对）。
   * 而"模型把参数写错"恰恰是 MCP 最高频的失败模式。
   *
   * 有了这个计数，`tool_requests_total - tool_calls_total` 就是**没能进到执行的那些**
   * （schema 校验挡掉 + 并发满被 503；后者另有 concurrency_rejections_total 可扣）。
   */
  recordToolRequest(tool: string): void {
    this.toolRequests.set(tool, (this.toolRequests.get(tool) ?? 0) + 1);
  }

  recordConcurrencyRejection(): void {
    this.concurrencyRejections += 1;
  }

  setInFlight(value: number): void {
    this.inFlight = Math.max(0, value);
  }

  /** 最老的在飞槽位年龄。单看 in_flight 分不出"41 个里几个是活的"，这个能。 */
  setMaxInFlightAgeMs(value: number): void {
    this.maxInFlightAgeMs = Math.max(0, value);
  }

  /**
   * 注册"现场去问年龄"的回调（gauge callback）。
   *
   * **为什么必须是拉取而不是推送**：年龄原本只在 acquire/release 时算一次推进来，
   * 于是槽位漏掉之后只要没有新请求，这个值就永远冻在漏掉那一刻的 ≈0。
   * 而泄漏恰恰是在"没有流量"时才看得出来（in_flight 不降、计数器不涨）——
   * 也就是说，最需要这个信号的场景下它必然是 0：
   * `agent_mcp_in_flight_age_seconds_max` 恒 0、`stale_slot` warn 永不触发、
   * 快照里的 `in_flight_age_s` 也恒 0。2026-09-21 在 test 上实测到这个现象
   * （up=300s 与 up=600s 两条快照 in_flight 都是 3、age 都是 0）。
   *
   * 注册方是 McpConcurrencyService（单向依赖 concurrency → metrics，不成环）。
   */
  registerInFlightAgeSupplier(supplier: () => number): void {
    this.inFlightAgeSupplier = supplier;
  }

  /**
   * 注册「扣掉 SSE 之后」的现场读数。与年龄 supplier 同理，必须现场问：
   * 推送式的值在"漏掉之后没有新请求"时会冻住，而那正是要判的场景。
   *
   * 没注册时退化为 `sseInFlight=0`、`maxRpcInFlightAgeMs=` 全槽位年龄——
   * 即**退回到本次修复之前的旧口径**（会误报，但不会漏报），
   * 对单测里那些只关心别的字段的 stub 保持向后兼容。
   */
  registerRpcInFlightSupplier(
    supplier: () => { sseInFlight: number; maxRpcInFlightAgeMs: number },
  ): void {
    this.rpcInFlightSupplier = supplier;
  }

  private currentRpcInFlight(): { sseInFlight: number; maxRpcInFlightAgeMs: number } {
    if (this.rpcInFlightSupplier) {
      try {
        const v = this.rpcInFlightSupplier();
        return {
          sseInFlight: Math.max(0, v.sseInFlight),
          maxRpcInFlightAgeMs: Math.max(0, v.maxRpcInFlightAgeMs),
        };
      } catch {
        // 可观测性不得影响主流程。
      }
    }
    return { sseInFlight: 0, maxRpcInFlightAgeMs: this.currentMaxInFlightAgeMs() };
  }

  /** 渲染/快照时的年龄读数：优先现场问，问不到才退回上次推进来的值。 */
  private currentMaxInFlightAgeMs(): number {
    if (this.inFlightAgeSupplier) {
      try {
        return Math.max(0, this.inFlightAgeSupplier());
      } catch {
        // 可观测性不得影响主流程，退回存量值。
      }
    }
    return this.maxInFlightAgeMs;
  }

  recordBackend(method: string, path: string, status: string, durationMs: number, errorCode?: string): void {
    const route = backendRouteTemplate(path);
    const normalizedError = errorCode?.trim() || '';
    const key = `${method}\u0000${route}\u0000${status}\u0000${normalizedError}`;
    const current = this.backendMetrics.get(key) ?? {
      method, route, status, errorCode: normalizedError, count: 0, durationMs: 0,
    };
    current.count += 1;
    current.durationMs += Math.max(0, durationMs);
    this.backendMetrics.set(key, current);
  }

  renderPrometheus(): string {
    const lines = [
      '# HELP agent_mcp_tool_requests_total Total tools/call reaching the transport, by tool.',
      '# TYPE agent_mcp_tool_requests_total counter',
      ...[...this.toolRequests.entries()].sort((a, b) => a[0].localeCompare(b[0]))
        .map(([tool, count]) => `agent_mcp_tool_requests_total{tool="${tool}"} ${count}`),
      '# HELP agent_mcp_tool_calls_total Total MCP tool executions.',
      '# TYPE agent_mcp_tool_calls_total counter',
    ];
    const metrics = [...this.toolMetrics.values()].sort((left, right) =>
      `${left.tool}:${left.status}:${left.errorCode}`.localeCompare(
        `${right.tool}:${right.status}:${right.errorCode}`,
      ));
    for (const metric of metrics) {
      const labels = `tool="${escapeLabel(metric.tool)}",status="${metric.status}",error_code="${escapeLabel(metric.errorCode)}"`;
      lines.push(`agent_mcp_tool_calls_total{${labels}} ${metric.count}`);
    }
    lines.push(
      '# HELP agent_mcp_tool_duration_seconds MCP tool execution duration.',
      '# TYPE agent_mcp_tool_duration_seconds histogram',
    );
    for (const metric of metrics) {
      const labels = `tool="${escapeLabel(metric.tool)}",status="${metric.status}",error_code="${escapeLabel(metric.errorCode)}"`;
      DURATION_BUCKET_SECONDS.forEach((upperBound, index) => {
        lines.push(`agent_mcp_tool_duration_seconds_bucket{${labels},le="${upperBound}"} ${metric.buckets[index]}`);
      });
      lines.push(`agent_mcp_tool_duration_seconds_bucket{${labels},le="+Inf"} ${metric.count}`);
      lines.push(`agent_mcp_tool_duration_seconds_sum{${labels}} ${metric.durationMs / 1000}`);
      lines.push(`agent_mcp_tool_duration_seconds_count{${labels}} ${metric.count}`);
    }
    lines.push(
      '# HELP agent_mcp_rate_limit_rejections_total Total MCP HTTP requests rejected by the local limiter.',
      '# TYPE agent_mcp_rate_limit_rejections_total counter',
      `agent_mcp_rate_limit_rejections_total ${this.rateLimitRejections}`,
      '# HELP agent_mcp_transport_errors_total Total MCP transport exceptions.',
      '# TYPE agent_mcp_transport_errors_total counter',
      `agent_mcp_transport_errors_total ${this.transportErrors}`,
      '# HELP agent_mcp_concurrency_rejections_total Total MCP requests rejected by the local in-flight limit.',
      '# TYPE agent_mcp_concurrency_rejections_total counter',
      `agent_mcp_concurrency_rejections_total ${this.concurrencyRejections}`,
      '# HELP agent_mcp_requests_total Total inbound MCP requests, by JSON-RPC method.',
      '# TYPE agent_mcp_requests_total counter',
      ...[...this.requestsByMethod.entries()].map(
        ([method, count]) => `agent_mcp_requests_total{method="${method}"} ${count}`,
      ),
      '# HELP agent_mcp_in_flight_requests Current MCP requests executing in this process.',
      '# TYPE agent_mcp_in_flight_requests gauge',
      `agent_mcp_in_flight_requests ${this.inFlight}`,
      '# HELP agent_mcp_in_flight_age_seconds_max Age of the oldest in-flight MCP slot.',
      '# TYPE agent_mcp_in_flight_age_seconds_max gauge',
      `agent_mcp_in_flight_age_seconds_max ${(this.currentMaxInFlightAgeMs() / 1000).toFixed(3)}`,
    );
    lines.push(
      '# HELP agent_mcp_backend_requests_total Total requests to the platform backend.',
      '# TYPE agent_mcp_backend_requests_total counter',
      '# HELP agent_mcp_backend_request_duration_seconds Backend request duration.',
      '# TYPE agent_mcp_backend_request_duration_seconds summary',
    );
    const backendMetrics = [...this.backendMetrics.values()].sort((left, right) =>
      `${left.method}:${left.route}:${left.status}:${left.errorCode}`.localeCompare(
        `${right.method}:${right.route}:${right.status}:${right.errorCode}`,
      ));
    for (const metric of backendMetrics) {
      const labels = `method="${metric.method}",route="${escapeLabel(metric.route)}",status="${escapeLabel(metric.status)}",error_code="${escapeLabel(metric.errorCode)}"`;
      lines.push(`agent_mcp_backend_requests_total{${labels}} ${metric.count}`);
      lines.push(`agent_mcp_backend_request_duration_seconds_sum{${labels}} ${metric.durationMs / 1000}`);
      lines.push(`agent_mcp_backend_request_duration_seconds_count{${labels}} ${metric.count}`);
    }
    return `${lines.join('\n')}\n`;
  }
}

function backendRouteTemplate(path: string): string {
  const value = path.split(/[?#]/, 1)[0] ?? '';
  return value
    .replace(/^\/api\/agent\/requirements\/[^/]+\/nodes\/[^/]+:complete$/, '/api/agent/requirements/:id/nodes/:nodeId:complete')
    .replace(/^\/api\/agent\/requirements\/[^/]+\/gates\/[^/]+:pass$/, '/api/agent/requirements/:id/gates/:nodeId:pass')
    .replace(/^\/api\/agent\/requirements\/[^/]+\/(context|nodes:assign|stages:advance)$/, '/api/agent/requirements/:id/$1')
    .replace(/^\/api\/agent\/requirements\/[^/]+$/, '/api/agent/requirements/:id')
    .replace(/^\/api\/agent\/(work-items|bugs)\/[^/]+$/, '/api/agent/$1/:id')
    .replace(/^\/api\/agent\/actions\/[^/]+\/result$/, '/api/agent/actions/:actionId/result');
}

function escapeLabel(value: string): string {
  return value.replaceAll('\\', '\\\\').replaceAll('\n', '\\n').replaceAll('"', '\\"');
}
