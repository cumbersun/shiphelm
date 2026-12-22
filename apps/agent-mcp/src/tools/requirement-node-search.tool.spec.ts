import { describe, expect, it, vi } from 'vitest';
import { RequirementNodeSearchTool } from './requirement-node-search.tool';

describe('RequirementNodeSearchTool', () => {
    it('posts the exact node-search contract to the dedicated Agent endpoint', async () => {
        const api = { request: vi.fn().mockResolvedValue({ items: [], total: 0, page: 1, page_size: 20 }) };
        const tool = new RequirementNodeSearchTool(api as never);
        const input = {
            assignee_user_id: '11111111-1111-4111-8111-111111111111',
            role_keys: ['PD'],
            statuses: ['pending', 'in_progress', 'blocked'],
            node_code: 'P3',
            page: 1,
            page_size: 20,
        };

        expect(tool.name).toBe('codrive.requirement_node.search');
        expect(tool.description).toContain('非终态普通任务');
        expect(tool.inputSchema.assignee_user_id.description).toContain('task owner');
        await tool.handle(input);

        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/requirement-nodes:search', input);
    });

    it('requires the caller-injected assignee and rejects unknown fields', async () => {
        const api = { request: vi.fn() };
        const tool = new RequirementNodeSearchTool(api as never);

        for (const input of [{ role_keys: ['PD'] }, { assignee_user_id: 'user-1', mine: true }]) {
            const response = await tool.handle(input);
            expect(JSON.parse(response.content[0].text)).toMatchObject({
                ok: false,
                error: { code: 'VALIDATION_FAILED' },
            });
        }
        expect(api.request).not.toHaveBeenCalled();
    });

    it('publishes and enforces the supported logical status enum', async () => {
        const api = { request: vi.fn() };
        const tool = new RequirementNodeSearchTool(api as never);
        const response = await tool.handle({
            assignee_user_id: '11111111-1111-4111-8111-111111111111',
            statuses: ['completed'],
        });

        expect(response.isError).toBe(true);
        expect(JSON.parse(response.content[0].text)).toMatchObject({
            ok: false,
            error: { code: 'VALIDATION_FAILED' },
        });
        expect(api.request).not.toHaveBeenCalled();
    });

    it('delegates UUID, role, node-code and pagination business validation to Go backend', async () => {
        const api = { request: vi.fn().mockResolvedValue({ items: [], total: 0, page: 1, page_size: 20 }) };
        const tool = new RequirementNodeSearchTool(api as never);
        const inputs = [
            { assignee_user_id: 'not-a-uuid' },
            { assignee_user_id: '11111111-1111-4111-8111-111111111111', role_keys: [] },
            { assignee_user_id: '11111111-1111-4111-8111-111111111111', role_keys: [''] },
            { assignee_user_id: '11111111-1111-4111-8111-111111111111', page: 0 },
            { assignee_user_id: '11111111-1111-4111-8111-111111111111', page_size: 51 },
        ];

        for (const input of inputs) {
            const response = await tool.handle(input);
            expect(response.isError).toBeUndefined();
        }
        expect(api.request).toHaveBeenCalledTimes(inputs.length);
    });
});
