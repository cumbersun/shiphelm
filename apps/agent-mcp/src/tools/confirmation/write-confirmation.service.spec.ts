import { describe, expect, it, vi, afterEach } from 'vitest';
import { userContext } from '../../auth/user-context';
import { toolCallContext } from '../../mcp/tool-call-context';
import { PendingConfirmationStore } from './pending-confirmation.store';
import { CONFIRM_REQUIRED_CODE, WriteConfirmationService } from './write-confirmation.service';

// T29 门禁的硬断言：无票必拒、过期必拒、参数漂移必拒、同票只执行一次。
// T29.1 起 token 是 16 位十六进制短码 + 服务端暂存——2026-08-20 实测 300 字符的
// HMAC 自包含 token 在 limen 链路里被截断，凭据要过 LLM 链路就必须短。

const ARGS = { title: '建一条需求', priority: 'P1' };

function service(overrides: { secret?: string; ttlMs?: number; store?: PendingConfirmationStore } = {}) {
    const config = {
        mcpWriteConfirmSecret: overrides.secret ?? 'test-secret-value',
        mcpWriteConfirmTtlMs: overrides.ttlMs ?? 30 * 60 * 1000,
        get writeConfirmationEnabled() { return this.mcpWriteConfirmSecret !== ''; },
    };
    return new WriteConfirmationService(overrides.store ?? new PendingConfirmationStore(), config as never);
}

/** 门禁要绑定调用者身份，而身份来自请求级的 AsyncLocalStorage。 */
function asUser<T>(userId: string, run: () => T): T {
    return userContext.run({ userId } as never, run);
}

function issueToken(gate: ReturnType<typeof service>, args: unknown = ARGS, tool = 'codrive.requirement.save', userId = 'user-1'): string {
    const blocked = asUser(userId, () => gate.inspect({ tool, args: args as Record<string, unknown> }));
    const details = blocked?.error?.details as { confirm_token: string };
    return details.confirm_token;
}

describe('WriteConfirmationService', () => {
    afterEach(() => vi.useRealTimers());

    it('is completely off when no secret is configured, so an unconfigured deploy behaves exactly as before', () => {
        const gate = service({ secret: '' });
        expect(asUser('user-1', () => gate.inspect({ tool: 'codrive.requirement.save', args: ARGS }))).toBeUndefined();
    });

    it('blocks a tokenless write and hands back a SHORT token — long ones got truncated by the LLM pipeline', () => {
        const gate = service();
        const summary = { action: '新建 1 条需求', fields: [{ label: '标题', value: '建一条需求' }] };

        const blocked = asUser('user-1', () => gate.inspect({ tool: 'codrive.requirement.save', args: ARGS, summary }));

        expect(blocked?.ok).toBe(false);
        expect(blocked?.error?.code).toBe(CONFIRM_REQUIRED_CODE);
        // T56-P1-1：机器可判别的 resultType 信号位，不识别 CONFIRM_REQUIRED_CODE 的客户端
        // 也能靠这一个字段知道"这不是失败，是要等用户"。
        expect(blocked?.resultType).toBe('input_required');
        const details = blocked?.error?.details as Record<string, unknown>;
        // 16 位十六进制：截断不了、模型抄不错。这条断言防止将来有人把 token 又改长。
        expect(details.confirm_token).toMatch(/^[0-9a-f]{16}$/);
        // confirm_token 必须是 details 的第一个键——下游再截断也最先保住它。
        expect(Object.keys(details)[0]).toBe('confirm_token');
        expect(details.summary).toEqual(summary);
        expect(blocked?.error?.message).toContain('不要');
    });

    it('lets the very same call through once the user-confirmed token comes back', () => {
        const gate = service();
        const token = issueToken(gate);

        expect(asUser('user-1', () => gate.inspect({ tool: 'codrive.requirement.save', args: ARGS, token }))).toBeUndefined();
    });

    it('rejects a token whose TTL has passed', () => {
        vi.useFakeTimers();
        const gate = service({ ttlMs: 60_000 });
        const token = issueToken(gate);

        vi.advanceTimersByTime(60_001);
        const blocked = asUser('user-1', () => gate.inspect({ tool: 'codrive.requirement.save', args: ARGS, token }));

        expect(blocked?.error?.code).toBe('CONFIRM_TOKEN_EXPIRED');
    });

    it('rejects drifted arguments but keeps the ticket alive for a corrected retry', () => {
        const gate = service();
        const token = issueToken(gate);

        const drifted = asUser('user-1', () => gate.inspect({
            tool: 'codrive.requirement.save', args: { ...ARGS, priority: 'P0' }, token,
        }));
        expect(drifted?.error?.code).toBe('CONFIRM_PARAMS_DRIFTED');

        // 漂移被拒**不烧掉票**：模型改回用户确认过的原参数，同一张票应当还能用，
        // 不然一次手滑就得让用户重新确认一遍。
        expect(asUser('user-1', () => gate.inspect({ tool: 'codrive.requirement.save', args: ARGS, token }))).toBeUndefined();
    });

    it('accepts the same arguments in a different key order — reordering is not drift', () => {
        const gate = service();
        const token = issueToken(gate, { title: 'x', priority: 'P1' });

        expect(asUser('user-1', () => gate.inspect({
            tool: 'codrive.requirement.save', args: { priority: 'P1', title: 'x' }, token,
        }))).toBeUndefined();
    });

    it('rejects a token issued for a different tool', () => {
        const gate = service();
        const token = issueToken(gate, ARGS, 'codrive.requirement.save');

        const blocked = asUser('user-1', () => gate.inspect({ tool: 'codrive.work_item.delete', args: ARGS, token }));
        expect(blocked?.error?.code).toBe('CONFIRM_TOKEN_TOOL_MISMATCH');
    });

    it("rejects another user's confirmation ticket", () => {
        const gate = service();
        const token = issueToken(gate, ARGS, 'codrive.requirement.save', 'user-1');

        const blocked = asUser('user-2', () => gate.inspect({ tool: 'codrive.requirement.save', args: ARGS, token }));
        expect(blocked?.error?.code).toBe('CONFIRM_TOKEN_USER_MISMATCH');
    });

    it('executes at most once per token, and says so instead of a generic invalid error', () => {
        const gate = service();
        const token = issueToken(gate);

        expect(asUser('user-1', () => gate.inspect({ tool: 'codrive.requirement.save', args: ARGS, token }))).toBeUndefined();
        const second = asUser('user-1', () => gate.inspect({ tool: 'codrive.requirement.save', args: ARGS, token }));
        expect(second?.error?.code).toBe('CONFIRM_TOKEN_ALREADY_USED');
    });

    it('rejects an invented token instead of trusting it', () => {
        const gate = service();
        issueToken(gate);

        for (const forged of ['deadbeefdeadbeef', 'not-a-token', '']) {
            const blocked = asUser('user-1', () => gate.inspect({
                tool: 'codrive.requirement.save', args: ARGS, token: forged || undefined,
            }));
            // 空串等于没带票 → 重新出确认卡；假票 → INVALID。两者都不放行。
            expect(blocked?.ok).toBe(false);
        }
        const forgedResult = asUser('user-1', () => gate.inspect({
            tool: 'codrive.requirement.save', args: ARGS, token: 'deadbeefdeadbeef',
        }));
        expect(forgedResult?.error?.code).toBe('CONFIRM_TOKEN_INVALID');
    });

    it('refuses to issue a ticket when the caller cannot be identified', () => {
        const gate = service();
        const blocked = gate.inspect({ tool: 'codrive.requirement.save', args: ARGS });
        expect(blocked?.error?.code).toBe('CONFIRM_UNIDENTIFIED_CALLER');
    });

    it('preauthorization is identified, explicit and never passes on the caller declaration alone', () => {
        const gate = service();
        const call = { rpcRequestId: 'fixture', signal: new AbortController().signal,
            confirmationMode: 'preauthorized' as const, authorizationNote: '用户授权该需求自动更新摘要' };
        const inspect = () => gate.inspect({ tool: 'codrive.requirement.update', args: ARGS });
        expect(toolCallContext.run(call, inspect)?.error?.code).toBe('CONFIRM_UNIDENTIFIED_CALLER');
        // 安全复核整改：声明本身不放行，先出确认卡（完整流程见 preauthorization-grant.spec.ts）。
        expect(asUser('user-1', () => toolCallContext.run(call, inspect))?.error?.code).toBe('CONFIRM_REQUIRED');
        expect(asUser('user-1', inspect)?.error?.code).toBe('CONFIRM_REQUIRED');
        expect(asUser('user-1', () => toolCallContext.run({ ...call, authorizationNote: undefined }, inspect))?.error?.code)
            .toBe('PREAUTHORIZATION_NOTE_REQUIRED');
        expect(asUser('user-1', () => toolCallContext.run(call, () => gate.inspect({ tool: 'codrive.requirement.update', args: ARGS, token: 'invented' })))?.error?.code)
            .toBe('CONFIRM_TOKEN_INVALID');
    });
});

// 门禁装在写执行器（所有写工具唯一出口）上，这里验"拦住时后端一个请求都没发出去"——
// 这才是"确认前零落库"的真正依据，光看返回值不算。
describe('AgentWriteExecutor gate wiring', () => {
    it('never touches the backend when the call has no confirmation token', async () => {
        const { AgentWriteExecutor } = await import('../write-tool-executor.service');
        const api = { request: vi.fn() };
        const executor = new AgentWriteExecutor(api as never, { create: () => 'act-1' } as never, service() as never);

        const result = await asUser('user-1', () => executor.execute({
            tool: 'codrive.requirement.save',
            target: { type: 'requirement', id: 'req-1' },
            arguments: ARGS,
            method: 'POST',
            path: '/api/agent/requirements',
        }));

        expect(api.request).not.toHaveBeenCalled();
        expect(JSON.parse(result.content[0].text).error.code).toBe(CONFIRM_REQUIRED_CODE);
        expect(result.isError).toBe(true);
    });

    it('reaches the backend once the confirmed token comes back with identical arguments', async () => {
        const { AgentWriteExecutor } = await import('../write-tool-executor.service');
        const gate = service();
        const api = { request: vi.fn().mockResolvedValue(null) };
        const executor = new AgentWriteExecutor(api as never, { create: () => 'act-1' } as never, gate as never);
        const request = {
            tool: 'codrive.requirement.save',
            target: { type: 'requirement', id: 'req-1' },
            arguments: ARGS,
            method: 'POST' as const,
            path: '/api/agent/requirements',
        };

        const blocked = await asUser('user-1', () => executor.execute(request));
        const token = JSON.parse(blocked.content[0].text).error.details.confirm_token;
        await asUser('user-1', () => executor.execute({ ...request, confirmToken: token }));

        expect(api.request).toHaveBeenCalledTimes(1);
    });
});
