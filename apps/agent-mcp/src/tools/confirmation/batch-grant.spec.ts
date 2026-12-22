import { describe, expect, it, vi, afterEach } from 'vitest';
import { userContext } from '../../auth/user-context';
import { PendingConfirmationStore } from './pending-confirmation.store';
import { WriteConfirmationService } from './write-confirmation.service';
import { SaveBugTool, BUG_CREATE_WIRE_TOOL } from '../save-bug.tool';
import { SaveRequirementTool, REQUIREMENT_CREATE_WIRE_TOOL } from '../save-requirement.tool';
import { GrantBugBatchTool } from '../grant-bug-batch.tool';
import { toolCallContext } from '../../mcp/tool-call-context';

/**
 * F25 批次确认票的硬断言。
 *
 * 批次票放松的**只有参数指纹**一项（每条 Bug 参数天然不同，比对它等于让票用不了）；
 * 换来的是"用户确认一次、subagent 建 N 条"。所以这里要逐条钉死它**没有**放松的部分：
 * 限次、绑工具、绑用户、会过期、无票仍拒。少一条，批次票就成了绕过写入门禁的后门。
 *
 * 对应《F25 开发任务清单》AC-1。
 */

const GRANT_TOOL = BUG_CREATE_WIRE_TOOL;

function service(overrides: { secret?: string; ttlMs?: number; store?: PendingConfirmationStore } = {}) {
    const config = {
        mcpWriteConfirmSecret: overrides.secret ?? 'test-secret-value',
        mcpWriteConfirmTtlMs: overrides.ttlMs ?? 30 * 60 * 1000,
        get writeConfirmationEnabled() { return this.mcpWriteConfirmSecret !== ''; },
    };
    return new WriteConfirmationService(overrides.store ?? new PendingConfirmationStore(), config as never);
}

function asUser<T>(userId: string, run: () => T): T {
    return userContext.run({ userId } as never, run);
}

/** 模拟一条 subagent 的建单调用：参数每条都不一样，正是单条票扛不住的地方。 */
function createRow(gate: WriteConfirmationService, token: string, index: number, userId = 'user-1') {
    return asUser(userId, () => gate.inspect({
        tool: GRANT_TOOL,
        args: { title: `第 ${index} 条 Bug`, description: `描述 ${index}` },
        token,
    }));
}

describe('F25 批次确认票', () => {
    afterEach(() => vi.useRealTimers());

    it('确认一次即可放行整批，且每条参数都不同也不会被判成参数漂移', () => {
        const gate = service();
        const grant = asUser('user-1', () => gate.grantBatch({ grantTool: GRANT_TOOL, size: 20 }))!;

        for (let index = 1; index <= 20; index += 1) {
            expect(createRow(gate, grant.token, index), `第 ${index} 条应放行`).toBeUndefined();
        }
    });

    it('用尽后第 N+1 条必须被拒，并明确告诉模型"别再开新票补建"', () => {
        const gate = service();
        const grant = asUser('user-1', () => gate.grantBatch({ grantTool: GRANT_TOOL, size: 3 }))!;

        for (let index = 1; index <= 3; index += 1) {
            expect(createRow(gate, grant.token, index)).toBeUndefined();
        }

        const overflow = createRow(gate, grant.token, 4);
        expect(overflow?.ok).toBe(false);
        expect(overflow?.error?.code).toBe('CONFIRM_BATCH_EXHAUSTED');
        // 拒绝理由要能让模型停手，而不是去重开一张票接着建。
        expect(overflow?.error?.message).toContain('不要');
    });

    it('别人的批次票用不了', () => {
        const gate = service();
        const grant = asUser('user-1', () => gate.grantBatch({ grantTool: GRANT_TOOL, size: 5 }))!;

        const stolen = createRow(gate, grant.token, 1, 'user-2');
        expect(stolen?.ok).toBe(false);
        expect(stolen?.error?.code).toBe('CONFIRM_TOKEN_USER_MISMATCH');
    });

    it('批次票只对被授权的那个工具有效，不能拿去删工作项', () => {
        const gate = service();
        const grant = asUser('user-1', () => gate.grantBatch({ grantTool: GRANT_TOOL, size: 5 }))!;

        const crossTool = asUser('user-1', () => gate.inspect({
            tool: 'codrive.work_item.delete',
            args: { id: 'wi-1' },
            token: grant.token,
        }));
        expect(crossTool?.ok).toBe(false);
        expect(crossTool?.error?.code).toBe('CONFIRM_TOKEN_TOOL_MISMATCH');
    });

    it('批次票会过期，过期后给的是"请重新确认"而不是"票无效"', () => {
        vi.useFakeTimers();
        const gate = service({ ttlMs: 30 * 60 * 1000 });
        const grant = asUser('user-1', () => gate.grantBatch({ grantTool: GRANT_TOOL, size: 10 }))!;

        expect(createRow(gate, grant.token, 1)).toBeUndefined();
        vi.advanceTimersByTime(30 * 60 * 1000 + 1);

        const late = createRow(gate, grant.token, 2);
        expect(late?.ok).toBe(false);
        expect(late?.error?.code).toBe('CONFIRM_TOKEN_EXPIRED');
    });

    it('没有票照样拦——批次票不是绕过门禁的后门', () => {
        const gate = service();
        asUser('user-1', () => gate.grantBatch({ grantTool: GRANT_TOOL, size: 10 }));

        // 拿到过一张批次票，不代表这个用户之后的裸调用就自动放行。
        const naked = asUser('user-1', () => gate.inspect({ tool: GRANT_TOOL, args: { title: '偷偷建一条' } }));
        expect(naked?.ok).toBe(false);
        expect(naked?.error?.code).toBe('CONFIRM_REQUIRED');
    });

    it('编造的票号一律拒绝', () => {
        const gate = service();
        const forged = createRow(gate, 'deadbeefdeadbeef', 1);
        expect(forged?.ok).toBe(false);
        expect(forged?.error?.code).toBe('CONFIRM_TOKEN_INVALID');
    });

    it('单条票的行为完全不受影响：同一张票用第二次仍然被拒', () => {
        const gate = service();
        const args = { title: '单条建一个 Bug' };
        const blocked = asUser('user-1', () => gate.inspect({ tool: GRANT_TOOL, args }));
        const token = (blocked?.error?.details as { confirm_token: string }).confirm_token;

        expect(asUser('user-1', () => gate.inspect({ tool: GRANT_TOOL, args, token }))).toBeUndefined();
        const replay = asUser('user-1', () => gate.inspect({ tool: GRANT_TOOL, args, token }));
        expect(replay?.ok).toBe(false);
        expect(replay?.error?.code).toBe('CONFIRM_TOKEN_ALREADY_USED');
    });

    it('门禁未启用时不发批次票——那种环境本来就不查票', () => {
        const gate = service({ secret: '' });
        expect(asUser('user-1', () => gate.grantBatch({ grantTool: GRANT_TOOL, size: 5 }))).toBeUndefined();
    });

    it('拿不到调用者身份时不发票，绝不签一张谁都能用的批次票', () => {
        const gate = service();
        expect(gate.grantBatch({ grantTool: GRANT_TOOL, size: 5 })).toBeUndefined();
    });

    it('余量随核销递减，回执条数与授权条数一致', () => {
        const store = new PendingConfirmationStore();
        const gate = service({ store });
        const grant = asUser('user-1', () => gate.grantBatch({ grantTool: GRANT_TOOL, size: 4 }))!;

        expect(grant.size).toBe(4);
        expect(store.remainingOf(grant.token)).toBe(4);
        createRow(gate, grant.token, 1);
        createRow(gate, grant.token, 2);
        expect(store.remainingOf(grant.token)).toBe(2);
    });
});

/**
 * F25 回归守卫：批次票绑定的工具名，必须与建 Bug 真正进入写执行器时用的名字一致。
 *
 * 这是 F25 在 test 环境栽的那一跤：票按 MCP 注册名 `codrive.bug.save` 铸，
 * 核销时收到的却是 wire 名 `codrive.bug.create`，必然 tool_mismatch。
 * 而**门禁只会安静地拒绝**——subagent 一条也建不出来，从外面看像是"卡住了"，
 * 花了两轮端到端才定位到。
 *
 * 光靠两边共用常量不够：常量被谁改了、或 save-bug 换了分支名，都还是会失配。
 * 所以这里**实测** SaveBugTool 建单分支真正传给执行器的 tool 名，再拿它去核销批次票。
 */
describe('F25 批次票与建单 wire 名的一致性（回归守卫）', () => {
    it('SaveBugTool 建单分支传给执行器的工具名 === 批次票绑定的名字', async () => {
        const captured: string[] = [];
        const executor = {
            execute: (req: { tool: string }) => { captured.push(req.tool); return Promise.resolve({ content: [] }); },
        };
        await new SaveBugTool(executor as never).handle({
            title: '守卫用例', bug_info: '守卫用例',
            bug_type: 'functional', client_types: ['fe'],
            discovery_method: 'qc_test', discovery_phase: 'test',
        });
        expect(captured).toEqual([BUG_CREATE_WIRE_TOOL]);
    });

    it('用那个真实名字核销批次票能放行（票绑错了这条就会挂）', () => {
        const gate = service();
        const grant = asUser('user-1', () => gate.grantBatch({ grantTool: BUG_CREATE_WIRE_TOOL, size: 3 }))!;

        const pass = asUser('user-1', () => gate.inspect({
            tool: BUG_CREATE_WIRE_TOOL,
            args: { title: '第 1 条', description: '...' },
            token: grant.token,
        }));
        expect(pass).toBeUndefined();
    });

    it('这张票不能拿去改 Bug —— 边界仍然收着', () => {
        const gate = service();
        const grant = asUser('user-1', () => gate.grantBatch({ grantTool: BUG_CREATE_WIRE_TOOL, size: 3 }))!;

        const update = asUser('user-1', () => gate.inspect({
            tool: 'codrive.bug.update',
            args: { bug_id: 'b-1' },
            token: grant.token,
        }));
        expect(update?.error?.code).toBe('CONFIRM_TOKEN_TOOL_MISMATCH');
    });
});

/**
 * 需求侧同款守卫。批量建需求改走 subagent 后，`codrive.requirement.save` 的建单分支
 * 同样以 wire 名 `codrive.requirement.create` 进执行器——与 Bug 侧是**同一个坑**。
 *
 * Bug 侧那次花了两轮完整端到端才定位（门禁安静拒绝、外部只看到"卡住"），
 * 需求侧不重蹈：这里同样**实测**真实传出的 tool 名，而不是只比对常量。
 */
describe('批次票与建需求 wire 名的一致性（回归守卫）', () => {
    it('SaveRequirementTool 建单分支传给执行器的工具名 === 批次票绑定的名字', async () => {
        const captured: string[] = [];
        const executor = {
            execute: (req: { tool: string }) => { captured.push(req.tool); return Promise.resolve({ content: [] }); },
        };
        await new SaveRequirementTool(executor as never).handle({
            title: '守卫用例', requirement_info: '守卫用例',
        });
        expect(captured).toEqual([REQUIREMENT_CREATE_WIRE_TOOL]);
    });

    it('用那个真实名字核销批次票能放行（票绑错了这条就会挂）', () => {
        const gate = service();
        const grant = asUser('user-1', () => gate.grantBatch({ grantTool: REQUIREMENT_CREATE_WIRE_TOOL, size: 3 }))!;

        const pass = asUser('user-1', () => gate.inspect({
            tool: REQUIREMENT_CREATE_WIRE_TOOL,
            args: { title: '第 1 条', description: '...' },
            token: grant.token,
        }));
        expect(pass).toBeUndefined();
    });

    it('这张票不能拿去改需求 —— 边界仍然收着', () => {
        const gate = service();
        const grant = asUser('user-1', () => gate.grantBatch({ grantTool: REQUIREMENT_CREATE_WIRE_TOOL, size: 3 }))!;

        const update = asUser('user-1', () => gate.inspect({
            tool: 'codrive.requirement.update',
            args: { requirement_id: 'r-1' },
            token: grant.token,
        }));
        expect(update?.error?.code).toBe('CONFIRM_TOKEN_TOOL_MISMATCH');
    });

    it('**两种对象的票不能互串**：建需求的票建不了 Bug，反之亦然', () => {
        const gate = service();

        const reqGrant = asUser('user-1', () => gate.grantBatch({ grantTool: REQUIREMENT_CREATE_WIRE_TOOL, size: 3 }))!;
        const misuseOnBug = asUser('user-1', () => gate.inspect({
            tool: BUG_CREATE_WIRE_TOOL, args: { title: 'x', description: 'y' }, token: reqGrant.token,
        }));
        expect(misuseOnBug?.error?.code).toBe('CONFIRM_TOKEN_TOOL_MISMATCH');

        const bugGrant = asUser('user-1', () => gate.grantBatch({ grantTool: BUG_CREATE_WIRE_TOOL, size: 3 }))!;
        const misuseOnReq = asUser('user-1', () => gate.inspect({
            tool: REQUIREMENT_CREATE_WIRE_TOOL, args: { title: 'x', description: 'y' }, token: bugGrant.token,
        }));
        expect(misuseOnReq?.error?.code).toBe('CONFIRM_TOKEN_TOOL_MISMATCH');
    });
});

/**
 * 缺陷 5 回归守卫（2026-09-01 无人值守回归 C12 实测复现）。
 *
 * 现场：表里一条 506 字标题，模型第一次调 grant 拿票、第二次带票复调时必须一字不差
 * 复述那 506 字——抄错一个字符指纹就对不上，票作废。实测后果不是慢，而是
 * **反复重申授权 4 次、run 中断、9 条 Bug 一条都没建成**。
 *
 * 这里锁死修复行为：**服务端截断后，即使模型第二次把 100 字之后的内容抄错了，指纹依然一致**。
 */
describe('超长标题不再打崩确认票（缺陷 5 回归）', () => {
    const long = '超长标题压力测试'.repeat(80);                       // 640 字
    const tailDiffers = '超长标题压力测试'.repeat(79) + '模型把尾巴抄错了';

    function grantOnce(tool: GrantBugBatchTool, title: string, token?: string) {
        return userContext.run({ userId: 'user-1' } as never, () =>
            toolCallContext.run({ confirmToken: token } as never, () =>
                tool.handle({ object_type: 'bug', rows: [{ title }] })));
    }
    const body = (r: unknown) => JSON.parse((r as { content: Array<{ text: string }> }).content[0].text);

    it('前 100 字相同、尾部不同的两个超长标题，第二次带票不再判为参数漂移', async () => {
        const tool = new GrantBugBatchTool(service());

        const first = body(await grantOnce(tool, long));
        expect(first.error?.code).toBe('CONFIRM_REQUIRED');
        const token = first.error.details.confirm_token;

        // 修复前：模型抄错尾巴 → CONFIRM_PARAMS_DRIFTED → 票作废 → 反复重申授权
        const second = body(await grantOnce(tool, tailDiffers, token));
        expect(second.error?.code).not.toBe('CONFIRM_PARAMS_DRIFTED');
        expect(second.ok).toBe(true);
        expect(second.result.batch_token).toBeTruthy();
    });

    it('确认卡里的标题被截断到 100 字并带省略号（避免撑爆确认卡）', async () => {
        const tool = new GrantBugBatchTool(service());
        const first = body(await grantOnce(tool, long));
        const shown = first.error.details.summary.fields[0].value;
        expect(shown.length).toBe(101);      // 100 字 + 一个省略号
        expect(shown.endsWith('…')).toBe(true);
    });

    it('grant 入参里除标题外没有任何正文字段——落库标题走任务清单文件，不受截断影响', () => {
        // inputSchema 是 zod raw shape（键即字段名），不是 JSON Schema。
        const shape = new GrantBugBatchTool(service()).inputSchema as Record<string, unknown>;
        expect(Object.keys(shape).sort()).toEqual(['authorization_note', 'confirm_token', 'confirmation_mode', 'object_type', 'rows']);
    });
});

/**
 * 标题收敛与入参兼容——**这些都刻意做在代码里，而不是写进提示词**。
 * 2026-09-01 教训：给 title 加长 describe 之后，模型第一次把 rows 传成了字符串数组，
 * 白跑一轮。能用代码消化的形状分歧，不要拿去占模型的注意力。
 */
describe('grant 入参的代码兜底', () => {
    const grant = (rows: unknown) => new GrantBugBatchTool({ inspect: () => undefined, grantBatch: () => undefined } as never)
        .handle({ object_type: 'bug', rows } as never);

    it('rows 传裸字符串数组也收下（模型实际会这么传）', async () => {
        const r = await grant(['第一条', '第二条']);
        expect(JSON.stringify(r)).not.toMatch(/VALIDATION_FAILED|Expected object/);
    });

    it('rows 传 {title} 数组照常收下', async () => {
        const r = await grant([{ title: '第一条' }]);
        expect(JSON.stringify(r)).not.toMatch(/VALIDATION_FAILED/);
    });
});

describe('summarizeTitle：超长标题收敛成能看的短标题', () => {
    // 通过公开行为验证：确认卡上的标题长度受控、且优先取首句
    const cardTitles = async (titles: string[]) => {
        const seen: string[] = [];
        await new GrantBugBatchTool({
            inspect: (i: { summary?: { fields?: Array<{ value: string }> } }) => {
                (i.summary?.fields ?? []).forEach(f => seen.push(f.value));
                return { ok: false } as never;
            },
            grantBatch: () => undefined,
        } as never).handle({ object_type: 'bug', rows: titles.map(t => ({ title: t })) } as never);
        return seen;
    };

    it('首句够短时取首句，而不是硬切一刀', async () => {
        const [t] = await cardTitles(['结算页优惠券显示为负数。' + '后续补充说明'.repeat(40)]);
        expect(t).toBe('结算页优惠券显示为负数。');
    });

    it('没有句末标点的超长串按长度收敛并加省略号', async () => {
        const [t] = await cardTitles(['超长标题'.repeat(200)]);
        expect(t.length).toBeLessThanOrEqual(101);
        expect(t.endsWith('…')).toBe(true);
    });

    it('多行文本先压平再收敛（确认卡本来就只有一行）', async () => {
        const [t] = await cardTitles(['第一行\n第二行\t第三行']);
        expect(t).toBe('第一行 第二行 第三行');
    });

    it('正常短标题原样不动', async () => {
        const [t] = await cardTitles(['登录页验证码失效']);
        expect(t).toBe('登录页验证码失效');
    });
});



describe('通用 MCP 批量授权说明', () => {
    it('工具和参数说明不依赖 Abee 私有编排环境', () => {
        const tool = new GrantBugBatchTool(service());
        expect([tool.description, tool.inputSchema.rows.description].join(' '))
            .not.toMatch(/read_file|SKILL\.md|bug-batch-import|requirement-batch-create|subagent|任务清单文件/);
        expect(tool.description).toContain('codrive.bug.save');
        expect(tool.description).toContain('codrive.requirement.save');
        expect(tool.description).toContain('confirm_token');
    });

    it.each(['bug', 'requirement'])('授权 %s 后可直接按回执逐条建单', async (objectType) => {
        const tool = new GrantBugBatchTool(service());
        const call = (token?: string) => asUser('user-1', () =>
            toolCallContext.run({ confirmToken: token } as never, () =>
                tool.handle({ object_type: objectType, rows: [{ title: '本批条目' }] })));
        const body = (r: any) => JSON.parse(r.content[0].text);
        const first = body(await call());
        const second = body(await call(first.error.details.confirm_token));
        expect(second.ok).toBe(true);
        expect(second.result.note).not.toMatch(/subagent|SKILL\.md|read_file/);
        expect(second.result.note).toContain(`codrive.${objectType}.save`);
        expect(second.result.note).toContain('confirm_token');
    });
});
