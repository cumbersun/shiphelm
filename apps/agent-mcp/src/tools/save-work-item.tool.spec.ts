import { describe, expect, it, vi } from 'vitest';
import { AGENT_MCP_TOOL_NAMES } from './tool-catalog';
import { SaveWorkItemTool } from './save-work-item.tool';

const CREATE_ARGS = { requirement_id: 'req-1', node_id: 'node-1', title: 'T' };

describe('SaveWorkItemTool', () => {
    it('registers under the merged tool name', () => {
        expect(AGENT_MCP_TOOL_NAMES).toContain('codrive.work_item.save');
    });

    // ---- create branch (id omitted) ----

    it('creates via legacy wire name, flat arguments and POST when id is omitted', async () => {
        const toolResult = { content: [{ type: 'text' as const, text: '{"ok":true}' }] };
        const executor = { execute: vi.fn().mockResolvedValue(toolResult) };
        const tool = new SaveWorkItemTool(executor as never);
        const argumentsPayload = {
            requirement_id: 'req/1',
            node_id: 'node/1',
            title: 'Implement API',
            work_item_info: 'Ship the vertical slice',
            priority: 'P1',
            assignee_user_id: 'user-1',
            planned_start_at: '2026-07-15',
            planned_end_at: '2026-07-16',
            estimate_days: 1.5,
        };

        const result = await tool.handle(argumentsPayload);

        expect(executor.execute).toHaveBeenCalledWith(expect.objectContaining({
            tool: 'codrive.work_item.create',
            target: { type: 'node', id: 'node/1' },
            // 模型侧 work_item_info 在 wire 层落回 description（2026-09-07 改名）。
            arguments: (({ work_item_info: info, ...rest }) => ({ ...rest, description: info }))(argumentsPayload),
            method: 'POST',
            path: '/api/agent/work-items',
        }));
        expect(result).toBe(toolResult);
    });

    // T74（2026-08-25）：工具侧行为不变——省略就是不传；变的是「不传」的含义，
    // 由旧的「建成未分配」改成「服务端默认挂创建人」。所以这里仍断言不透传该字段。
    it('creates without assignee_user_id so the server can default it to the creator (T74)', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };

        const result = await new SaveWorkItemTool(executor as never).handle(CREATE_ARGS);

        expect(result.isError).toBeUndefined();
        expect(executor.execute).toHaveBeenCalledWith(
            expect.objectContaining({
                tool: 'codrive.work_item.create',
                arguments: expect.not.objectContaining({ assignee_user_id: expect.anything() }),
            }),
        );
    });

    it.each([
        ['missing requirement_id', { node_id: 'node-1', title: 'T' }],
        ['missing node_id', { requirement_id: 'req-1', title: 'T' }],
        ['missing title', { requirement_id: 'req-1', node_id: 'node-1' }],
    ])('still enforces create-required %s', async (_name, input) => {
        const executor = { execute: vi.fn() };

        const result = await new SaveWorkItemTool(executor as never).handle(input as Record<string, unknown>);

        expect(result.isError).toBe(true);
        expect(executor.execute).not.toHaveBeenCalled();
    });

    it('rejects update-only status on the create branch', async () => {
        const executor = { execute: vi.fn() };

        const result = await new SaveWorkItemTool(executor as never)
            .handle({ ...CREATE_ARGS, status: 'in_progress' });

        expect(result.isError).toBe(true);
        expect(executor.execute).not.toHaveBeenCalled();
    });

    it.each([
        ['non-ISO date', { ...CREATE_ARGS, planned_start_at: 'July 15, 2026' }],
        ['invalid calendar date', { ...CREATE_ARGS, planned_start_at: '2026-02-31' }],
        ['datetime instead of date', { ...CREATE_ARGS, planned_start_at: '2026-07-15T00:00:00Z' }],
        ['invalid priority', { ...CREATE_ARGS, priority: 'p1' }],
        ['non-positive estimate', { ...CREATE_ARGS, estimate_days: 0 }],
        ['reversed dates', { ...CREATE_ARGS, planned_start_at: '2026-07-17', planned_end_at: '2026-07-16' }],
    ])('still delegates backend-owned create-side %s validation', async (_name, input) => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };

        const result = await new SaveWorkItemTool(executor as never).handle(input as Record<string, unknown>);

        expect(result.isError).toBeUndefined();
        expect(executor.execute).toHaveBeenCalledOnce();
    });

    it('accepts a real leap-day date on create', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };

        const result = await new SaveWorkItemTool(executor as never)
            .handle({ ...CREATE_ARGS, planned_start_at: '2028-02-29' });

        expect(result.isError).toBeUndefined();
        expect(executor.execute).toHaveBeenCalledOnce();
    });

    // ---- update branch (id provided) ----

    it('updates via legacy wire name, repacked patch and PATCH when id is provided', async () => {
        const toolResult = { content: [{ type: 'text' as const, text: '{"ok":true}' }] };
        const executor = { execute: vi.fn().mockResolvedValue(toolResult) };
        const tool = new SaveWorkItemTool(executor as never);

        const result = await tool.handle({
            id: 'work/item-1',
            status: 'in_progress',
            priority: 'P0',
            work_item_info: 'Started',
        });

        expect(executor.execute).toHaveBeenCalledWith(expect.objectContaining({
            tool: 'codrive.work_item.update',
            target: { type: 'work_item', id: 'work/item-1' },
            arguments: {
                work_item_id: 'work/item-1',
                patch: { status: 'in_progress', priority: 'P0', description: 'Started' },
            },
            method: 'PATCH',
            path: '/api/agent/work-items/work%2Fitem-1',
        }));
        expect(result).toBe(toolResult);
    });

    // hotfix/20260904-work-item-save-description-drift：describe 一直写着 "ignored when updating"，
    // 代码却让 strict() 拒（prod 2026-09-04 10:55 实测 "Unrecognized key(s): 'requirement_id'"）。
    // 现在代码兑现 describe：剥离、不报错、不进 patch（否则会进参数指纹）。
    it('ignores create-only requirement_id/node_id on the update branch instead of rejecting', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };

        const result = await new SaveWorkItemTool(executor as never)
            .handle({ id: 'work-1', requirement_id: 'req-1', node_id: 'node-1', status: 'completed' });

        expect(result.isError).toBeUndefined();
        expect(executor.execute).toHaveBeenCalledWith(expect.objectContaining({
            tool: 'codrive.work_item.update',
            arguments: { work_item_id: 'work-1', patch: { status: 'completed' } },
        }));
    });

    it.each([
        ['invalid status', { id: 'work-1', status: 'doing' }],
        ['non-positive estimate', { id: 'work-1', estimate_days: -1 }],
        ['empty patch', { id: 'work-1' }],
        ['reversed dates', { id: 'work-1', planned_start_at: '2026-07-17', planned_end_at: '2026-07-16' }],
    ])('still delegates backend-owned update-side %s validation', async (_name, input) => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };

        const result = await new SaveWorkItemTool(executor as never).handle(input as Record<string, unknown>);

        expect(result.isError).toBeUndefined();
        expect(executor.execute).toHaveBeenCalledOnce();
    });

    it('allows clearing planned dates with an empty string on update', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };

        const result = await new SaveWorkItemTool(executor as never)
            .handle({ id: 'work-1', planned_start_at: '' });

        expect(result.isError).toBeUndefined();
        expect(executor.execute).toHaveBeenCalledWith(
            expect.objectContaining({ arguments: { work_item_id: 'work-1', patch: { planned_start_at: '' } } }),
        );
    });

    // ---- shared ----

    it('rejects camelCase and unknown transport fields on both branches', async () => {
        const executor = { execute: vi.fn() };
        const tool = new SaveWorkItemTool(executor as never);

        const camel = await tool.handle({ requirementId: 'req-1', node_id: 'node-1', title: 'T' });
        const unknown = await tool.handle({ id: 'work-1', due_at: '2026-07-15' });

        expect(camel.isError).toBe(true);
        expect(unknown.isError).toBe(true);
        expect(executor.execute).not.toHaveBeenCalled();
    });

    // T55.1：allowed_keys 全量补齐——报错自带当层合法键，模型不用瞎猜重试。
    it('reports allowed_keys for each legacy branch', async () => {
        const executor = { execute: vi.fn() };
        const tool = new SaveWorkItemTool(executor as never);

        const createBranch = await tool.handle({ ...CREATE_ARGS, status: 'pending' });
        // 顶层未知键：两个分支共用的合并 schema 报 allowed_keys（更新分支的创建专用键现在被剥离而
        // 不是拒绝，所以更新侧不再有"分支专属未知键"这条报错路径）。
        const topLevelUnknown = await tool.handle({ id: 'work-1', due_at: '2026-07-15' });

        type Envelope = { error: { details: Array<{ code: string; allowed_keys?: string[] }> } };
        const findIssue = (result: typeof createBranch) => (result.structuredContent as Envelope).error.details
            .find((item) => item.code === 'unrecognized_keys');

        expect(findIssue(createBranch)?.allowed_keys).toEqual(
            expect.arrayContaining(['requirement_id', 'node_id', 'title']),
        );
        expect(findIssue(createBranch)?.allowed_keys).not.toContain('status');
        expect(findIssue(topLevelUnknown)?.allowed_keys).toEqual(
            expect.arrayContaining(['id', 'title', 'status', 'planned_end_at']),
        );
        expect(findIssue(topLevelUnknown)?.allowed_keys).not.toContain('due_at');
    });
});

// T74（QC 2026-08-25）：QC 现场截图里 Abee 的确认卡写「经办人：未分配」，就是被这两处
// describe 引导出来的——旧文案主动教模型「留空建成未分配状态交给人工指派」。服务端已改成
// 默认挂创建人，文案必须同步，否则会出现「落库是创建人、卡片写未分配」的自相矛盾。
describe('SaveWorkItemTool assignee wording (T74)', () => {
    const tool = new SaveWorkItemTool({ execute: vi.fn() } as never);
    const assigneeDescribe = (tool.inputSchema as Record<string, { description?: string }>)
        .assignee_user_id?.description ?? '';

    it('no longer tells the model that leaving the assignee empty means unassigned', () => {
        expect(assigneeDescribe).not.toMatch(/unassigned/i);
        expect(tool.description).not.toContain('未分配状态');
    });

    it('tells the model the server defaults the assignee to the creator', () => {
        expect(assigneeDescribe).toMatch(/defaults it .*to the creator/i);
        expect(tool.description).toContain('默认挂创建人本人');
    });

    it('tells the model to write 默认当前用户 on the confirmation card, not 未分配', () => {
        expect(tool.description).toContain('经办人：默认当前用户');
        expect(tool.description).toContain('不要写"未分配"');
    });
});

describe('SaveWorkItemTool node name resolution (T78)', () => {
    const tool = new SaveWorkItemTool({ execute: vi.fn() } as never);
    const nodeDescribe = (tool.inputSchema as Record<string, { description?: string }>)
        .node_id?.description ?? '';

    // 两轮"禁止替换"式收紧都被实测证伪：系统提示第一节「写操作确认（最高优先级）」明确要求
    // "不要自己先问一轮再调用，直接调、等服务端拦"，而禁令要求"先别出确认卡、先追问"，
    // 两者硬冲突，模型服从了标着最高优先级的那条。根子其实在产品层——前端把 review 工作项
    // 渲染成流程条上的节点，用户照着 UI 说"在需求信息审查节点下建"是完全合理的表达。
    // 所以改成正面口径：照建，但把"它其实挂在哪个真实节点下"写进确认卡让用户看得见。
    it('explains that flow-bar names may be work items under a real node', () => {
        expect(nodeDescribe).toMatch(/actually work items sitting under a real node/i);
    });

    it('names the two AI review items so the model can recognise them', () => {
        expect(nodeDescribe).toContain('需求信息审查');
        expect(nodeDescribe).toContain('需求质量审查');
        expect(tool.description).toContain('需求信息审查');
    });

    it('asks the model to create under the real node and spell out the relationship', () => {
        expect(nodeDescribe).toMatch(/create under the real node/i);
        expect(nodeDescribe).toContain('spell that relationship out on the confirmation card');
        expect(tool.description).toContain('在确认卡上把关系写出来');
    });

    it('warns that a bare node name reads as if the model misheard', () => {
        expect(nodeDescribe).toMatch(/would read as if you misheard/i);
    });

    it('still refuses to pick the closest-sounding node when nothing matches', () => {
        expect(nodeDescribe).toMatch(/instead of picking the closest-sounding one/i);
        expect(tool.description).toContain('不要挑个名字最像的顶上');
    });

    it('no longer carries the prohibition wording that conflicted with the confirm-first rule', () => {
        expect(tool.description).not.toContain('必须停下来说明');
        expect(tool.description).not.toContain('禁止静默改建到别的节点');
        expect(nodeDescribe).not.toMatch(/do NOT pick a substitute yourself/i);
    });

    it('keeps the existing node_id sourcing guidance intact', () => {
        expect(nodeDescribe).toContain('codrive.requirement_node.search');
        expect(nodeDescribe).toContain('codrive.entity.resolve');
    });
});

describe('SaveWorkItemTool status wording (T80)', () => {
    const tool = new SaveWorkItemTool({ execute: vi.fn() } as never);
    const statusDescribe = (tool.inputSchema as Record<string, { description?: string }>)
        .status?.description ?? '';

    it('warns against proposing skipped as a substitute for an unsupported delete', () => {
        expect(statusDescribe).toMatch(/never propose it as a workaround/i);
        expect(statusDescribe).toMatch(/no delete tool/i);
    });

    it('still documents the full set of backend-validated status values', () => {
        expect(statusDescribe).toMatch(/pending, in_progress, completed or skipped/i);
    });
});

// hotfix/20260904-work-item-save-description-drift（prod 2026-09-04，REQ-1124「需求验收」）：
// 模型把 description 当"本次操作的说明"填，每次措辞不同 → 参数指纹漂移 → 确认票连续 4 次
// CONFIRM_PARAMS_DRIFTED；指纹碰巧一致时更糟——会覆盖工作项描述正文。三道防线一起钉死。
// 2026-09-07 第二刀：describe 对冲后 pre 仍复现（limen 自家工具的 description 反复强调把模型带偏），
// 模型可见字段改名 work_item_info，旧名 description 一律拒绝并指路，wire 层不变。
describe('SaveWorkItemTool description misuse guard (hotfix 20260904)', () => {
    const tool = new SaveWorkItemTool({ execute: vi.fn() } as never);
    const schema = tool.inputSchema as Record<string, { description?: string } | undefined>;
    const infoDescribe = schema.work_item_info?.description ?? '';

    it('exposes work_item_info instead of description and says it is the body, not a note', () => {
        expect(schema.description).toBeUndefined();
        expect(infoDescribe).toMatch(/description body/i);
        expect(infoDescribe).toContain('Not a note, reason or summary of the current call');
        expect(infoDescribe).toContain('has no "description" parameter');
    });

    it('rejects the old description key on create and on update, pointing at work_item_info', async () => {
        const executor = { execute: vi.fn() };
        const t = new SaveWorkItemTool(executor as never);
        // 不断言 hint：MCP SDK 在参数送到 handle() 之前就用同一份 schema 校验过一遍，description
        // 从改名起就不在 schema 里，这条 unrecognized_keys 报错在真实调用链路里根本走不到这个函数，
        // 这里能验证到的只有 allowed_keys（SDK 报错文案是它自己拼的，不经过 fromValidationError）。
        type Envelope = { error: { details: Array<{ code: string; keys?: string[]; allowed_keys?: string[] }> } };
        for (const args of [
            { requirement_id: 'req-1', node_id: 'node-1', title: 'x', description: '用户已确认' },
            { id: 'work-1', description: '用户已确认', planned_end_at: '2026-09-04' },
        ]) {
            const result = await t.handle(args);
            expect(result.isError).toBe(true);
            const issue = (result.structuredContent as Envelope).error.details.find((d) => d.code === 'unrecognized_keys');
            expect(issue?.keys).toEqual(['description']);
            expect(issue?.allowed_keys).toContain('work_item_info');
            expect(issue?.allowed_keys).not.toContain('description');
        }
        expect(executor.execute).not.toHaveBeenCalled();
    });

    it('maps work_item_info to wire description on both branches so backend/audit/fingerprint stay unchanged', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        const t = new SaveWorkItemTool(executor as never);
        await t.handle({ requirement_id: 'req-1', node_id: 'node-1', title: 'x', work_item_info: '正文' });
        await t.handle({ id: 'work-1', work_item_info: '正文2' });
        const [create, update] = executor.execute.mock.calls.map((c) => c[0] as { arguments: Record<string, unknown> });
        expect(create.arguments).toEqual({ requirement_id: 'req-1', node_id: 'node-1', title: 'x', description: '正文' });
        expect(update.arguments).toEqual({ work_item_id: 'work-1', patch: { description: '正文2' } });
        expect(JSON.stringify(executor.execute.mock.calls)).not.toContain('work_item_info');
    });

    it('sends a server-built confirmation summary on update, listing every field that will be written', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };

        await new SaveWorkItemTool(executor as never).handle({
            id: 'work-1',
            work_item_info: '用户已确认，将工作项计划截止时间写入 2026-09-04',
            planned_end_at: '2026-09-04',
        });

        expect(executor.execute).toHaveBeenCalledWith(expect.objectContaining({
            confirmSummary: {
                action: '更新工作项',
                fields: [
                    { label: '工作项', value: 'work-1' },
                    { label: '描述', value: '用户已确认，将工作项计划截止时间写入 2026-09-04' },
                    { label: '计划截止', value: '2026-09-04' },
                ],
            },
        }));
    });

    it('renders an empty string as 清空 and truncates long description on the card', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        const longText = 'x'.repeat(200);

        await new SaveWorkItemTool(executor as never)
            .handle({ id: 'work-1', planned_start_at: '', work_item_info: longText, estimate_days: 2 });

        const call = executor.execute.mock.calls[0][0] as { confirmSummary: { fields: Array<{ label: string; value: string }> } };
        const byLabel = Object.fromEntries(call.confirmSummary.fields.map((f) => [f.label, f.value]));
        expect(byLabel['计划开始']).toBe('清空');
        expect(byLabel['描述']).toBe(`${'x'.repeat(80)}…`);
        expect(byLabel['预估天数']).toBe('2');
    });

    it('sends a server-built confirmation summary on create, spelling out the defaulted assignee (T74)', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };

        await new SaveWorkItemTool(executor as never).handle({ ...CREATE_ARGS, planned_end_at: '2026-09-09' });

        expect(executor.execute).toHaveBeenCalledWith(expect.objectContaining({
            confirmSummary: {
                action: '新建工作项',
                fields: [
                    { label: '经办人', value: '默认当前用户' },
                    { label: '所属需求', value: 'req-1' },
                    { label: '所属节点', value: 'node-1' },
                    { label: '标题', value: 'T' },
                    { label: '计划截止', value: '2026-09-09' },
                ],
            },
        }));
    });

    it('keeps the confirmation fingerprint input (arguments) free of create-only keys on update', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };

        await new SaveWorkItemTool(executor as never)
            .handle({ id: 'work-1', requirement_id: 'req-1', planned_end_at: '2026-09-04' });

        const call = executor.execute.mock.calls[0][0] as { arguments: Record<string, unknown> };
        expect(call.arguments).toEqual({ work_item_id: 'work-1', patch: { planned_end_at: '2026-09-04' } });
    });
});

// PD 反馈（2026-09-04）：用户只说"排期写到今天"，模型只填截止日期就出确认卡、没追问开始日期。
// 业务口径：排期是一对日期，缺一个先问另一个。按团队判据"做错会立刻被用户看见"的归 describe 单层。
describe('SaveWorkItemTool schedule pairing wording (PD 2026-09-04)', () => {
    const tool = new SaveWorkItemTool({ execute: vi.fn() } as never);
    const schema = tool.inputSchema as Record<string, { description?: string }>;
    const startDescribe = schema.planned_start_at?.description ?? '';
    const endDescribe = schema.planned_end_at?.description ?? '';

    it('tells the model scheduling is a start/end pair and to ask for the missing date', () => {
        expect(startDescribe).toMatch(/Scheduling is a pair/i);
        expect(startDescribe).toMatch(/ASK the user for the missing date before calling/);
        expect(startDescribe).toMatch(/do not guess it and do not write just one side/i);
        expect(endDescribe).toMatch(/Same pairing rule/i);
        expect(endDescribe).toContain('排期写到今天');
        expect(endDescribe).toMatch(/ask for the start date first/i);
    });

    it('keeps the "already scheduled, change one side" path open by passing the other value unchanged', () => {
        expect(startDescribe).toMatch(/pass the existing value for the other side unchanged/i);
    });

    it('states the rule in the tool description too', () => {
        expect(tool.description).toContain('排期是"计划开始 + 计划截止"一对');
        expect(tool.description).toContain('先反问另一个日期再调用');
    });

    it('still documents that an empty string clears a date', () => {
        expect(startDescribe).toMatch(/Empty string clears/);
        expect(endDescribe).toMatch(/Empty string clears/);
    });
});
