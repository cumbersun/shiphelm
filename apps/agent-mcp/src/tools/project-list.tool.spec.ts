import { describe, expect, it, vi } from 'vitest';
import { ProjectListTool } from './project-list.tool';
import { projectListResult } from './read-result';

describe('ProjectListTool', () => {
    it('posts the exact allowlisted filters to the Agent project endpoint', async () => {
        const api = { request: vi.fn().mockResolvedValue({ total: 0, projects: [] }) };
        const tool = new ProjectListTool(api as never);

        const result = await tool.handle({
            view: 'participating',
            statuses: ['planning', 'in_progress'],
            project_levels: ['S', 'A'],
            name: ' 工作台 ',
            project_id: ' project-1 ',
            space_id: ' space-1 ',
            business_id: ' business-1 ',
        });

        expect(tool.name).toBe('codrive.project.list');
        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/projects:search', {
            view: 'participating',
            statuses: ['planning', 'in_progress'],
            project_levels: ['S', 'A'],
            name: ' 工作台 ',
            project_id: ' project-1 ',
            space_id: ' space-1 ',
            business_id: ' business-1 ',
        });
        expect(JSON.parse(result.content[0].text)).toMatchObject({
            ok: true, status: 'succeeded', result: { total: 0, projects: [] },
        });
    });

    it('allows an empty object for every visible project', async () => {
        const api = { request: vi.fn().mockResolvedValue({ total: 0, projects: [] }) };
        const tool = new ProjectListTool(api as never);

        await tool.handle({});

        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/projects:search', {});
    });

    it('preserves the initiating, lead, and collaboration business projections', async () => {
        const api = { request: vi.fn().mockResolvedValue({
            total: 1,
            projects: [{
                id: 'project-1', project_key: 'AI', project_code: 'PRJ-1',
                name: 'AI AI 机器人', status: 'planning', project_level: 'S', project_type: 'TECH',
                space: { id: 'space-1', name: '研发空间' },
                business: { id: 'business-ai', name: 'AI 业务线' },
                initiating_business: { id: 'business-ai', name: 'AI 业务线' },
                lead_business: { id: 'business-pay', name: '支付业务线' },
                collaboration_businesses: [{ id: 'business-data', name: '数据业务线' }],
                owner_user_id: null, planned_delivery_date: null,
                updated_at: '2026-08-04T00:00:00Z',
            }],
        }) };
        const tool = new ProjectListTool(api as never);

        const result = await tool.handle({ project_id: 'project-1' });

        const publicProject = JSON.parse(result.content[0].text).result.projects[0];
        expect(publicProject.project_level).toBe('S');
        expect(publicProject).not.toHaveProperty('priority');
        expect(publicProject).toMatchObject({
            initiating_business: { id: 'business-ai', name: 'AI 业务线' },
            lead_business: { id: 'business-pay', name: '支付业务线' },
            collaboration_businesses: [{ id: 'business-data', name: '数据业务线' }],
        });
        expect(projectListResult.parse({ total: 1, projects: [publicProject] }).projects[0])
            .toMatchObject({
                initiating_business: { id: 'business-ai', name: 'AI 业务线' },
                lead_business: { id: 'business-pay', name: '支付业务线' },
                collaboration_businesses: [{ id: 'business-data', name: '数据业务线' }],
            });
    });

    it('rejects unknown transport fields', async () => {
        const api = { request: vi.fn() };
        const tool = new ProjectListTool(api as never);
        for (const input of [{ page: 1 }, { page_size: 20 }, { limit: 100 }, { priorities: ['P0'] }, { project_levels: ['P0'] }]) {
            const response = await tool.handle(input);
            expect(JSON.parse(response.content[0].text)).toMatchObject({
                ok: false, error: { code: 'VALIDATION_FAILED' },
            });
        }
        expect(api.request).not.toHaveBeenCalled();
    });

    it('delegates project filter values and limits to the backend', async () => {
        const api = { request: vi.fn().mockResolvedValue({ total: 0, projects: [] }) };
        const tool = new ProjectListTool(api as never);
        const inputs = [
            { view: 'mine' },
            { statuses: [] },
            { statuses: ['blocked'] },
            { project_levels: [] },
            { name: ' ' },
            { name: '项'.repeat(201) },
            { project_id: 'p'.repeat(129) },
        ];

        for (const input of inputs) {
            const response = await tool.handle(input);
            expect(response.isError).toBeUndefined();
        }
        expect(api.request).toHaveBeenCalledTimes(inputs.length);
    });

    // 2026-09-02 test 实测：库里 697 个项目中有 3 个 space_id 为 NULL，后端当时
    // 无条件构造 {"id":""}，撞上 stableObjectRef 的 min(1)，整个响应被判非法、
    // 工具返回 INTERNAL_ERROR 彻底不可用——不是丢几条数据，是全挂。
    it('accepts a project that has no space instead of failing the whole list', async () => {
        const api = { request: vi.fn().mockResolvedValue({
            total: 2,
            projects: [projectRow(), { ...projectRow(), id: 'p-2', space: null }],
        }) };

        const response = await new ProjectListTool(api as never).handle({});

        expect(response.isError).toBeUndefined();
        const parsed = JSON.parse(response.content[0].text);
        expect(parsed.ok).toBe(true);
        expect(parsed.result.projects).toHaveLength(2);
        expect(parsed.result.projects[1].space).toBeNull();
    });

    // 空字符串仍要拒绝：那是后端没按约定给 null，属于契约破损，不该被静默接受。
    it('still rejects a blank space id', async () => {
        const api = { request: vi.fn().mockResolvedValue({
            total: 1,
            projects: [{ ...projectRow(), space: { id: '', name: '' } }],
        }) };

        const response = await new ProjectListTool(api as never).handle({});

        expect(response.isError).toBe(true);
    });
});

function projectRow() {
    return {
        id: 'p-1', project_key: 'PK', project_code: '', name: '项目',
        status: 'active', priority: 'P2', project_type: 'normal',
        space: { id: 'space-1', name: '空间' },
        business: null, owner_user_id: null,
        planned_delivery_date: null, updated_at: '2026-09-02T00:00:00Z',
    };
}


it('project list exposes level filters instead of priorities', () => {
    const tool = new ProjectListTool({ request: vi.fn() } as never);
    expect(tool.inputSchema).toHaveProperty('project_levels');
    expect(tool.inputSchema).not.toHaveProperty('priorities');
});

describe('ProjectListTool REQ-9603 筛选与返回字段', () => {
    it('把创建日期、健康度、关键词、排序原样透传给后端', async () => {
        const api = { request: vi.fn().mockResolvedValue({ total: 0, projects: [] }) };
        const tool = new ProjectListTool(api as never);

        await tool.handle({
            keyword: '安全', health_statuses: ['at_risk', 'off_track'],
            created_from: '2026-11-16', created_to: '2026-11-30', sort: 'created_at',
        });

        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/projects:search', {
            keyword: '安全', health_statuses: ['at_risk', 'off_track'],
            created_from: '2026-11-16', created_to: '2026-11-30', sort: 'created_at',
        });
    });

    it('sort 只认 updated_at / created_at，其余在到达后端之前就拒绝', async () => {
        const api = { request: vi.fn() };
        const response = await new ProjectListTool(api as never).handle({ sort: 'name' });

        expect(JSON.parse(response.content[0].text)).toMatchObject({ ok: false, error: { code: 'VALIDATION_FAILED' } });
        expect(api.request).not.toHaveBeenCalled();
    });

    it('新字段出现时保留，旧后端不返回时也不判契约失败（滚动发布）', () => {
        const base = {
            id: 'project-1', project_key: 'SEC', project_code: '', name: '安全加固',
            status: 'executing', project_type: 'governance',
            space: { id: 'space-1', name: '空间' }, business: null,
            owner_user_id: null, planned_delivery_date: null, updated_at: '2026-11-29T00:00:00Z',
        };
        const withNewFields = {
            ...base, created_at: '2026-11-20T03:00:00Z', health_status: 'at_risk',
            benefit_achievement: '', description: '覆盖登录链路的安全加固',
        };

        expect(projectListResult.parse({ total: 1, projects: [withNewFields] }).projects[0]).toMatchObject({
            created_at: '2026-11-20T03:00:00Z', health_status: 'at_risk', benefit_achievement: '',
            description: '覆盖登录链路的安全加固',
        });
        expect(projectListResult.safeParse({ total: 1, projects: [base] }).success).toBe(true);
    });

    it('说明里写清三类问法各自怎么筛，以及"存在风险"要两档都查', () => {
        const tool = new ProjectListTool({ request: vi.fn() } as never);
        const schema = tool.inputSchema as Record<string, { description?: string } | undefined>;

        expect(tool.description).toContain('created_from');
        expect(tool.description).toContain('health_statuses=["at_risk","off_track"]');
        expect(tool.description).toContain('keyword');
        expect(tool.description).toContain('codrive.project.get');
        expect(schema.health_statuses?.description).toContain('off_track=进展偏离');
        expect(schema.health_statuses?.description).toContain('两档都要');
        expect(schema.keyword?.description).toContain('不是语义检索');
        expect(schema.created_from?.description).toContain('北京时间');
    });
});

describe('ProjectListTool REQ-9603 查询范围', () => {
    it('space_scope 原样透传，返回里的实际范围带给模型', async () => {
        const api = { request: vi.fn().mockResolvedValue({ total: 0, projects: [], space_scope: 'space' }) };
        const tool = new ProjectListTool(api as never);

        const result = await tool.handle({ health_statuses: ['at_risk'], space_scope: 'current' });

        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/projects:search', {
            health_statuses: ['at_risk'], space_scope: 'current',
        });
        expect(JSON.parse(result.content[0].text).result.space_scope).toBe('space');
    });

    it('space_scope 只认 all / current', async () => {
        const api = { request: vi.fn() };
        const response = await new ProjectListTool(api as never).handle({ space_scope: 'mine' });

        expect(JSON.parse(response.content[0].text)).toMatchObject({ ok: false, error: { code: 'VALIDATION_FAILED' } });
        expect(api.request).not.toHaveBeenCalled();
    });

    it('旧后端不返回 space_scope 时仍是一次成功的读', () => {
        expect(projectListResult.safeParse({ total: 0, projects: [] }).success).toBe(true);
        expect(projectListResult.safeParse({ total: 0, projects: [], space_scope: 'all' }).success).toBe(true);
        expect(projectListResult.parse({ total: 0, projects: [], space_scope: 'all', scope_note: '已按全部空间返回' }).scope_note)
            .toBe('已按全部空间返回');
    });

    it('说明里写清默认跨空间、别顺手带当前空间 ID、回答要带空间名', () => {
        const tool = new ProjectListTool({ request: vi.fn() } as never);
        const schema = tool.inputSchema as Record<string, { description?: string } | undefined>;

        expect(tool.description).toContain('默认查用户有权限的全部空间');
        expect(tool.description).toContain('space.name');
        expect(schema.space_id?.description).toContain('不要传当前空间的 ID');
        expect(schema.space_id?.description).toContain('scope_note');
        expect(tool.description).toContain('scope_note');
        expect(schema.space_scope?.description).toContain('不能与 space_id 同时传');
    });
});
