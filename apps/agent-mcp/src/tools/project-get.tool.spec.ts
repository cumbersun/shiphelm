import { describe, expect, it, vi } from 'vitest';
import { ProjectGetTool } from './project-get.tool';

/**
 * 2026-09-21 MCP 周审查第三轮 P2：项目详情页上「关联项目」人看得到、Agent 读不到；
 * 项目标签同理（写侧本批刚补上 tag_changes，没有读侧就没法回读确认）。
 */
describe('ProjectGetTool', () => {
    const detail = {
        id: '11111111-1111-4111-8111-111111111111',
        project_key: 'K1', project_no: 'PRJ-0846', project_code: 'C1', name: '项目一',
        status: 'in_progress', project_level: 'S', project_type: 'normal',
        space: { id: 's1', name: '空间' }, business: null,
        owner_user_id: null, planned_delivery_date: null, updated_at: '2026-09-22T00:00:00Z',
        description: '正文', background: '背景', include_scope: '含', exclude_scope: '不含',
        business_goal: '目标', tags: [{ name: '宣发', code: 'promo', kind: 'SYSTEM' }],
    };

    it('不点名分段时不查关联项目——URL 里不带 include_sections', async () => {
        const agentApi = { request: vi.fn().mockResolvedValue(detail) };

        const result = await new ProjectGetTool(agentApi as never).handle({ project: 'PRJ-0846' });

        expect(result.isError).toBeUndefined();
        expect(agentApi.request).toHaveBeenCalledWith('GET', '/api/agent/projects/PRJ-0846');
    });

    it('点名 related_projects 时才带上分段', async () => {
        const agentApi = { request: vi.fn().mockResolvedValue({ ...detail, related_projects: [] }) };

        await new ProjectGetTool(agentApi as never).handle({
            project: 'PRJ-0846', include_sections: ['related_projects'],
        });

        expect(agentApi.request).toHaveBeenCalledWith(
            'GET', '/api/agent/projects/PRJ-0846?include_sections=related_projects',
        );
    });

    /**
     * 请求给编号、返回给 uuid 是常态。这里若硬比 id，一次正常读会被判成"不是我要的那个"
     * ——写侧同族缺陷已经犯过五次（见 write-result-contract 的 entityRefMatches）。
     */
    it('用编号请求、返回 uuid，不能被判成不匹配', async () => {
        const agentApi = { request: vi.fn().mockResolvedValue(detail) };

        const result = await new ProjectGetTool(agentApi as never).handle({ project: 'PRJ-0846' });

        expect(result.isError).toBeUndefined();
        expect(String(result.content?.[0]?.text)).toContain('项目一');
        expect(JSON.parse(result.content[0].text).result.project_level).toBe('S');
    });

    it('返回的是别的项目时要判错，不能当成本次结果', async () => {
        const agentApi = {
            request: vi.fn().mockResolvedValue({ ...detail, id: '22222222-2222-4222-8222-222222222222', project_no: 'PRJ-0999' }),
        };

        const result = await new ProjectGetTool(agentApi as never).handle({ project: 'PRJ-0846' });

        expect(result.isError).toBe(true);
    });

    it('不认识的分段直接拒绝，不静默忽略', async () => {
        const agentApi = { request: vi.fn() };

        const result = await new ProjectGetTool(agentApi as never).handle({
            project: 'PRJ-0846', include_sections: ['members'],
        });

        expect(result.isError).toBe(true);
        expect(agentApi.request).not.toHaveBeenCalled();
    });

    it('describe 要把"标签读这里、不是读 enum.list"说清楚', () => {
        const tool = new ProjectGetTool({ request: vi.fn() } as never);

        expect(tool.description).toContain('tags');
        expect(tool.description).toContain('codrive.enum.list');
        expect(tool.description).toContain('tag_changes');
    });
    it('paginates schedule and material sections and preserves typed metadata', async () => {
        const api = {request:vi.fn().mockResolvedValue({...detail, schedule:{items:[],limit:5,has_more:false,count_basis:'current'},materials:{items:[{id:'file',material_kind:'project_material',title:'材料',file_name:'a.pdf',content_type:'application/pdf',size_bytes:10}],limit:5,has_more:true,next_cursor:'next',count_basis:'typed',export:{method:'GET',path:'/download'}}})};
        const response=await new ProjectGetTool(api as never).handle({project:'PRJ-0846',include_sections:['schedule','materials'],section_limit:5,materials_cursor:'previous'});
        expect(api.request).toHaveBeenCalledWith('GET','/api/agent/projects/PRJ-0846?include_sections=schedule%2Cmaterials&section_limit=5&materials_cursor=previous');
        expect(JSON.parse(response.content[0].text).result.materials.items[0].material_kind).toBe('project_material');
    });

    // ---- REQ-9603：成员、最新进展、健康度、收益达成 ----

    it('成员、最新进展、健康度、收益达成原样带给模型', async () => {
        const enriched = {
            ...detail, created_at: '2026-11-20T03:00:00Z', health_status: 'at_risk',
            benefit_achievement: 'meet_expectation', positioning: '平台底座',
            members: [{
                role_key: 'PMO', role_name: '项目统筹', member_type: 'OWNER',
                users: [{ id: '22222222-2222-4222-8222-222222222222', name: '负责人甲' }],
            }],
            latest_progress: {
                source: 'progress_topic', content: '联调延期两天', health_status: 'at_risk',
                author_user_id: '22222222-2222-4222-8222-222222222222', author_name: '负责人甲',
                occurred_at: '2026-11-28T02:00:00Z',
            },
            latest_progress_status: 'ok',
        };
        const api = { request: vi.fn().mockResolvedValue(enriched) };

        const response = await new ProjectGetTool(api as never).handle({ project: 'PRJ-0846' });

        expect(response.isError).toBeUndefined();
        expect(JSON.parse(response.content[0].text).result).toMatchObject({
            health_status: 'at_risk', benefit_achievement: 'meet_expectation',
            members: [{ role_key: 'PMO', member_type: 'OWNER', users: [{ name: '负责人甲' }] }],
            latest_progress: { source: 'progress_topic', content: '联调延期两天', health_status: 'at_risk' },
            latest_progress_status: 'ok',
        });
    });

    it('没有进展时 latest_progress 是 null，靠 latest_progress_status 区分 none 与 unavailable', async () => {
        for (const status of ['none', 'unavailable']) {
            const api = { request: vi.fn().mockResolvedValue({ ...detail, members: [], latest_progress: null, latest_progress_status: status }) };

            const response = await new ProjectGetTool(api as never).handle({ project: 'PRJ-0846' });

            expect(response.isError).toBeUndefined();
            const result = JSON.parse(response.content[0].text).result;
            expect(result.latest_progress).toBeNull();
            expect(result.latest_progress_status).toBe(status);
        }
    });

    it('旧后端不返回新字段时仍是一次成功的读（滚动发布）', async () => {
        const api = { request: vi.fn().mockResolvedValue(detail) };

        const response = await new ProjectGetTool(api as never).handle({ project: 'PRJ-0846' });

        expect(response.isError).toBeUndefined();
    });

    it('describe 要讲清核心成员怎么认、没读到进展不能说成没有进展', () => {
        const tool = new ProjectGetTool({ request: vi.fn() } as never);

        expect(tool.description).toContain('member_type=OWNER');
        expect(tool.description).toContain('latest_progress_status');
        expect(tool.description).toContain('unavailable');
        expect(tool.description).toContain('不能说成"没有进展"');
        expect(tool.description).toContain('at_risk=存在风险');
        expect(tool.description).toContain('尚未评估收益');
    });

});
