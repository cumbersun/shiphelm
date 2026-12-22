import { describe, expect, it } from 'vitest';
import { McpMetricsService } from './mcp-metrics.service';

describe('McpMetricsService', () => {
  it('exports bounded Prometheus tool and rate-limit metrics', () => {
    const metrics = new McpMetricsService();
    metrics.recordTool('codrive.requirement.context', 'succeeded', 25);
    metrics.recordTool('codrive.requirement.context', 'succeeded', 75);
    metrics.recordTool('codrive.node.transition', 'failed', 50, 'BUSINESS_RULE_BLOCKED');
    metrics.recordRateLimitRejection();
    metrics.recordTransportError();
    metrics.recordConcurrencyRejection();
    metrics.setInFlight(2);
    metrics.recordBackend('GET', '/api/agent/actions/act_1_deadbeef/result', 'failed', 20, 'ACTION_NOT_FOUND');

    const output = metrics.renderPrometheus();
    expect(output).toContain('agent_mcp_tool_calls_total{tool="codrive.requirement.context",status="succeeded",error_code=""} 2');
    expect(output).toContain('agent_mcp_tool_duration_seconds_sum{tool="codrive.requirement.context",status="succeeded",error_code=""} 0.1');
    expect(output).toContain('agent_mcp_tool_calls_total{tool="codrive.node.transition",status="failed",error_code="BUSINESS_RULE_BLOCKED"} 1');
    expect(output).toContain('agent_mcp_rate_limit_rejections_total 1');
    expect(output).toContain('agent_mcp_transport_errors_total 1');
    expect(output).toContain('agent_mcp_tool_duration_seconds_bucket');
    expect(output).toContain('agent_mcp_concurrency_rejections_total 1');
    expect(output).toContain('agent_mcp_in_flight_requests 2');
    expect(output).toContain('route="/api/agent/actions/:actionId/result"');
  });
});

/**
 * 进口流量计数。
 *
 * 在此之前唯一的 `*_requests_total` 是 `agent_mcp_backend_requests_total`——
 * 那是**我们打后端**的次数，不是**别人打我们**的次数。`initialize` / `tools/list` /
 * `notifications/*` 一次都不计，于是真实流量被系统性低估，
 * 「整体调用量、频次」这个问题在进口侧根本答不出来。
 *
 * 另一件容易混的事：`tool_calls` 数的是**工具执行次数**。MCP 的 tools/call 一个请求
 * 只调一个工具，模型一轮想用两个工具就是两个请求。两个数字回答的不是同一个问题。
 */
describe('McpMetricsService 进口请求计数', () => {
  it('按 JSON-RPC method 分别计数，并在 Prometheus 与 snapshot 两处都出现', () => {
    const metrics = new McpMetricsService();
    metrics.recordRequest('tools/call');
    metrics.recordRequest('tools/call');
    metrics.recordRequest('tools/list');
    metrics.recordRequest('initialize');

    const snap = metrics.snapshot();
    expect(snap.requests).toBe(4);
    expect(snap.requestsByMethod['tools/call']).toBe(2);
    expect(snap.requestsByMethod['tools/list']).toBe(1);

    const out = metrics.renderPrometheus();
    expect(out).toContain('agent_mcp_requests_total{method="tools/call"} 2');
    expect(out).toContain('agent_mcp_requests_total{method="initialize"} 1');
  });

  it('unknown 与 sse_stream 必须与 other 区分开，否则读数等于什么都没说', () => {
    const metrics = new McpMetricsService();
    metrics.recordRequest('sse_stream');
    metrics.recordRequest('sse_stream');
    metrics.recordRequest('unknown');
    metrics.recordRequest('session_delete');
    metrics.recordRequest('随便编的');

    const byMethod = metrics.snapshot().requestsByMethod;
    expect(byMethod.sse_stream).toBe(2);
    expect(byMethod.unknown).toBe(1);
    expect(byMethod.session_delete).toBe(1);
    expect(byMethod.other).toBe(1);
  });

  it('白名单外的 method 一律归 other——标签基数必须可控', () => {
    const metrics = new McpMetricsService();
    metrics.recordRequest('tools/call');
    for (let i = 0; i < 50; i += 1) metrics.recordRequest(`evil/method/${i}`);

    const snap = metrics.snapshot();
    expect(snap.requests).toBe(51);
    expect(snap.requestsByMethod.other).toBe(50);
    // 关键：无论外部塞多少种 method，标签只会有这两种
    expect(Object.keys(snap.requestsByMethod).sort()).toEqual(['other', 'tools/call']);
  });

  it('请求数与工具调用数是两个口径，不能互相顶替', () => {
    const metrics = new McpMetricsService();
    metrics.recordRequest('initialize');
    metrics.recordRequest('tools/list');
    metrics.recordRequest('tools/call');
    metrics.recordTool('codrive.bug.save', 'succeeded', 10);

    const snap = metrics.snapshot();
    expect(snap.requests).toBe(3);
    expect(snap.toolCalls).toBe(1);
  });
});
