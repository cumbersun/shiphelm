import { describe, expect, it, vi } from 'vitest';
import { BugSearchTool } from './bug-search.tool';

// T94（BUG-1991）：新增 created_by/created_at_start/created_at_end/order_by 四个可选字段，
// 覆盖点是"透传给后端"和"未知 order_by 枚举值被 zod 拒绝、不进后端"。
describe('BugSearchTool', () => {
    const backendResult = { items: [], total: 0, open_count: 0 };

    it('describes implicit caller-space filtering without accepting a model-supplied space', async () => {
        const api = { request: vi.fn() };
        const tool = new BugSearchTool(api as never);
        expect(tool.description).toContain('自动按当前空间筛选');
        expect(tool.description).toContain('没有有效空间上下文时');
        const result = await tool.handle({ space_id: 'another-space' });
        expect(result.isError).toBe(true);
        expect(api.request).not.toHaveBeenCalled();
    });

    it.each([
        { kind: 'current_space', space_id: 'space-a' },
        { kind: 'credential_visible' },
    ])('returns the scope applied by the backend even for zero hits', async (scope) => {
        const api = { request: vi.fn().mockResolvedValue({ ...backendResult, applied_scope: scope }) };
        const result = await new BugSearchTool(api as never).handle({});
        expect(JSON.parse(result.content[0].text).result.applied_scope).toEqual(scope);
    });

    it('passes through created_by, created_at range, and order_by to the backend', async () => {
        const api = { request: vi.fn().mockResolvedValue(backendResult) };
        const tool = new BugSearchTool(api as never);

        const result = await tool.handle({
            created_by: 'me',
            created_at_start: '2026-08-25',
            created_at_end: '2026-08-25',
            order_by: 'created_at_desc',
        });

        expect(api.request).toHaveBeenCalledWith(
            'POST',
            '/api/agent/bugs:search',
            {
                created_by: 'me',
                created_at_start: '2026-08-25',
                created_at_end: '2026-08-25',
                order_by: 'created_at_desc',
            },
        );
        expect(result.isError).not.toBe(true);
    });

    // REQ-3774 G-2 R8：summary_only 透传，且 summary 形状（含 open_count / by_severity）被 schema 接受。
    it('forwards summary_only and accepts a summary-shaped result', async () => {
        const api = { request: vi.fn().mockResolvedValue({
            items: [], total: 4, open_count: 3,
            summary: {
                total: 4, open_count: 3,
                by_status: [{ key: 'new', label: '新建', count: 3 }, { key: 'closed', label: '已关闭', count: 1 }],
                by_severity: [{ key: 'major', label: '一般', count: 4 }],
            },
        }) };
        const tool = new BugSearchTool(api as never);

        const result = await tool.handle({ requirement_id: 'req-1', summary_only: true });

        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/bugs:search', { requirement_id: 'req-1', summary_only: true });
        expect(result.isError).not.toBe(true);
        expect(JSON.parse(result.content[0].text).result.summary.by_severity[0].count).toBe(4);
    });

    it('still works with no new fields (backward compatible)', async () => {
        const api = { request: vi.fn().mockResolvedValue(backendResult) };
        const tool = new BugSearchTool(api as never);

        const result = await tool.handle({ keyword: 'login' });

        expect(api.request).toHaveBeenCalledWith(
            'POST',
            '/api/agent/bugs:search',
            { keyword: 'login' },
        );
        expect(result.isError).not.toBe(true);
    });

    it('rejects an order_by value outside the allow-list before calling backend', async () => {
        const api = { request: vi.fn() };
        const tool = new BugSearchTool(api as never);

        const result = await tool.handle({ order_by: 'bug_seq_desc' });

        expect(result.isError).toBe(true);
        expect(api.request).not.toHaveBeenCalled();
    });
});

it('passes pagination through and preserves page metadata', async () => {
    const api = { request: vi.fn().mockResolvedValue({ items: [], total: 125, open_count: 100, page: 2, page_size: 50, has_more: true }) };
    const result = await new BugSearchTool(api as never).handle({ page: 2, page_size: 50 });
    expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/bugs:search', { page: 2, page_size: 50 });
    expect(JSON.parse(result.content[0].text).result).toMatchObject({ page: 2, page_size: 50, has_more: true, total: 125 });
});
