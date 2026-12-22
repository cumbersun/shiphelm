import { describe, expect, it, vi } from 'vitest';
import { CaseWriteRequestGetTool } from './case-write-request-get.tool';

describe('CaseWriteRequestGetTool', () => {
    const row = {
        request_id: 'atk-task-1',
        status: 'DONE',
        target: { set_id: 'set-1' },
        result: { request_id: 'atk-task-1', status: 'DONE' },
        created_at: '2026-10-21T00:00:00Z',
        updated_at: '2026-10-21T00:00:01Z',
    };

    it('按 request_id 直读写请求状态', async () => {
        const agentApi = { request: vi.fn().mockResolvedValue(row) };

        const result = await new CaseWriteRequestGetTool(agentApi as never).handle({ request_id: 'atk-task-1' });

        expect(result.isError).toBeUndefined();
        expect(agentApi.request).toHaveBeenCalledWith('GET', '/api/agent/case-write-requests/atk-task-1');
        expect(String(result.content?.[0]?.text)).toContain('DONE');
    });

    it('request_id 含 URL 保留字符时要编码，不能拼出别的路径', async () => {
        const agentApi = { request: vi.fn().mockResolvedValue({ ...row, request_id: 'task/1?x' }) };

        await new CaseWriteRequestGetTool(agentApi as never).handle({ request_id: 'task/1?x' });

        expect(agentApi.request).toHaveBeenCalledWith('GET', '/api/agent/case-write-requests/task%2F1%3Fx');
    });

    it('返回的是别的请求时要判错，不能当成本次结果', async () => {
        const agentApi = { request: vi.fn().mockResolvedValue({ ...row, request_id: 'another-task' }) };

        const result = await new CaseWriteRequestGetTool(agentApi as never).handle({ request_id: 'atk-task-1' });

        expect(result.isError).toBe(true);
    });

    it('PENDING 行可以没有 target/result，不算契约违例', async () => {
        const agentApi = {
            request: vi.fn().mockResolvedValue({
                request_id: 'atk-task-1', status: 'PENDING',
                created_at: '2026-10-21T00:00:00Z', updated_at: '2026-10-21T00:00:00Z',
            }),
        };

        const result = await new CaseWriteRequestGetTool(agentApi as never).handle({ request_id: 'atk-task-1' });

        expect(result.isError).toBeUndefined();
    });

    it('describe 要把「结果不明先回查、不要盲目重发写入」说清楚', () => {
        const tool = new CaseWriteRequestGetTool({ request: vi.fn() } as never);

        expect(tool.description).toContain('codrive.case_set.save');
        expect(tool.description).toContain('回查');
        expect(tool.inputSchema.request_id.description).toContain('task_id');
    });
});
