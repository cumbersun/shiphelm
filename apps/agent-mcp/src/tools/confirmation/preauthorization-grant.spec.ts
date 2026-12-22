import { afterEach, describe, expect, it, vi } from 'vitest';
import { userContext } from '../../auth/user-context';
import { toolCallContext, type ToolCallContext } from '../../mcp/tool-call-context';
import { AgentWriteExecutor } from '../write-tool-executor.service';
import { PendingConfirmationStore } from './pending-confirmation.store';
import { WriteConfirmationService } from './write-confirmation.service';

// REQ-10879 安全复核整改（2026-11-27）的验收用例。
// 复核结论：preauthorized 由调用方自证即可放行，服务端不验证用户实际授权。
// 验收要求：缺少可信授权、范围不匹配、已撤销或过期的一律回到确认流程；
// 合法自动化仍成功，已有对象权限继续生效（后者由 backend 保证，这里验"拦住时后端零请求"）。

const TOOL = 'codrive.requirement.save';
const NOTE = '用户明确授权本需求日报摘要自动更新，无需逐次确认';
const TTL_MS = 30 * 60 * 1000;

function harness(options: { secret?: string; maxUses?: number } = {}) {
    const config = {
        mcpWriteConfirmSecret: options.secret ?? 'test-secret-value',
        mcpWriteConfirmTtlMs: TTL_MS,
        ...(options.maxUses === undefined ? {} : { mcpPreauthGrantMaxUses: options.maxUses }),
        get writeConfirmationEnabled(): boolean { return this.mcpWriteConfirmSecret !== ''; },
    };
    const store = new PendingConfirmationStore();
    const gate = new WriteConfirmationService(store, config as never);
    const api = { request: vi.fn().mockResolvedValue(null) };
    let seq = 0;
    const executor = new AgentWriteExecutor(api as never, { create: () => `act-${++seq}` } as never, gate);
    return { store, gate, api, executor };
}

interface Call {
    user?: string;
    tool?: string;
    target?: string;
    summary?: string;
    mode?: 'required' | 'preauthorized';
    note?: string;
    token?: string;
}

async function write(h: ReturnType<typeof harness>, call: Call = {}) {
    const context: ToolCallContext = {
        rpcRequestId: 'fixture', signal: new AbortController().signal,
        ...(call.token === undefined ? {} : { confirmToken: call.token }),
        ...(call.mode === undefined ? {} : { confirmationMode: call.mode }),
        ...(call.note === undefined ? {} : { authorizationNote: call.note }),
    };
    const target = call.target ?? 'req-1';
    const result = await userContext.run({ userId: call.user ?? 'user-1' } as never, () => toolCallContext.run(context, () => h.executor.execute({
        tool: call.tool ?? TOOL,
        target: { type: 'requirement', id: target },
        arguments: { requirement_id: target, patch: { summary: call.summary ?? '本周已完成联调' } },
        method: 'PATCH',
        path: `/api/agent/requirements/${target}`,
    })));
    const body = JSON.parse(result.content[0].text) as {
        ok: boolean; resultType?: string;
        error: { code: string; message: string; details: { confirm_token?: string; summary?: { action: string; fields: Array<{ label: string; value: string }> }; authorization?: Record<string, unknown> } | null } | null;
    };
    return { body, code: body.error?.code, token: body.error?.details?.confirm_token };
}

const preauth = (extra: Call = {}): Call => ({ mode: 'preauthorized', note: NOTE, ...extra });

/** 走完"申请预授权 → 用户确认 → 带票重调"，返回已生效的授权票。 */
async function establishGrant(h: ReturnType<typeof harness>, extra: Call = {}): Promise<string> {
    const requested = await write(h, preauth(extra));
    expect(requested.code).toBe('CONFIRM_REQUIRED');
    const token = requested.token as string;
    expect((await write(h, preauth({ ...extra, token }))).body.ok).toBe(true);
    return token;
}

describe('preauthorization requires a server-side grant confirmed by the user', () => {
    afterEach(() => vi.useRealTimers());

    it('a caller declaration alone never writes: it returns a confirmation card that states the standing scope', async () => {
        const h = harness();
        const requested = await write(h, preauth());

        expect(h.api.request).not.toHaveBeenCalled();
        expect(requested.body).toMatchObject({ ok: false, resultType: 'input_required', error: { code: 'CONFIRM_REQUIRED' } });
        expect(requested.token).toMatch(/^[0-9a-f]{16}$/);
        expect(requested.body.error?.details?.authorization).toMatchObject({
            mode: 'preauthorized', scope: 'target:requirement:req-1', max_uses: 20,
        });
        const summary = requested.body.error?.details?.summary;
        expect(summary?.action).toContain('免逐次确认');
        expect(summary?.fields.some(field => field.label === '免确认授权范围' && field.value.includes('20 次'))).toBe(true);

        // 反复声明也一样：每次都只是又一张待确认卡。
        expect((await write(h, preauth())).code).toBe('CONFIRM_REQUIRED');
        expect(h.api.request).not.toHaveBeenCalled();
    });

    it('legitimate automation still succeeds: confirm once, then later writes on the same target need no further confirmation', async () => {
        const h = harness();
        const token = await establishGrant(h);
        expect(h.api.request).toHaveBeenCalledTimes(1);

        for (const summary of ['周二进展', '周三进展', '周四进展']) {
            expect((await write(h, preauth({ token, summary }))).body.ok).toBe(true);
        }
        expect(h.api.request).toHaveBeenCalledTimes(4);
        // 审计元数据照旧随写入下发，业务参数不混入预授权字段。
        const sent = h.api.request.mock.calls[3][2];
        expect(sent.mcp_context).toMatchObject({ confirmation_mode: 'preauthorized', authorization_note: NOTE });
        expect(sent.arguments).toEqual({ requirement_id: 'req-1', patch: { summary: '周四进展' } });
        expect(h.store.grantRemainingOf(token)).toBe(16);
    });

    it('the confirmed write must be the one the user saw: changed parameters do not activate the grant', async () => {
        const h = harness();
        const { token } = await write(h, preauth());

        expect((await write(h, preauth({ token, summary: '被换掉的内容' }))).code).toBe('CONFIRM_PARAMS_DRIFTED');
        expect(h.api.request).not.toHaveBeenCalled();
        // 原参数仍可完成确认。
        expect((await write(h, preauth({ token }))).body.ok).toBe(true);
    });

    it('scope mismatch falls back to confirmation: another target, tool or user cannot use the grant', async () => {
        const h = harness();
        const token = await establishGrant(h);

        expect((await write(h, preauth({ token, target: 'req-2' }))).code).toBe('PREAUTHORIZATION_SCOPE_MISMATCH');
        expect((await write(h, preauth({ token, tool: 'codrive.bug.save' }))).code).toBe('CONFIRM_TOKEN_TOOL_MISMATCH');
        expect((await write(h, preauth({ token, user: 'user-2' }))).code).toBe('CONFIRM_TOKEN_USER_MISMATCH');
        expect(h.api.request).toHaveBeenCalledTimes(1);

        // 回到确认流程：不带票重新调用拿到的是新的确认卡，而不是放行。
        expect((await write(h, preauth({ target: 'req-2' }))).code).toBe('CONFIRM_REQUIRED');
        // 被拒不消耗授权，原范围内仍可用。
        expect((await write(h, preauth({ token }))).body.ok).toBe(true);
    });

    it('an expired grant is refused and the next write needs confirmation again', async () => {
        vi.useFakeTimers();
        vi.setSystemTime(new Date('2026-11-27T10:00:00Z'));
        const h = harness();
        const token = await establishGrant(h);

        vi.setSystemTime(new Date(Date.parse('2026-11-27T10:00:00Z') + TTL_MS + 1));
        expect((await write(h, preauth({ token }))).code).toBe('CONFIRM_TOKEN_EXPIRED');
        expect((await write(h, preauth())).code).toBe('CONFIRM_REQUIRED');
        expect(h.api.request).toHaveBeenCalledTimes(1);
    });

    it('a revoked grant is refused, revocation itself writes nothing, and only the grantor can revoke', async () => {
        const h = harness();
        const token = await establishGrant(h);

        expect((await write(h, { mode: 'required', token, user: 'user-2' })).code).toBe('CONFIRM_TOKEN_USER_MISMATCH');
        expect((await write(h, preauth({ token }))).body.ok).toBe(true);

        expect((await write(h, { mode: 'required', token })).code).toBe('PREAUTHORIZATION_REVOKED');
        expect(h.api.request).toHaveBeenCalledTimes(2);
        expect((await write(h, preauth({ token }))).code).toBe('PREAUTHORIZATION_REVOKED');
        expect((await write(h, preauth())).code).toBe('CONFIRM_REQUIRED');
        expect(h.api.request).toHaveBeenCalledTimes(2);
    });

    it('a pending request can be revoked before the user ever confirms it', async () => {
        const h = harness();
        const { token } = await write(h, preauth());

        expect((await write(h, { mode: 'required', token })).code).toBe('PREAUTHORIZATION_REVOKED');
        expect((await write(h, preauth({ token }))).code).toBe('PREAUTHORIZATION_REVOKED');
        expect(h.api.request).not.toHaveBeenCalled();
    });

    it('replay is bounded: the grant stops after the configured number of writes', async () => {
        const h = harness({ maxUses: 3 });
        const token = await establishGrant(h);

        expect((await write(h, preauth({ token, summary: '第二次' }))).body.ok).toBe(true);
        expect((await write(h, preauth({ token, summary: '第三次' }))).body.ok).toBe(true);
        expect((await write(h, preauth({ token, summary: '第四次' }))).code).toBe('PREAUTHORIZATION_EXHAUSTED');
        expect(h.api.request).toHaveBeenCalledTimes(3);
    });

    it('forged tickets and ordinary tickets cannot stand in for a grant', async () => {
        const h = harness();

        expect((await write(h, preauth({ token: 'deadbeefdeadbeef' }))).code).toBe('CONFIRM_TOKEN_INVALID');
        // 普通确认票只确认了"这一次"，不能在预授权模式下当授权记录用。
        const ordinary = (await write(h)).token as string;
        expect((await write(h, preauth({ token: ordinary }))).code).toBe('PREAUTHORIZATION_GRANT_REQUIRED');
        expect(h.api.request).not.toHaveBeenCalled();
        // 该普通票没有被消耗，仍可按默认流程用一次。
        expect((await write(h, { token: ordinary })).body.ok).toBe(true);
        expect((await write(h, { token: ordinary })).code).toBe('CONFIRM_TOKEN_ALREADY_USED');
    });

    it('a grant never becomes a general-purpose ticket outside preauthorized mode', async () => {
        const h = harness();
        const token = await establishGrant(h);

        expect((await write(h, { token, summary: '脱离预授权模式' })).code).toBe('PREAUTHORIZATION_MODE_REQUIRED');
        expect(h.api.request).toHaveBeenCalledTimes(1);
        // 没带票的默认调用完全不受授权影响。
        expect((await write(h)).code).toBe('CONFIRM_REQUIRED');
    });

    it('confirming a preauthorization card without the mode executes that one write and creates no grant', async () => {
        const h = harness();
        const { token } = await write(h, preauth());

        expect((await write(h, { token })).body.ok).toBe(true);
        expect((await write(h, preauth({ token, summary: '想接着用' }))).code).toBe('CONFIRM_TOKEN_ALREADY_USED');
        expect(h.api.request).toHaveBeenCalledTimes(1);
    });

    it('without a target the scope narrows to identical parameters instead of having no boundary', async () => {
        const h = harness();
        const call: ToolCallContext = { rpcRequestId: 'fixture', signal: new AbortController().signal, confirmationMode: 'preauthorized', authorizationNote: NOTE };
        const inspect = (args: Record<string, unknown>, token?: string) => userContext.run({ userId: 'user-1' } as never,
            () => toolCallContext.run(call, () => h.gate.inspect({ tool: 'codrive.case_set.save', args, token })));

        const requested = inspect({ name: '回归集' });
        expect((requested?.error?.details as { authorization: { scope: string } }).authorization.scope).toMatch(/^args:[0-9a-f]{32}$/);
        const token = (requested?.error?.details as { confirm_token: string }).confirm_token;
        expect(inspect({ name: '回归集' }, token)).toBeUndefined();
        expect(inspect({ name: '回归集' }, token)).toBeUndefined();
        expect(inspect({ name: '另一个集' }, token)?.error?.code).toBe('PREAUTHORIZATION_SCOPE_MISMATCH');
    });

    it('still requires an identified caller and a real note, and stays a no-op when the gate itself is off', async () => {
        const h = harness();
        expect((await write(h, preauth({ user: '' }))).code).toBe('CONFIRM_UNIDENTIFIED_CALLER');
        expect((await write(h, { mode: 'preauthorized' })).code).toBe('PREAUTHORIZATION_NOTE_REQUIRED');
        expect((await write(h, { mode: 'preauthorized', note: '   ' })).code).toBe('PREAUTHORIZATION_NOTE_REQUIRED');
        expect((await write(h, { note: NOTE })).code).toBe('PREAUTHORIZATION_MODE_REQUIRED');
        expect(h.api.request).not.toHaveBeenCalled();

        // 门禁未启用（未配密钥）时所有写本来就不需要票，预授权不额外拦也不额外放。
        const off = harness({ secret: '' });
        expect((await write(off, preauth())).body.ok).toBe(true);
        expect((await write(off)).body.ok).toBe(true);
    });
});
