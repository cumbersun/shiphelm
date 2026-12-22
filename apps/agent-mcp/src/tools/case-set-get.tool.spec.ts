import { describe, expect, it, vi } from 'vitest';
import { CaseSetGetTool } from './case-set-get.tool';

describe('CaseSetGetTool', () => {
    const graph = {
        set: {
            id: 'set-1', space_id: 'space-1', business_id: 'business-1', module_id: 'module-1',
            catalog_type: 'REQUIREMENT', requirement_id: 'req-1', name: '登录用例集', owner_id: 'user-1',
            status: 'ACTIVE', effective_review_status: 'APPROVED', active_case_count: 1,
            approved_effective_count: 1, head_version: 3, commit_seq: 9, last_published_commit_seq: 9,
            has_unpublished_changes: false, version: 5, created_by: 'user-1', updated_at: '2026-10-21T00:00:00Z',
        },
        view: 'published',
        version: 3,
        groups: [{ id: 'group-1', name: '登录', sort_key: 'a0', description: '' }],
        cases: [{
            id: 'case-1', group_id: 'group-1', display_no: 1,
            data: {
                title: '密码登录成功', precondition: '已注册', test_object: '登录页', test_type: '功能',
                level: 'P0', steps: [{ sid: 's-1', step: '输入密码', expected: '登录成功' }],
                custom_fields: { owner: 'qa' }, tags: ['回归'],
            },
            lifecycle: 'ACTIVE', review_state: 'APPROVED', effective_review_state: 'APPROVED',
            case_version: 2, content_hash: 'hash-1', hash_version: 1, sort_key: 'a0',
        }],
    };

    it('默认读已发布视图——URL 上不带任何查询参数，默认交给服务端定', async () => {
        const agentApi = { request: vi.fn().mockResolvedValue(graph) };

        const result = await new CaseSetGetTool(agentApi as never).handle({ set_id: 'set-1' });

        expect(result.isError).toBeUndefined();
        expect(agentApi.request).toHaveBeenCalledWith('GET', '/api/agent/case-sets/set-1');
        expect(String(result.content?.[0]?.text)).toContain('密码登录成功');
    });

    it('view 与 version 点名时才进查询串', async () => {
        const agentApi = { request: vi.fn().mockResolvedValue({ ...graph, view: 'working' }) };

        await new CaseSetGetTool(agentApi as never).handle({ set_id: 'set-1', view: 'working' });
        expect(agentApi.request).toHaveBeenCalledWith('GET', '/api/agent/case-sets/set-1?view=working');

        agentApi.request.mockResolvedValue(graph);
        await new CaseSetGetTool(agentApi as never).handle({ set_id: 'set-1', view: 'published', version: 3 });
        expect(agentApi.request).toHaveBeenCalledWith('GET', '/api/agent/case-sets/set-1?view=published&version=3');
    });

    it('空集合的 groups/cases 为 null（Go 无 omitempty 空切片）不算契约违例', async () => {
        const agentApi = { request: vi.fn().mockResolvedValue({ ...graph, groups: null, cases: null }) };

        const result = await new CaseSetGetTool(agentApi as never).handle({ set_id: 'set-1' });

        expect(result.isError).toBeUndefined();
    });

    it('返回的是别的集合时要判错，不能当成本次结果', async () => {
        const agentApi = {
            request: vi.fn().mockResolvedValue({ ...graph, set: { ...graph.set, id: 'set-999' } }),
        };

        const result = await new CaseSetGetTool(agentApi as never).handle({ set_id: 'set-1' });

        expect(result.isError).toBe(true);
    });

    it('不认识的 view 在打后端前就被拒', async () => {
        const agentApi = { request: vi.fn() };

        const result = await new CaseSetGetTool(agentApi as never).handle({ set_id: 'set-1', view: 'draft' });

        expect(result.isError).toBe(true);
        expect(agentApi.request).not.toHaveBeenCalled();
    });

    it('describe 要说清默认读已发布、新建集合回读用 working', () => {
        const tool = new CaseSetGetTool({ request: vi.fn() } as never);

        expect(tool.description).toContain('已发布');
        expect(tool.description).toContain('working');
        expect(tool.description).toContain('codrive.case_set.save');
    });
});
