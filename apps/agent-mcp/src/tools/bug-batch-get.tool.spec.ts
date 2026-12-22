import { describe, expect, it, vi } from 'vitest';
import { BugBatchGetTool } from './bug-batch-get.tool';

describe('BugBatchGetTool', () => {
    it('uses the stable tool name and calls the batch GET endpoint', async () => {
        const api = {
            request: vi.fn().mockResolvedValue(batchResult()),
        };
        const tool = new BugBatchGetTool(api as never);

        expect(tool.name).toBe('codrive.bug.batch_get');
        const response = await tool.handle({ import_batch_id: 'batch-1' });

        expect(api.request).toHaveBeenCalledWith(
            'GET',
            '/api/agent/bugs/batches/batch-1',
        );
        expect(JSON.parse(response.content[0].text)).toMatchObject({
            ok: true,
            status: 'succeeded',
            result: { import_batch_id: 'batch-1', created_total: 1 },
        });
    });

    it('url-encodes the batch id path segment', async () => {
        const api = { request: vi.fn().mockResolvedValue(batchResult('batch 1')) };
        const tool = new BugBatchGetTool(api as never);

        await tool.handle({ import_batch_id: 'batch 1' });

        expect(api.request).toHaveBeenCalledWith('GET', '/api/agent/bugs/batches/batch%201');
    });

    it('rejects unknown top-level fields before calling the backend', async () => {
        const api = { request: vi.fn() };
        const tool = new BugBatchGetTool(api as never);

        const response = await tool.handle({ import_batch_id: 'batch-1', extra: true });

        expect(response.isError).toBe(true);
        expect(api.request).not.toHaveBeenCalled();
    });

    it('fails closed when the backend response does not match the requested batch', async () => {
        const api = { request: vi.fn().mockResolvedValue(batchResult('batch-other')) };
        const tool = new BugBatchGetTool(api as never);

        const response = await tool.handle({ import_batch_id: 'batch-1' });

        expect(response.isError).toBe(true);
        expect(JSON.parse(response.content[0].text)).toMatchObject({
            error: { code: 'INTERNAL_ERROR' },
        });
    });
});

function batchResult(importBatchId = 'batch-1') {
    return {
        import_batch_id: importBatchId,
        created_total: 1,
        items: [{
            id: 'bug-1', bug_no: 'BUG-1', title: 'a', severity: 'minor', bug_type: 'functional',
            status: 'new', created_at: '2026-08-17T00:00:00Z', updated_at: '2026-08-17T00:00:00Z',
        }],
        missing_items: [],
    };
}
