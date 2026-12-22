import { AgentApiError } from '../backend/agent-api-error';
import { describe, expect, it, vi } from 'vitest';
import { FeedbackGetTool, FeedbackListTool, ReleaseQueryTool } from './business-read.tools';

describe('business reads', () => {
    it('preserves feedback dynamic rules and version', async () => {
        const request = vi.fn().mockResolvedValue({ id: 'id', feedbackNo: 'FB-12', version: 7, allowedActions: [{ code: 'accept', requiredFields: [] }], fieldRules: { title: { required: true } }, blockedReasons: [] });
        const result = await new FeedbackGetTool({ request } as never).handle({ id: 'FB-12' });
        expect(request).toHaveBeenCalledExactlyOnceWith('GET', '/api/agent/feedbacks/FB-12');
        expect(JSON.stringify(result)).toContain('allowedActions');
    });
    it('lists feedbacks using one bounded search', async () => {
        const request = vi.fn().mockResolvedValue({ items: [], total: 0 });
        await new FeedbackListTool({ request } as never).handle({ limit: 20 });
        expect(request).toHaveBeenCalledExactlyOnceWith('POST', '/api/agent/feedbacks:search', { limit: 20 });
    });
    it('queries release dashboard modes without repurposing planned dates', async () => {
        const request = vi.fn().mockResolvedValue({ list: [], pagination: { totalItems: 0 } });
        await new ReleaseQueryTool({ request } as never).handle({ mode: 'day', date: '2026-11-06', page: 2 });
        expect(request).toHaveBeenCalledExactlyOnceWith('POST', '/api/agent/releases:query', { mode: 'day', date: '2026-11-06', page: 2 });
    });
    it('rejects unknown release modes and unbounded pages', async () => {
        const request = vi.fn(); const tool = new ReleaseQueryTool({ request } as never);
        await tool.handle({ mode: 'deploy' });
        expect(request).not.toHaveBeenCalled();
    });
    it('stops a timed-out release aggregate without retrying or splitting',async()=>{
        const request=vi.fn().mockRejectedValue(new AgentApiError('MCP_TIMEOUT','timeout',504));
        const result=await new ReleaseQueryTool({request} as never).handle({});
        expect(request).toHaveBeenCalledTimes(1);expect(JSON.stringify(result)).toContain('"retryable":false');
    });

});
