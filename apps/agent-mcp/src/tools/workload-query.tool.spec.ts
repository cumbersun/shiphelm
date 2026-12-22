import { describe, expect, it, vi } from 'vitest';
import { AgentApiError } from '../backend/agent-api-error';
import { WorkloadQueryTool } from './workload-query.tool';

describe('workload query', () => {
    it('uses one backend aggregate call and preserves denominators and drill-down', async () => {
        const request = vi.fn().mockResolvedValue({ items: [], summary: { total: 153, mission_count: 100, work_item_count: 53, completion_denominator: 150 }, down_drill: { mode: 'detail' } });
        const result = await new WorkloadQueryTool({ request } as never).handle({ group_by: ['assignee_user'] });
        expect(request).toHaveBeenCalledExactlyOnceWith('POST', '/api/agent/workload:query', { group_by: ['assignee_user'] });
        expect(JSON.stringify(result)).toContain('completion_denominator');
    });
    it('stops after one timed-out aggregate and declares it non-retryable', async () => {
        const request = vi.fn().mockRejectedValue(new AgentApiError('MCP_TIMEOUT', 'timeout', 504));
        const result = await new WorkloadQueryTool({ request } as never).handle({});
        expect(request).toHaveBeenCalledTimes(1);
        expect(JSON.stringify(result)).toContain('"retryable":false');
        expect(JSON.stringify(result)).toContain('不要自动重试');
    });
    it('carries the established time, freshness and independent-query rules', () => {
        const description = new WorkloadQueryTool({} as never).description;
        expect(description).toContain('独立新问题'); expect(description).toContain('必须重新调用');
        expect(description).toContain('相互独立');
    });
    it.each([{ resource_types: ['task'] }, { group_by: ['nonexistent'] }, { user_id: 'someone' }])('rejects unsupported scope/fields: %j', async args => {
        const request = vi.fn(); await new WorkloadQueryTool({ request } as never).handle(args);
        expect(request).not.toHaveBeenCalled();
    });
    it('delegates business limits to the authoritative backend',async()=>{
        const request=vi.fn().mockRejectedValue(new AgentApiError('VALIDATION_FAILED','limit exceeds server maximum',400));
        const result=await new WorkloadQueryTool({request} as never).handle({limit:101});
        expect(request).toHaveBeenCalledTimes(1);expect(JSON.stringify(result)).toContain('VALIDATION_FAILED');
    });

});
