import { describe, expect, it, vi } from 'vitest';
import { BugRemindCandidatesTool } from './bug-remind-candidates.tool';

describe('BugRemindCandidatesTool', () => {
    it('queries deterministic reminder candidates for one requirement', async () => {
        const backendResult = {
            items: [{
                bug_id: 'bug-1',
                bug_no: 'BUG-1',
                title: 'Login fails',
                severity: 'blocker',
                severity_label: '阻断 P0',
                status: 'handling',
                status_label: '处理中',
                assignees: [{ userId: 'user-1', userName: 'Dev' }],
                created_at: '2026-07-01T00:00:00Z',
            }],
            total: 1,
        };
        const api = { request: vi.fn().mockResolvedValue(backendResult) };
        const tool = new BugRemindCandidatesTool(api as never);

        const result = await tool.handle({ requirement_id: 'req/1' });

        expect(api.request).toHaveBeenCalledWith(
            'POST',
            '/api/agent/bugs/remind-candidates:search',
            { requirement_id: 'req/1' },
        );
        expect(result.isError).not.toBe(true);
    });

    it('rejects a missing requirement before calling backend', async () => {
        const api = { request: vi.fn() };

        const result = await new BugRemindCandidatesTool(api as never).handle({});

        expect(result.isError).toBe(true);
        expect(api.request).not.toHaveBeenCalled();
    });

    it('rejects a blank requirement before calling backend', async () => {
        const api = { request: vi.fn() };

        const result = await new BugRemindCandidatesTool(api as never).handle({
            requirement_id: '   ',
        });

        expect(result.isError).toBe(true);
        expect(api.request).not.toHaveBeenCalled();
    });

});
