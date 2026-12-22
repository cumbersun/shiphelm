import { afterEach, expect, test, vi } from 'vitest';
import { request } from '@/utils/request';
import { taskStatusAfterCancellingCompletion } from './cancelTaskCompletion';

vi.mock('@/utils/request', () => ({ request: { get: vi.fn() } }));
afterEach(() => vi.clearAllMocks());

test.each([
    ['closed unfinished workflow', { access: { hasWorkflow: true }, instance: { status: 'CANCELLED' } }, 'in_progress'],
    ['manual completion before workflow starts', { access: { hasWorkflow: true }, instance: null }, 'in_progress'],
    ['ordinary task', { access: { hasWorkflow: false }, instance: null }, 'pending'],
])('%s keeps the correct task destination', async (_, data, expected) => {
    vi.mocked(request.get).mockResolvedValue({ data });
    expect(await taskStatusAfterCancellingCompletion('task')).toBe(expected);
    expect(request.get).toHaveBeenCalledWith('/api/work-items/task/workflow', { skipErrorToast: true });
});
test('finished workflow cannot cancel task completion', async () => {
    vi.mocked(request.get).mockResolvedValue({ data: { instance: { status: 'COMPLETED' } } });
    await expect(taskStatusAfterCancellingCompletion('task')).rejects.toThrow('Workflow 已完成');
});
test('failed state lookup does not assume an ordinary task', async () => {
    vi.mocked(request.get).mockRejectedValue(new Error('offline'));
    await expect(taskStatusAfterCancellingCompletion('task')).rejects.toThrow('offline');
});
