import { describe, expect, it, vi } from 'vitest';
import { McpServerFactory } from './mcp-server.factory';
import type { McpToolResult } from '../tools/mcp-tool.interface';

/**
 * 工具执行超时与慢调用观测。
 *
 * 设计前提（别改掉）：**阈值默认关闭，只打慢日志**。现在没有工具耗时的 p95/p99，
 * 凭感觉拍一个数要么形同虚设、要么砍掉正常的慢工具；等 `mcp.tool.slow` 攒够一周，
 * 用实测分位数把环境变量调上去即可生效，不用改代码、不用再发版。
 *
 * 还有一条必须钉住：**超时只是"不再等"，中止不了已经跑起来的工具体**
 * （工具不一定尊重 AbortSignal）。所以返回的措辞是"未在限定时间内返回、可能仍在运行"，
 * 不能说成"已取消"——否则模型会以为写操作一定没发生。
 */
describe('工具执行超时', () => {
  function harness(options: { timeoutMs?: number; slowMs?: number } = {}) {
    const factory = new McpServerFactory(
      {
        mcpToolTimeoutMs: options.timeoutMs ?? 0,
        mcpToolSlowMs: options.slowMs ?? 30_000,
      } as never,
      {} as never,
      [] as never,
    );
    const warn = vi.fn();
    (factory as unknown as { logger: { warn: unknown } }).logger = { warn };
    const run = (p: Promise<McpToolResult>, startedAt = Date.now()) =>
      (factory as unknown as {
        withToolTimeout(p: Promise<McpToolResult>, n: string, s: number): Promise<McpToolResult>;
      }).withToolTimeout(p, 'codrive.bug.save', startedAt);
    return { run, warn };
  }

  const okResult = { content: [], structuredContent: { ok: true } } as unknown as McpToolResult;

  it('阈值为 0 时不中止，原样返回工具结果', async () => {
    const { run } = harness({ timeoutMs: 0 });
    await expect(run(Promise.resolve(okResult))).resolves.toBe(okResult);
  });

  it('阈值为 0 时，卡住的工具不会被超时打断（这是刻意的，先观测再定阈值）', async () => {
    const { run } = harness({ timeoutMs: 0 });
    let settled = false;
    const never = new Promise<McpToolResult>(() => undefined);
    void run(never).then(() => { settled = true; });
    await new Promise((r) => setTimeout(r, 30));
    expect(settled).toBe(false);
  });

  it('设了阈值且工具不返回时，给出 TOOL_TIMEOUT，且措辞不能说成"已取消"', async () => {
    const { run, warn } = harness({ timeoutMs: 20 });
    const never = new Promise<McpToolResult>(() => undefined);

    const result = await run(never);

    const payload = JSON.stringify((result as unknown as { structuredContent: unknown }).structuredContent);
    expect(payload).toContain('TOOL_TIMEOUT');
    expect(payload).toContain('may still be running');
    expect(payload).not.toContain('cancel');
    expect(String(warn.mock.calls[0]?.[0])).toContain('mcp.tool.timeout');
  });

  it('工具在阈值内返回就照常放行，不误伤', async () => {
    const { run } = harness({ timeoutMs: 200 });
    const quick = new Promise<McpToolResult>((resolve) => setTimeout(() => resolve(okResult), 5));
    await expect(run(quick)).resolves.toBe(okResult);
  });

  it('超过慢阈值要打 mcp.tool.slow——这行日志就是日后定超时阈值的依据', async () => {
    const { run, warn } = harness({ timeoutMs: 0, slowMs: 10 });

    // startedAt 往前挪，等价于这次调用已经跑了 5 秒
    await run(Promise.resolve(okResult), Date.now() - 5_000);

    const line = String(warn.mock.calls[0]?.[0] ?? '');
    expect(line).toContain('mcp.tool.slow');
    expect(line).toContain('tool=codrive.bug.save');
    expect(line).toMatch(/duration_ms=\d+/);
  });

  it('没超过慢阈值就不打日志，避免把正常调用刷进日志', async () => {
    const { run, warn } = harness({ timeoutMs: 0, slowMs: 30_000 });
    await run(Promise.resolve(okResult));
    expect(warn).not.toHaveBeenCalled();
  });

  it('超时之后工具自己抛错，不能变成 unhandledRejection 打挂进程', async () => {
    const { run } = harness({ timeoutMs: 10 });
    let rejectLater: (e: unknown) => void = () => undefined;
    const late = new Promise<McpToolResult>((_, reject) => { rejectLater = reject; });

    await run(late);
    rejectLater(new Error('工具在超时之后才炸'));
    // 给 microtask 队列一轮机会把未捕获的 rejection 抛出来
    await new Promise((r) => setTimeout(r, 20));
    expect(true).toBe(true);
  });
});
