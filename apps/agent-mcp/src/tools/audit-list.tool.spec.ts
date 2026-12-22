import { describe, expect, it, vi } from 'vitest';
import { AuditListTool } from './audit-list.tool';

describe('AuditListTool', () => {
    it('uses the stable name and posts the exact snake_case request', async () => {
        const api = { request: vi.fn().mockResolvedValue({ items: [], total: 0, page: 1, page_size: 20 }) };
        const tool = new AuditListTool(api as never);
        const input = {
            requirement_id: 'req-1',
            action_id: 'act-1',
            operator_user_id: 'user-1',
            action: 'AGENT_REQUIREMENT_UPDATE',
            time_from: '2026-07-01T00:00:00+08:00',
            time_to: '2026-07-31T00:00:00+08:00',
            page: 1,
            page_size: 20,
        };

        expect(tool.name).toBe('codrive.audit.list');
        await tool.handle(input);

        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/audit-logs:search', input);
    });

    it('delegates audit value and pagination rules to the backend', async () => {
        const api = { request: vi.fn().mockResolvedValue({ items: [], total: 0, page: 1, page_size: 20 }) };
        const tool = new AuditListTool(api as never);

        for (const input of [
            { action_id: 'act-1', page_size: 51 },
            { requirement_id: 'req-1', time_from: '2026-07-01' },
            { requirement_id: 'r'.repeat(129) },
            { action_id: 'a'.repeat(129) },
            { requirement_id: 'req-1', action: 'A'.repeat(201) },
        ]) {
            const response = await tool.handle(input);
            expect(response.isError).toBeUndefined();
        }
        expect(api.request).toHaveBeenCalledTimes(5);
    });

    it.each([
        { operator_user_id: 'user-1' },
        { requirement_id: 'req-1', time_from: '2026-07-02T00:00:00Z', time_to: '2026-07-01T00:00:00Z' },
        { requirement_id: 'req-1', time_from: '2026-07-01T00:00:00Z', time_to: '2026-08-01T00:00:01Z' },
    ])('delegates backend-owned audit rules: %o', async (input) => {
        const api = { request: vi.fn().mockResolvedValue({ items: [], total: 0, page: 1, page_size: 20 }) };
        const result = await new AuditListTool(api as never).handle(input);

        expect(result.isError).toBeUndefined();
        expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/audit-logs:search', input);
    });

    it('allows either side of the optional time range', async () => {
        const api = { request: vi.fn().mockResolvedValue({ items: [], total: 0, page: 1, page_size: 20 }) };
        const tool = new AuditListTool(api as never);

        await tool.handle({ requirement_id: 'req-1', time_from: '2026-07-01T00:00:00Z' });
        await tool.handle({ requirement_id: 'req-1', time_to: '2026-07-31T00:00:00Z' });

        expect(api.request).toHaveBeenNthCalledWith(1, 'POST', '/api/agent/audit-logs:search', { requirement_id: 'req-1', time_from: '2026-07-01T00:00:00Z' });
        expect(api.request).toHaveBeenNthCalledWith(2, 'POST', '/api/agent/audit-logs:search', { requirement_id: 'req-1', time_to: '2026-07-31T00:00:00Z' });
    });
});
