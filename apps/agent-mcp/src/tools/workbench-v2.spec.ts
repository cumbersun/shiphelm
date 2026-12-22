import { describe, it, expect, vi } from 'vitest';
import { WorkbenchQueryTool } from './workbench-query.tool';

describe('typed business workbench', () => {
    it('forwards resource scope and preserves the mission identity', async () => {
        const request = vi.fn().mockResolvedValue({ columns: [{ status: 'pending', count: 1, resource_counts: { mission: 1 }, rows: [{ kind: 'mission', entity_type: 'mission', entity_id: 'm', entity_no: 'MIS-0001', mission_id: 'm', mission_no: 'MIS-0001', title: '任务', status: 'pending', overdue_hint: false, has_materials: false }] }] });
        const result = await new WorkbenchQueryTool({ request } as never).handle({ part: 'board', resource_types: ['mission'], page_size: 10 });
        expect(request).toHaveBeenCalledWith('POST', '/api/agent/workbench/board:query', { resource_types: ['mission'], page_size: 10 });
        expect(JSON.stringify(result)).toContain('MIS-0001');
    });
});
