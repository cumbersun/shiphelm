import { describe, expect, it, vi } from 'vitest';
import { WorkItemSearchTool } from './work-item-search.tool';

describe('WorkItemSearchTool', () => {
    it('uses the stable name and posts the exact snake_case request', async () => {
        const api = { request: vi.fn().mockResolvedValue({ items: [], total: 0, page: 1, page_size: 20 }) };
        const tool = new WorkItemSearchTool(api as never);
        const input = {
            requirement_id: 'req-1',
            node_id: 'node-1',
            assignee_user_id: 'user-1',
            status: 'pending' as const,
            priority: 'P0' as const,
            keyword: '支付',
            sort: 'updated_at_desc' as const,
            page: 1,
            page_size: 20,
        };

        expect(tool.name).toBe('codrive.work_item.search');
        await tool.handle(input);

        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/work-items:search', input);
    });

    // REQ-3774 G-2 R8：summary_only 透传，且 summary 形状被 schema 接受。
    it('forwards summary_only and accepts a summary-shaped result', async () => {
        const api = { request: vi.fn().mockResolvedValue({
            items: [], total: 6, page: 1, page_size: 20,
            summary: {
                total: 6,
                by_status: [{ key: 'pending', label: '待开始', count: 5 }, { key: 'in_progress', label: '进行中', count: 1 }],
                by_priority: [{ key: 'P2', label: 'P2', count: 6 }],
            },
        }) };
        const tool = new WorkItemSearchTool(api as never);

        const result = await tool.handle({ assignee_user_id: 'user-1', summary_only: true });

        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/work-items:search', { assignee_user_id: 'user-1', summary_only: true });
        expect(result.isError).not.toBe(true);
        expect(JSON.parse(result.content[0].text).result.summary.total).toBe(6);
    });

    it('rejects unknown transport filters', async () => {
        const api = { request: vi.fn() };
        const tool = new WorkItemSearchTool(api as never);

        const response = await tool.handle({ mine: true });
        expect(JSON.parse(response.content[0].text)).toMatchObject({
            ok: false,
            error: { code: 'VALIDATION_FAILED' },
        });
        expect(api.request).not.toHaveBeenCalled();
    });

    it('delegates work-item filter values and pagination limits to the backend', async () => {
        const api = { request: vi.fn().mockResolvedValue({ items: [], total: 0, page: 1, page_size: 20 }) };
        const tool = new WorkItemSearchTool(api as never);
        const inputs = [
            { requirement_id: 'req-1', status: 'secret' },
            { requirement_id: 'req-1', priority: 'P9' },
            { requirement_id: 'req-1', sort: 'extra_desc' },
            { requirement_id: 'req-1', page_size: 51 },
            { assignee_user_id: 'user-1', planned_end_from: '2026-07-01T00:00:00Z' },
        ];
        for (const input of inputs) {
            const response = await tool.handle(input);
            expect(response.isError).toBeUndefined();
        }
        expect(api.request).toHaveBeenCalledTimes(inputs.length);
    });

    it.each([
        { status: 'pending' as const },
        { assignee_user_id: 'user-1', planned_end_from: '2026-07-17', planned_end_to: '2026-07-16' },
    ])('delegates backend-owned query scope/range rules: %o', async (input) => {
        const api = { request: vi.fn().mockResolvedValue({ items: [], total: 0, page: 1, page_size: 20 }) };
        const result = await new WorkItemSearchTool(api as never).handle(input);

        expect(result.isError).toBeUndefined();
        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/work-items:search', input);
    });

    it('supports explicit-assignee overdue work and a planned-end range', async () => {
        const api = { request: vi.fn().mockResolvedValue({ items: [], total: 0, page: 1, page_size: 20 }) };
        const tool = new WorkItemSearchTool(api as never);
        const input = {
            assignee_user_id: 'user-1',
            overdue_only: true,
            planned_end_from: '2026-07-01',
            planned_end_to: '2026-07-16',
        };

        await tool.handle(input);
        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/work-items:search', input);
    });

    it('accepts a complete planned-end range as the query scope', async () => {
        const api = { request: vi.fn().mockResolvedValue({ items: [], total: 0, page: 1, page_size: 20 }) };
        const tool = new WorkItemSearchTool(api as never);
        const input = { planned_end_from: '2026-07-01', planned_end_to: '2026-07-31' };

        await tool.handle(input);

        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/work-items:search', input);
    });
});
