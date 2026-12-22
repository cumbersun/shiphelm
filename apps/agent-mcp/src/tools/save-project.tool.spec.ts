import { describe, expect, it, vi } from 'vitest';
import { AGENT_MCP_TOOL_NAMES } from './tool-catalog';
import { SaveProjectTool } from './save-project.tool';

const CREATE_ARGS = {
    name: 'Project',
    space_id: 'space-1',
    lead_business_id: 'business-1',
    background: 'Background',
    include_scope: 'In scope',
    business_goal: 'Goal',
    project_type: 'BUSINESS',
    project_level: 'S',
};

describe('SaveProjectTool', () => {
    it('registers under the merged tool name', () => {
        expect(AGENT_MCP_TOOL_NAMES).toContain('codrive.project.save');
    });

    // ---- create branch (id omitted) ----

    it('creates via legacy wire name, flat arguments and POST when id is omitted', async () => {
        const toolResult = { content: [{ type: 'text' as const, text: '{"ok":true}' }] };
        const executor = { execute: vi.fn().mockResolvedValue(toolResult) };

        const result = await new SaveProjectTool(executor as never).handle(CREATE_ARGS);

        expect(executor.execute).toHaveBeenCalledWith(expect.objectContaining({
            tool: 'codrive.project.create',
            target: { type: 'space', id: 'space-1' },
            arguments: CREATE_ARGS,
            method: 'POST',
            path: '/api/agent/projects',
        }));
        expect(result).toBe(toolResult);
    });

    it.each([
        ['name', 'name'],
        ['space_id', 'space_id'],
        ['background', 'background'],
        ['include_scope', 'include_scope'],
        ['business_goal', 'business_goal'],
        ['project_type', 'project_type'],
    ])('still enforces create-required %s', async (_name, field) => {
        const executor = { execute: vi.fn() };
        const input: Record<string, unknown> = { ...CREATE_ARGS };
        delete input[field];

        const result = await new SaveProjectTool(executor as never).handle(input);

        expect(result.isError).toBe(true);
        expect(executor.execute).not.toHaveBeenCalled();
    });

    it('allows omitting lead_business_id when creating', async () => {
        const toolResult = { content: [{ type: 'text' as const, text: '{"ok":true}' }] };
        const executor = { execute: vi.fn().mockResolvedValue(toolResult) };
        const { lead_business_id: _omit, ...withoutLead } = CREATE_ARGS;

        const result = await new SaveProjectTool(executor as never).handle(withoutLead);

        expect(result.isError).not.toBe(true);
        expect(executor.execute).toHaveBeenCalledWith(expect.objectContaining({
            tool: 'codrive.project.create',
            arguments: withoutLead,
        }));
    });

    it.each([
        ['blank background', { ...CREATE_ARGS, background: '   ' }],
        ['blank include_scope', { ...CREATE_ARGS, include_scope: '' }],
        ['blank business_goal', { ...CREATE_ARGS, business_goal: '  ' }],
    ])('still rejects %s on create', async (_name, input) => {
        const executor = { execute: vi.fn() };

        const result = await new SaveProjectTool(executor as never).handle(input as Record<string, unknown>);

        expect(result.isError).toBe(true);
        expect(executor.execute).not.toHaveBeenCalled();
    });

    it.each([
        ['status', { ...CREATE_ARGS, status: 'in_progress' }],
        ['project_closed', { ...CREATE_ARGS, project_closed: true }],
        ['member_changes', {
            ...CREATE_ARGS,
            member_changes: [{ operation: 'add', role_key: 'PM', member_type: 'OWNER' }],
        }],
        ['fiscal_quarter', { ...CREATE_ARGS, fiscal_quarter: 'Q3' }],
        ['benefit_achievement', { ...CREATE_ARGS, benefit_achievement: 'done' }],
    ])('rejects update-only %s on the create branch', async (_name, input) => {
        const executor = { execute: vi.fn() };

        const result = await new SaveProjectTool(executor as never).handle(input as Record<string, unknown>);

        expect(result.isError).toBe(true);
        expect(executor.execute).not.toHaveBeenCalled();
    });

    it('accepts create-side members role groups', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };

        const result = await new SaveProjectTool(executor as never).handle({
            ...CREATE_ARGS,
            members: [{ role_key: 'PM', member_type: 'OWNER', users: ['user-1'] }],
        });

        expect(result.isError).toBeUndefined();
        expect(executor.execute).toHaveBeenCalledOnce();
    });

    // ---- update branch (id provided) ----

    it('updates via legacy wire name, repacked patch and PATCH when id is provided', async () => {
        const toolResult = { content: [{ type: 'text' as const, text: '{"ok":true}' }] };
        const executor = { execute: vi.fn().mockResolvedValue(toolResult) };

        const result = await new SaveProjectTool(executor as never).handle({
            id: 'project/1',
            project_level: 'S',
            project_type: 'BUSINESS',
            project_source: 'PRODUCT',
            status: 'in_progress',
            business_id: '',
            member_changes: [{
                operation: 'replace',
                role_key: 'PM',
                member_type: 'OWNER',
                user_ids: ['user-1'],
            }],
        });

        expect(executor.execute).toHaveBeenCalledWith(expect.objectContaining({
            tool: 'codrive.project.update',
            target: { type: 'project', id: 'project/1' },
            arguments: {
                project_id: 'project/1',
                patch: {
                    project_level: 'S',
                    project_type: 'BUSINESS',
                    project_source: 'PRODUCT',
                    status: 'in_progress',
                    business_id: '',
                    member_changes: [{
                        operation: 'replace',
                        role_key: 'PM',
                        member_type: 'OWNER',
                        user_ids: ['user-1'],
                    }],
                },
            },
            method: 'PATCH',
            path: '/api/agent/projects/project%2F1',
        }));
        expect(result).toBe(toolResult);
    });

    it('still rejects unsupported project enum values on update', async () => {
        const executor = { execute: vi.fn() };

        const result = await new SaveProjectTool(executor as never).handle({
            id: 'project-1',
            status: 'TODO',
        });

        expect(result.isError).toBe(true);
        expect(executor.execute).not.toHaveBeenCalled();
    });

    it.each([
        ['invalid project_type', { id: 'project-1', project_type: '业务立项项目' }],
        ['invalid priority', { id: 'project-1', priority: 'P4' }],
        ['non-boolean project_closed', { id: 'project-1', project_closed: 'yes' }],
    ])('still rejects %s on update', async (_name, input) => {
        const executor = { execute: vi.fn() };

        const result = await new SaveProjectTool(executor as never).handle(input as Record<string, unknown>);

        expect(result.isError).toBe(true);
        expect(executor.execute).not.toHaveBeenCalled();
    });

    it('rejects create-only members on the update branch', async () => {
        const executor = { execute: vi.fn() };

        const result = await new SaveProjectTool(executor as never).handle({
            id: 'project-1',
            members: [{ role_key: 'PM', member_type: 'OWNER', users: ['user-1'] }],
        });

        expect(result.isError).toBe(true);
        expect(executor.execute).not.toHaveBeenCalled();
    });

    it.each([
        ['empty patch', { id: 'project-1' }],
        ['empty member_changes', { id: 'project-1', member_changes: [] }],
        ['member_changes without user_ids', {
            id: 'project-1',
            member_changes: [{ operation: 'add', role_key: 'DEV', member_type: 'PARTICIPANT' }],
        }],
    ])('still delegates backend-owned %s validation', async (_name, input) => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };

        const result = await new SaveProjectTool(executor as never).handle(input as Record<string, unknown>);

        expect(result.isError).toBeUndefined();
        expect(executor.execute).toHaveBeenCalledOnce();
    });

    it('passes project field size validation through to the Go backend', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };

        await new SaveProjectTool(executor as never).handle({
            id: 'project-1',
            name: 'P'.repeat(129),
            fiscal_quarter: 'Q'.repeat(9),
            benefit_achievement: 'B'.repeat(10001),
            owner_user_ids: Array.from({ length: 51 }, (_, index) => `user-${index}`),
        });

        expect(executor.execute).toHaveBeenCalledOnce();
    });

    // ---- shared ----

    it('rejects identity-spoofing and unknown fields on both branches', async () => {
        const executor = { execute: vi.fn() };
        const tool = new SaveProjectTool(executor as never);

        const spoofed = await tool.handle({ ...CREATE_ARGS, creator_id: 'forged' });
        const unknownOnUpdate = await tool.handle({ id: 'project-1', creator_id: 'forged' });

        expect(spoofed.isError).toBe(true);
        expect(unknownOnUpdate.isError).toBe(true);
        expect(executor.execute).not.toHaveBeenCalled();
    });

    // T55.1：allowed_keys 全量补齐——报错自带当层合法键，模型不用瞎猜重试。
    it('reports allowed_keys for the merged schema and for each legacy branch', async () => {
        const executor = { execute: vi.fn() };
        const tool = new SaveProjectTool(executor as never);

        const outer = await tool.handle({ ...CREATE_ARGS, creator_id: 'forged' });
        const createBranch = await tool.handle({ ...CREATE_ARGS, status: 'planning' });
        const updateBranch = await tool.handle({ id: 'project-1', members: [] });

        type Envelope = { error: { details: Array<{ code: string; allowed_keys?: string[] }> } };
        const findIssue = (result: typeof outer) => (result.structuredContent as Envelope).error.details
            .find((item) => item.code === 'unrecognized_keys');

        expect(findIssue(outer)?.allowed_keys).toEqual(expect.arrayContaining(['id', 'name', 'members', 'status']));
        expect(findIssue(createBranch)?.allowed_keys).toEqual(
            expect.arrayContaining(['name', 'space_id', 'lead_business_id', 'members']),
        );
        expect(findIssue(createBranch)?.allowed_keys).not.toContain('status');
        expect(findIssue(updateBranch)?.allowed_keys).toEqual(
            expect.arrayContaining(['name', 'status', 'member_changes']),
        );
        expect(findIssue(updateBranch)?.allowed_keys).not.toContain('members');
    });
});

// 2026-09-04 work_item 事故同款加固：description 补 describe + 确认卡服务端逐字段下发。
describe('SaveProjectTool description misuse guard + server confirm summary', () => {
    const tool = new SaveProjectTool({ execute: vi.fn() } as never);
    const schema = tool.inputSchema as Record<string, { description?: string } | undefined>;
    const describeText = schema.project_info?.description ?? '';

    // 2026-09-07：模型可见字段改名 project_info（理由见 input-schema.ts），wire 层仍是 description。
    it('exposes project_info instead of description and says it is the body, not a note', () => {
        expect(schema.description).toBeUndefined();
        expect(describeText).toMatch(/description body/i);
        expect(describeText).toContain('Not a note, reason or summary of the current call');
    });

    it('rejects the old description key and reports project_info in allowed_keys', async () => {
        const executor = { execute: vi.fn() };
        const result = await new SaveProjectTool(executor as never).handle({ id: 'project-1', description: '用户已确认' });
        // 不断言 hint：见 save-work-item.tool.spec.ts 同名注释——这条路径走不到 fromValidationError。
        type Envelope = { error: { details: Array<{ code: string; allowed_keys?: string[] }> } };
        const issue = (result.structuredContent as Envelope).error.details.find((d) => d.code === 'unrecognized_keys');
        expect(result.isError).toBe(true);
        expect(issue?.allowed_keys).toContain('project_info');
        expect(executor.execute).not.toHaveBeenCalled();
    });

    it('sends a server-built summary on update that exposes a misused description and labels every field', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        await new SaveProjectTool(executor as never).handle({
            id: 'project-1',
            project_info: '用户已确认，将项目等级改为 S',
            project_level: 'S',
            owner_user_ids: ['u1', 'u2'],
            project_closed: false,
        });
        const call = executor.execute.mock.calls[0][0] as { confirmSummary: { action: string; fields: Array<{ label: string; value: string }> } };
        expect(call.confirmSummary.action).toBe('更新项目');
        expect((call as unknown as { arguments: { patch: Record<string, unknown> } }).arguments.patch.description)
            .toBe('用户已确认，将项目等级改为 S');
        expect(call.confirmSummary.fields).toEqual([
            { label: '项目', value: 'project-1' },
            { label: '项目描述', value: '用户已确认，将项目等级改为 S' },
            { label: '项目等级', value: 'S' },
            { label: '已关闭', value: '否' },
            { label: '负责人', value: 'u1、u2' },
        ]);
    });

    it('sends a server-built summary on create', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        await new SaveProjectTool(executor as never).handle(CREATE_ARGS);
        const call = executor.execute.mock.calls[0][0] as { confirmSummary: { action: string; fields: Array<{ label: string; value: string }> } };
        expect(call.confirmSummary.action).toBe('新建项目');
        expect(call.confirmSummary.fields.map((f) => f.label)).toEqual(expect.arrayContaining(['项目名称', '所属空间', '业务目标']));
    });

    /**
     * 2026-09-21 的 MCP 审查：需求能打标签、Bug 与项目不能，两轮都被当成"同资源族已覆盖"
     * 跳过，直到用户撞上。这组钉住 项目侧真的把增量传到了 wire patch，
     * 而不是只在 schema 里摆一个字段。
     */
    it('把 tag_changes 原样传进 wire patch', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };

        const result = await new SaveProjectTool(executor as never).handle({
            id: 'proj-1',
            tag_changes: [{ operation: 'add', name: '宣发' }],
        });

        expect(result.isError).toBeUndefined();
        expect(executor.execute).toHaveBeenCalledWith(
            expect.objectContaining({
                arguments: expect.objectContaining({
                    patch: expect.objectContaining({
                        tag_changes: [{ operation: 'add', name: '宣发' }],
                    }),
                }),
            }),
        );
    });

    /** 确认卡要让用户看见这次动了标签——看不见就等于没有确认。 */
    it('确认卡里标签变更看得见', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };

        await new SaveProjectTool(executor as never).handle({
            id: 'proj-1',
            tag_changes: [{ operation: 'add', name: '宣发' }],
        });

        const call = executor.execute.mock.calls[0][0] as { confirmSummary?: unknown };
        expect(JSON.stringify(call.confirmSummary)).toContain('标签变更');
    });

    /** describe 必须说清真实行为：不存在的名字会**新建** CUSTOM 标签，且每条最多 10 个。 */
    it('tag_changes 的说明写的是真实行为', () => {
        const schema = new SaveProjectTool({ execute: vi.fn() } as never)
            .inputSchema as Record<string, { description?: string }>;
        const desc = String(schema.tag_changes?.description ?? '');

        expect(desc).toContain('delta, not a replacement');
        expect(desc).toContain('creates a new CUSTOM tag');
        expect(desc).toContain('at most 10 CUSTOM tags');
        expect(desc).toContain('codrive.enum.list');
        expect(desc).not.toContain('does not create tags');
    });

});

describe('project level contract', () => {
    it('allows create without priority or level, using the platform default', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        const { project_level, ...args } = CREATE_ARGS;
        const result = await new SaveProjectTool(executor as never).handle(args);
        expect(result.isError).toBeUndefined();
        expect(executor.execute).toHaveBeenCalledWith(expect.objectContaining({ arguments: args }));
    });
    it.each(['S', 'A', 'B', 'C'])('accepts project level %s on update', async (project_level) => {
        const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
        await new SaveProjectTool(executor as never).handle({ id: 'project-1', project_level });
        expect(executor.execute).toHaveBeenCalledWith(expect.objectContaining({
            arguments: { project_id: 'project-1', patch: { project_level } },
            confirmSummary: expect.objectContaining({ fields: expect.arrayContaining([{ label: '项目等级', value: project_level }]) }),
        }));
    });
    it.each(['P0', 'Z', ''])('rejects invalid project level %s before writing', async (project_level) => {
        const executor = { execute: vi.fn() };
        const result = await new SaveProjectTool(executor as never).handle({ id: 'project-1', project_level });
        expect(result.isError).toBe(true);
        expect(executor.execute).not.toHaveBeenCalled();
    });
    it('does not expose or accept obsolete project priority', async () => {
        const executor = { execute: vi.fn() };
        const tool = new SaveProjectTool(executor as never);
        expect(tool.inputSchema).not.toHaveProperty('priority');
        expect(tool.inputSchema).toHaveProperty('project_level');
        const result = await tool.handle({ id: 'project-1', priority: 'P0' });
        expect(result.isError).toBe(true);
        expect(executor.execute).not.toHaveBeenCalled();
    });
});


describe('SaveProjectTool project number confirmation', () => {
    it.each(['PRJ-0944', 'prj-0944', 'PRJ-944', '944', '0944', '879c6f84-515a-4ae1-989d-eb4c765382b3'])(
        'shows the resolved name and preserves %s in the write', async (ref) => {
            const executor = { execute: vi.fn().mockResolvedValue({ content: [] }) };
            const request = vi.fn().mockResolvedValue({ resolution: 'resolved', candidates: [], entity: {
                entity_type: 'project', id: '879c6f84-515a-4ae1-989d-eb4c765382b3',
                display_name: '项目等级验证', secondary_text: 'PRJ-0944',
            } });
            await new SaveProjectTool(executor as never, { request } as never).handle({ id: ref, project_level: 'B' });
            expect(executor.execute).toHaveBeenCalledWith(expect.objectContaining({
                tool: 'codrive.project.update', target: { type: 'project', id: ref },
                method: 'PATCH', path: `/api/agent/projects/${encodeURIComponent(ref)}`,
                arguments: { project_id: ref, patch: { project_level: 'B' } },
                confirmSummary: { action: '更新项目', fields: [
                    { label: '项目', value: '项目等级验证' }, { label: '项目等级', value: 'B' },
                ] },
            }));
        },
    );
    it('does not reach the executor if the project number differs', async () => {
        const executor = { execute: vi.fn() };
        const request = vi.fn().mockResolvedValue({ resolution: 'resolved', candidates: [], entity: {
            entity_type: 'project', id: 'other-project', display_name: '别的项目', secondary_text: 'PRJ-0945',
        } });
        await expect(new SaveProjectTool(executor as never, { request } as never).handle({ id: '944', project_level: 'B' }))
            .rejects.toThrow('名称无法确认');
        expect(executor.execute).not.toHaveBeenCalled();
    });
});

describe('删除项目', () => {
    it('确认卡包含原生连带删除的知识库和成员关系数', async () => {
        const id='11111111-1111-4111-8111-111111111111';
        const executor={execute:vi.fn()};
        const api={request:vi.fn().mockResolvedValue({id,number:'PRJ-123',title:'独立样本',version:'a'.repeat(64),children:4,wiki_id:'wiki-id',wiki_name:'样本知识库'})};
        await new SaveProjectTool(executor as never,api as never).handle({id:'PRJ-123',operation:'delete'});
        const wire=executor.execute.mock.calls[0]?.[0];
        expect(wire.arguments).toEqual({id,expected_version:'a'.repeat(64),wiki_id:'wiki-id'});
        expect(JSON.stringify(wire.confirmSummary)).toContain('样本知识库');
        expect(wire.path).toBe('/api/agent/projects/'+id);
    });
});

describe('SaveProjectTool REQ-9603 创建权限', () => {
    it('说明里写明新建项目的身份门槛，并要求被拒后不重试、不绕行', () => {
        const tool = new SaveProjectTool({ execute: vi.fn() } as never);

        expect(tool.description).toContain('只有系统管理员和资源池角色为 PMO 的人可以创建');
        expect(tool.description).toContain('backend 会拒绝并给出原因');
        expect(tool.description).toContain('不要重试');
        expect(tool.description).toContain('更新已有项目不受这条限制');
    });
});
