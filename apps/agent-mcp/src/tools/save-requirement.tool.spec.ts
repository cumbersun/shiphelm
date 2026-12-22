import { describe, expect, it, vi } from 'vitest';
import { AGENT_MCP_TOOL_NAMES } from './tool-catalog';
import { SaveRequirementTool } from './save-requirement.tool';

const CREATE_ARGS = {
    project_id: 'project-1',
    template_id: 'template-1',
    title: 'Title',
    requirement_info: 'Description',
    business_id: 'business-1',
    members: [{ role_key: 'PM', member_type: 'PARTICIPANT' as const, users: ['user-1'] }],
};

describe('SaveRequirementTool', () => {
    it('registers under the merged tool name', () => {
        expect(AGENT_MCP_TOOL_NAMES).toContain('codrive.requirement.save');
    });

    // T27：与 save-bug 对称的创建对象消歧规则（见 save-bug.tool.spec.ts 同名用例）。
    it('declares the create-target disambiguation rule with an opt-out', () => {
        const { description } = new SaveRequirementTool({ execute: vi.fn() } as never);

        expect(description).toContain('新建前先定对象类型');
        expect(description).toContain('先向用户问清楚');
        expect(description).not.toContain('ask_user_input');
        expect(description).toContain('不要多此一问');
    });

    it('advertises the same P2 default used by the backend', () => {
        expect(new SaveRequirementTool({ execute: vi.fn() } as never).inputSchema.priority.description).toContain('defaults to P2');
    });

    // ---- create branch (id omitted) ----

    it('creates via legacy wire name, flat arguments and POST when id is omitted', async () => {
        const toolResult = { content: [{ type: 'text' as const, text: '{"ok":true}' }] };
        const executor = { execute: vi.fn().mockResolvedValue(toolResult) };

        const result = await new SaveRequirementTool(executor as never).handle(CREATE_ARGS);

        expect(executor.execute).toHaveBeenCalledWith(expect.objectContaining({
            tool: 'codrive.requirement.create',
            target: { type: 'project', id: 'project-1' },
            // 模型侧 requirement_info 在 wire 层落回 description（2026-09-07 改名）。
            arguments: (({ requirement_info: info, ...rest }) => ({ ...rest, description: info }))(CREATE_ARGS),
            method: 'POST',
            path: '/api/agent/requirements',
        }));
        expect(result).toBe(toolResult);
    });

    it('exposes the regional form, collaboration and related requirements in create and confirmation', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        const tool = new SaveRequirementTool(executor as never);
        const fields = {
            info_review_sites: ['AU', 'EU'], collaboration_business_ids: ['business-b'],
            regional_collaboration_team: '主站（外部团队）', regional_operations: '否',
            regional_source: '合规', regional_publicity: '暂定', related_requirement_ids: ['REQ-1234'],
        };
        for (const key of Object.keys(fields)) expect(tool.inputSchema).toHaveProperty(key);
        await tool.handle({ ...CREATE_ARGS, ...fields });
        expect(executor.execute).toHaveBeenCalledWith(expect.objectContaining({
            arguments: expect.objectContaining(fields),
            confirmSummary: expect.objectContaining({ fields: expect.arrayContaining([
                { label: '是否宣发', value: '暂定' }, { label: '运营需求', value: '否' },
            ]) }),
        }));
        await tool.handle({ id: 'req-a', ...fields });
        expect(executor.execute).toHaveBeenLastCalledWith(expect.objectContaining({
            arguments: expect.objectContaining({ patch: fields }),
        }));
    });

    it('creates without priority (backend defaults to P2, REQ-9756)', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };

        const result = await new SaveRequirementTool(executor as never).handle(CREATE_ARGS);

        expect(result.isError).toBeUndefined();
        expect(executor.execute).toHaveBeenCalledWith(
            expect.objectContaining({ arguments: expect.not.objectContaining({ priority: expect.anything() }) }),
        );
    });

    it('accepts role groups with zero selected users (per 2026-08-14 拍板)', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };

        const result = await new SaveRequirementTool(executor as never).handle({
            ...CREATE_ARGS,
            members: [
                { role_key: 'PM', member_type: 'PARTICIPANT', users: [] },
                { role_key: 'PD', member_type: 'PARTICIPANT', users: [] },
            ],
        });

        expect(result.isError).toBeUndefined();
        expect(executor.execute).toHaveBeenCalledOnce();
    });

    // T44：template_id 放开为可选——留空通过 schema 校验，请求体里不带该字段，
    // T64 起由后端回落到平台默认模板（与手动创建同一条路径），模型不再为选模板调
    // reference.list 或追问用户。
    it('creates without template_id (backend falls back to the platform default template)', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        const input: Record<string, unknown> = { ...CREATE_ARGS };
        delete input.template_id;

        const result = await new SaveRequirementTool(executor as never).handle(input);

        expect(result.isError).toBeUndefined();
        expect(executor.execute).toHaveBeenCalledWith(
            expect.objectContaining({ arguments: expect.not.objectContaining({ template_id: expect.anything() }) }),
        );
    });

    it.each([
        ['title', 'title'],
    ])('still enforces create-required %s', async (_name, field) => {
        const executor = { execute: vi.fn() };
        const input: Record<string, unknown> = { ...CREATE_ARGS };
        delete input[field];

        const result = await new SaveRequirementTool(executor as never).handle(input);

        expect(result.isError).toBe(true);
        expect(executor.execute).not.toHaveBeenCalled();
    });

    it('allows title-only creation with verified space; backend supplies description fallback', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        const result = await new SaveRequirementTool(executor as never).handle({ title: '仅标题需求', space_id: 'space-1' });
        expect(result.isError).toBeUndefined();
        expect(executor.execute).toHaveBeenCalledWith(expect.objectContaining({
            arguments: { title: '仅标题需求', space_id: 'space-1' },
        }));
    });

    // 沿革：T123 放开 → T131 因占位业务线跨空间泄漏收紧回必填 → F17 随占位业务线
    // 永久废除重新放开（这次是留 NULL 而不是补占位）。project_id 始终可省略：
    // 服务端落该空间的占位项目，占位项目按空间隔离，不存在业务线那种泄漏。
    it('passes omitted project_id through to the backend (server fills placeholder project)', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        const input: Record<string, unknown> = { ...CREATE_ARGS };
        delete input.project_id;

        const result = await new SaveRequirementTool(executor as never).handle(input);

        expect(result.isError).toBeUndefined();
        expect(executor.execute).toHaveBeenCalledOnce();
    });

    // F17（2026-08-30）推翻 T131：business_id 改为选填，留空即建，界面显示「无」。
    // 旧断言写的是"省略 business_id 必须被拒"——那正是 PD 要消灭的追问行为的根源：
    // 模型照 describe 省略业务线，却在这里被拒，只能回头追问用户。
    it.each([
        ['omitted business_id', (() => { const args: Record<string, unknown> = { ...CREATE_ARGS }; delete args.business_id; return args; })()],
        ['omitted project and business', (() => {
            const args: Record<string, unknown> = { ...CREATE_ARGS };
            delete args.project_id;
            delete args.business_id;
            return args;
        })()],
    ])('accepts %s (F17: business_id optional; server leaves it NULL)', async (_name, input) => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };

        const result = await new SaveRequirementTool(executor as never).handle(input as Record<string, unknown>);

        expect(result.isError).toBeUndefined();
        expect(executor.execute).toHaveBeenCalledOnce();
    });

    // 放开业务线不等于放开一切：对用户必填的字段仍须拦住。
    it('still rejects omitted title (F17 only relaxed business ownership)', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        const args: Record<string, unknown> = { ...CREATE_ARGS };
        delete args.title;

        const result = await new SaveRequirementTool(executor as never).handle(args);

        expect(result.isError).toBe(true);
        expect(executor.execute).not.toHaveBeenCalled();
    });

    // T66（QC 2026-08-24 卡死）：members 省略/留空都必须放行到后端，由后端补成与手动创建
    // 一致的默认角色组。此前这两种情况在 schema 层就被拦下，模型只能反复猜结构，实测连续
    // 校验失败把整轮对话卡住十几分钟。
    it.each([
        ['omitted members', (() => { const args: Record<string, unknown> = { ...CREATE_ARGS }; delete args.members; return args; })()],
        ['empty members', { ...CREATE_ARGS, members: [] }],
    ])('passes %s through to the backend (server fills defaults)', async (_name, input) => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };

        const result = await new SaveRequirementTool(executor as never).handle(input as Record<string, unknown>);

        expect(result.isError).toBeUndefined();
        expect(executor.execute).toHaveBeenCalledOnce();
    });

    it.each([
        ['unsupported member_type', {
            ...CREATE_ARGS,
            members: [{ role_key: 'PM', member_type: 'CUSTOM', users: ['user-1'] }],
        }],
        ['empty business_ids', { ...CREATE_ARGS, business_ids: [] }],
    ])('rejects %s before calling backend', async (_name, input) => {
        const executor = { execute: vi.fn() };

        const result = await new SaveRequirementTool(executor as never).handle(input as Record<string, unknown>);

        expect(result.isError).toBe(true);
        expect(executor.execute).not.toHaveBeenCalled();
    });

    it.each([
        ['status', { ...CREATE_ARGS, status: 'terminated' }],
        ['member_changes', { ...CREATE_ARGS, member_changes: [{ operation: 'add', role_key: 'DEV' }] }],
        ['expected_version', { ...CREATE_ARGS, expected_version: '2026-07-28T01:02:03Z' }],
    ])('rejects update-only %s on the create branch', async (_name, input) => {
        const executor = { execute: vi.fn() };

        const result = await new SaveRequirementTool(executor as never).handle(input as Record<string, unknown>);

        expect(result.isError).toBe(true);
        expect(executor.execute).not.toHaveBeenCalled();
    });

    // ---- update branch (id provided) ----

    it('updates via legacy wire name, repacked patch and PATCH when id is provided', async () => {
        const toolResult = { content: [{ type: 'text' as const, text: '{"ok":true}' }] };
        const executor = { execute: vi.fn().mockResolvedValue(toolResult) };

        const result = await new SaveRequirementTool(executor as never).handle({
            id: 'req/1',
            title: 'New title',
            priority: 'P1',
        });

        expect(executor.execute).toHaveBeenCalledWith(expect.objectContaining({
            tool: 'codrive.requirement.update',
            target: { type: 'requirement', id: 'req/1' },
            arguments: { requirement_id: 'req/1', patch: { title: 'New title', priority: 'P1' } },
            method: 'PATCH',
            path: '/api/agent/requirements/req%2F1',
        }));
        expect(result).toBe(toolResult);
    });

    it('keeps expected_version as a sibling of patch, not inside it', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };

        await new SaveRequirementTool(executor as never).handle({
            id: 'req-1',
            expected_version: '2026-07-28T01:02:03Z',
            title: 'New title',
        });

        expect(executor.execute).toHaveBeenCalledWith(
            expect.objectContaining({
                arguments: {
                    requirement_id: 'req-1',
                    expected_version: '2026-07-28T01:02:03Z',
                    patch: { title: 'New title' },
                },
            }),
        );
    });

    it('supports a status-only lifecycle transition', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };

        const result = await new SaveRequirementTool(executor as never)
            .handle({ id: 'req-1', status: 'terminated' });

        expect(result.isError).toBeUndefined();
        expect(executor.execute).toHaveBeenCalledWith(
            expect.objectContaining({ arguments: { requirement_id: 'req-1', patch: { status: 'terminated' } } }),
        );
    });

    it('keeps status exclusive: rejects combining it with other patch fields', async () => {
        const executor = { execute: vi.fn() };

        const result = await new SaveRequirementTool(executor as never)
            .handle({ id: 'req-1', status: 'terminated', title: 'New title' });

        expect(result.isError).toBe(true);
        expect(executor.execute).not.toHaveBeenCalled();
    });

    it('supports incremental member_changes on update', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };

        const result = await new SaveRequirementTool(executor as never).handle({
            id: 'req-1',
            member_changes: [{ operation: 'add', role_key: 'DEV', use_current_user: true }],
        });

        expect(result.isError).toBeUndefined();
        expect(executor.execute).toHaveBeenCalledWith(
            expect.objectContaining({
                arguments: expect.objectContaining({
                    patch: { member_changes: [{ operation: 'add', role_key: 'DEV', use_current_user: true }] },
                }),
            }),
        );
    });

    it.each([
        ['project_id', { id: 'req-1', project_id: 'project-1' }],
        ['template_id', { id: 'req-1', template_id: 'template-1' }],
        ['members', { id: 'req-1', members: [{ role_key: 'PM', member_type: 'PARTICIPANT', users: [] }] }],
    ])('rejects create-only %s on the update branch', async (_name, input) => {
        const executor = { execute: vi.fn() };

        const result = await new SaveRequirementTool(executor as never).handle(input as Record<string, unknown>);

        expect(result.isError).toBe(true);
        expect(executor.execute).not.toHaveBeenCalled();
    });

    it('allows clearing owner_user_id and expected_go_live with an empty string on update', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };

        const result = await new SaveRequirementTool(executor as never)
            .handle({ id: 'req-1', owner_user_id: '', expected_go_live: '' });

        expect(result.isError).toBeUndefined();
        expect(executor.execute).toHaveBeenCalledWith(
            expect.objectContaining({
                arguments: { requirement_id: 'req-1', patch: { owner_user_id: '', expected_go_live: '' } },
            }),
        );
    });

    // ---- shared ----

    it('rejects camelCase and identity-spoofing fields on both branches', async () => {
        const executor = { execute: vi.fn() };
        const tool = new SaveRequirementTool(executor as never);

        const camel = await tool.handle({ ...CREATE_ARGS, projectId: 'project-1' });
        const spoofed = await tool.handle({ ...CREATE_ARGS, created_by: 'forged-user' });
        const unknownOnUpdate = await tool.handle({ id: 'req-1', not_a_field: 1 });

        expect(camel.isError).toBe(true);
        expect(spoofed.isError).toBe(true);
        expect(unknownOnUpdate.isError).toBe(true);
        expect(executor.execute).not.toHaveBeenCalled();
    });

    // T55.1：allowed_keys 全量补齐——报错自带当层合法键，模型不用瞎猜重试。
    // 更新分支的 legacyPatchSchema 是 status/字段两个 union 分支，帮助函数取不到 union 的
    // shape，那里的 unrecognized_keys 报错暂时没有 allowed_keys（预置行为，不是本次改动引入的）。
    it('reports allowed_keys for the merged schema and the create branch', async () => {
        const executor = { execute: vi.fn() };
        const tool = new SaveRequirementTool(executor as never);

        const outer = await tool.handle({ ...CREATE_ARGS, created_by: 'forged-user' });
        const createBranch = await tool.handle({ ...CREATE_ARGS, status: 'terminated' });

        type Envelope = { error: { details: Array<{ code: string; allowed_keys?: string[] }> } };
        const findIssue = (result: typeof outer) => (result.structuredContent as Envelope).error.details
            .find((item) => item.code === 'unrecognized_keys');

        expect(findIssue(outer)?.allowed_keys).toEqual(expect.arrayContaining(['id', 'title', 'members', 'status']));
        expect(findIssue(createBranch)?.allowed_keys).toEqual(
            expect.arrayContaining(['project_id', 'title', 'members']),
        );
        expect(findIssue(createBranch)?.allowed_keys).not.toContain('status');
    });

    // T59：Layer 2 真实对话实测复现——用户说"打回去/不通过"（本质是想驳回一个节点/闸口）时，
    // 模型会绕过"没有驳回能力"这件事，直接改用 status=terminated 把整条需求终止掉。
    // 补一条守卫测试防止以后改描述时把这句反向护栏删掉。
    it('warns in its status field description that terminated must not substitute for a gate/node reject', () => {
        const tool = new SaveRequirementTool({ execute: vi.fn() } as never);
        const statusField = (tool.inputSchema as { status: { description?: string } }).status;

        expect(statusField.description).toContain('NOT a substitute');
        expect(statusField.description).toContain('reject');
    });
});

// 2026-09-04 work_item 事故同款加固：description 补"绝不当备注" + 确认卡服务端逐字段下发。
describe('SaveRequirementTool description misuse guard + server confirm summary', () => {
    const tool = new SaveRequirementTool({ execute: vi.fn() } as never);
    const schema = tool.inputSchema as Record<string, { description?: string } | undefined>;
    const describeText = schema.requirement_info?.description ?? '';

    // 2026-09-07：模型可见字段改名 requirement_info（理由见 input-schema.ts），wire 层仍是 description。
    it('exposes requirement_info instead of description and says it is the body, not a note', () => {
        expect(schema.description).toBeUndefined();
        expect(describeText).toMatch(/Requirement description body/i);
        expect(describeText).toContain('Not a note, reason or summary of the current call');
    });

    it('maps requirement_info to wire description and rejects the old key', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        const t = new SaveRequirementTool(executor as never);
        await t.handle(CREATE_ARGS);
        const create = executor.execute.mock.calls[0][0] as { arguments: Record<string, unknown> };
        expect(create.arguments.description).toBe('Description');
        expect(create.arguments).not.toHaveProperty('requirement_info');

        const rejected = await t.handle({ id: 'req-1', description: '用户已确认' });
        // 不断言 hint：见 save-work-item.tool.spec.ts 同名注释——这条路径走不到 fromValidationError。
        type Envelope = { error: { details: Array<{ code: string; allowed_keys?: string[] }> } };
        const issue = (rejected.structuredContent as Envelope).error.details.find((d) => d.code === 'unrecognized_keys');
        expect(rejected.isError).toBe(true);
        expect(issue?.allowed_keys).toContain('requirement_info');
    });

    it('reports an invalid create body under requirement_info, never under the wire name description', async () => {
        const executor = { execute: vi.fn() };
        const input: Record<string, unknown> = { ...CREATE_ARGS };
        input.requirement_info = 42;
        const result = await new SaveRequirementTool(executor as never).handle(input);
        type Envelope = { error: { details: Array<{ path: unknown[] }> } };
        const paths = (result.structuredContent as Envelope).error.details.map((d) => d.path.join('.'));
        expect(paths).toContain('requirement_info');
        expect(paths).not.toContain('description');
    });

    it('sends a server-built summary on update; empty owner shows as 清空', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        await new SaveRequirementTool(executor as never).handle({ id: 'req-1', owner_user_id: '', expected_go_live: '2026-09-30' });
        const call = executor.execute.mock.calls[0][0] as { confirmSummary: { action: string; fields: Array<{ label: string; value: string }> } };
        expect(call.confirmSummary).toEqual({
            action: '更新需求',
            fields: [
                { label: '需求', value: 'req-1' },
                { label: '负责人', value: '清空' },
                { label: '预计上线', value: '2026-09-30' },
            ],
        });
    });

    it('sends a server-built summary on a status-only update and on create', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        const t = new SaveRequirementTool(executor as never);
        await t.handle({ id: 'req-1', status: 'terminated' });
        await t.handle(CREATE_ARGS);
        const [statusCall, createCall] = executor.execute.mock.calls.map((c) => c[0] as { confirmSummary: { action: string; fields: Array<{ label: string; value: string }> } });
        expect(statusCall.confirmSummary.fields).toEqual([{ label: '需求', value: 'req-1' }, { label: '状态', value: 'terminated' }]);
        expect(createCall.confirmSummary.action).toBe('新建需求');
        expect(createCall.confirmSummary.fields.map((f) => f.label)).toEqual(expect.arrayContaining(['标题', '描述']));
    });
});

// ---- 标签增量（2026-09-21 补齐的能力缺口）----
//
// 后端 PUT /api/requirements/:id/tags 从 2026-09-03 就有，MCP 侧一直没暴露，
// 于是 Abee 面对「给这几条需求打上 SP26」只能回答"这个能力不存在"。
//
// 入参刻意是**增量**而非完整列表：需求上还有平台自动打的协作标签，
// 做成整体替换的话模型没回传就等于删掉（= node.assign 那个坑）。
describe('SaveRequirementTool 标签增量', () => {
    const UPDATE_BASE = { id: 'REQ-4174' };

    it('tag_changes 原样进 patch，走 PATCH 到需求更新端点', async () => {
        const toolResult = { content: [{ type: 'text' as const, text: '{"ok":true}' }] };
        const executor = { execute: vi.fn().mockResolvedValue(toolResult) };

        await new SaveRequirementTool(executor as never).handle({
            ...UPDATE_BASE,
            tag_changes: [
                { operation: 'add', name: 'SP26' },
                { operation: 'remove', name: '待排期' },
            ],
        });

        const call = executor.execute.mock.calls[0][0];
        expect(call.method).toBe('PATCH');
        expect(call.arguments.patch.tag_changes).toEqual([
            { operation: 'add', name: 'SP26' },
            { operation: 'remove', name: '待排期' },
        ]);
    });

    it('只传 tag_changes 也是一次合法更新——不必搭别的字段', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };

        await new SaveRequirementTool(executor as never).handle({
            ...UPDATE_BASE,
            tag_changes: [{ operation: 'add', name: 'SP26' }],
        });

        const patch = executor.execute.mock.calls[0][0].arguments.patch;
        expect(Object.keys(patch)).toEqual(['tag_changes']);
    });

    /**
     * 2026-09-21 test 实测：名字不存在时服务端**新建 CUSTOM 标签**（复用人工接口 PutRequirementTags，
     * 与页面"按 Enter 新建"同一规则）。此前这里钉的是相反的措辞（"does not create tags"），
     * 把一个假规则锁进了测试——模型照着会拒掉合法的"打个新标签"，又不知道拼错会静默造新标签。
     */
    it('describe 必须说清「是增量不是替换」「名字要按 enum.list 原样写」「不存在会新建 CUSTOM」', () => {
        const { description } = new SaveRequirementTool({ execute: vi.fn() } as never);
        const schema = new SaveRequirementTool({ execute: vi.fn() } as never).inputSchema as Record<string, { description?: string }>;
        const tagDesc = String(schema.tag_changes?.description ?? description);

        expect(tagDesc).toContain('delta, not a replacement');
        expect(tagDesc).toContain('codrive.enum.list');
        // 真实行为：匹配不到就新建 CUSTOM——模型必须知道"拼错 = 造新标签"
        expect(tagDesc).toContain('creates a new CUSTOM tag');
        expect(tagDesc).toContain('at most 10 CUSTOM tags');
        // 旧的假规则不能再回来
        expect(tagDesc).not.toContain('does not create tags');
        expect(tagDesc).not.toContain('must already exist');
    });
});


 describe('requirement summary hotfix', () => {
    it.each(['日报进展摘要', ''])('forwards summary update %j with a readable confirmation', async (summary) => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        const result = await new SaveRequirementTool(executor as never).handle({ id: 'req-1', summary });
        expect(result.isError).toBeUndefined();
        expect(executor.execute).toHaveBeenCalledWith(expect.objectContaining({
            arguments: { requirement_id: 'req-1', patch: { summary } },
            confirmSummary: expect.objectContaining({ fields: expect.arrayContaining([expect.objectContaining({ label: '摘要', value: summary || '清空' })]) }),
        }));
    });
    it('rejects summary combined with lifecycle status', async () => {
        const executor = { execute: vi.fn() };
        const result = await new SaveRequirementTool(executor as never).handle({ id: 'req-1', summary: '进展', status: 'terminated' });
        expect(result.isError).toBe(true);
        expect(executor.execute).not.toHaveBeenCalled();
    });
});

it('keeps explicitly empty related requirements in an update',async()=>{
 const execute=vi.fn().mockResolvedValue({});
 await new SaveRequirementTool({execute} as never).handle({id:'REQ-123',related_requirement_ids:[]});
 expect(execute).toHaveBeenCalledWith(expect.objectContaining({arguments:expect.objectContaining({patch:{related_requirement_ids:[]}})}));
});

describe('已有需求的流程操作', () => {
    const id = '11111111-1111-4111-8111-111111111111';
    const requirement = { id, requirement_no: 'REQ-7', title: '验收样本', version: 'v1' };
    const args = { operation: 'switch_type', id: 'REQ-7', target_type: 'QUICK_OPT' };
    const plan = { currentType: 'PRODUCT', targetType: 'QUICK_OPT', noop: false, sourceVersion: 'v1', planVersion: 'plan1',
        fromTemplate: { id, name: '常规需求' }, toTemplate: { id, name: '快速优化' },
        nodes: [], tasks: { archived: [{ title: '设计稿', nodeTitle: '需求设计' }], restored: [], created: [] }, warnings: [] };
    it('把卡片、确认目标和执行参数绑定到同一个原生预览', async () => {
        const api = { request: vi.fn().mockResolvedValueOnce({ requirement }).mockResolvedValueOnce(plan) };
        const executor = { execute: vi.fn() };
        await new SaveRequirementTool(executor as never, api as never).handle(args);
        const wire = executor.execute.mock.calls[0]?.[0];
        expect(wire.target.id).toBe(id);
        expect(wire.arguments).toEqual({ requirement_id: id, target_type: 'QUICK_OPT', source_version:'v1', plan_version:'plan1' });
        expect(JSON.stringify(wire.confirmSummary)).toContain('设计稿');
        expect(JSON.stringify(wire.confirmSummary)).toContain('快速优化');
    });
    it('拒绝把删除混入更新、过期版本和目标不符的读取结果', async () => {
        const api = { request: vi.fn().mockResolvedValueOnce({requirement}).mockResolvedValueOnce({requirement: {...requirement, requirement_no:'REQ-8'}}) };
        const executor = { execute: vi.fn() };
        const tool = new SaveRequirementTool(executor as never, api as never);
        await tool.handle({id:'REQ-7',operation:'delete',title:'修改标题'});
        await tool.handle({id:'REQ-7',operation:'delete',expected_version:'old'});
        await tool.handle({id:'REQ-7',operation:'delete'});
        expect(executor.execute).not.toHaveBeenCalled();
        expect(api.request).toHaveBeenCalledTimes(2);
    });
});
