import { describe, expect, it, vi } from 'vitest';
import { UserSearchTool } from './user-search.tool';

describe('UserSearchTool', () => {
    it('uses the stable name and posts the exact snake_case request', async () => {
        const api = { request: vi.fn().mockResolvedValue({ items: [], total: 0, page: 1, page_size: 20 }) };
        const tool = new UserSearchTool(api as never);
        const input = {
            keyword: '李',
            space_id: 'space-1',
            project_id: 'project-1',
            role_key: 'frontend',
            status: 'ACTIVE' as const,
            page: 2,
            page_size: 20,
        };

        expect(tool.name).toBe('codrive.user.search');
        await tool.handle(input);

        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/users:search', input);
    });

    it('delegates pagination limits to the backend', async () => {
        const api = { request: vi.fn().mockResolvedValue({ items: [], total: 0, page: 1, page_size: 51 }) };
        const tool = new UserSearchTool(api as never);

        const response = await tool.handle({ keyword: '李', page_size: 51 });

        expect(response.isError).toBeUndefined();
        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/users:search', {
            keyword: '李', page_size: 51,
        });
    });
});
