import { expect, test, vi } from 'vitest';
import { createMissionTaskGateway } from './missionTaskGateway';
import { newTaskDraft } from './taskManagementModel';
const calls = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }));
vi.mock('@/utils/request', () => ({ request: calls }));
test('真实 Mission 创建和每页列表携带当前空间，详情使用服务端空间', async () => {
    const context = { spaceId: 'space-a', userId: 'me', userName: '我' };
    const mission = { id: 'mission', spaceId: 'space-a', updatedAt: '2026-09-18', members: [], businesses: [] };
    calls.get.mockResolvedValueOnce({ data: { list: [mission], hasMore: true } }).mockResolvedValueOnce({ data: { list: [], hasMore: false } });
    calls.post.mockResolvedValue({ data: mission });
    const gateway = createMissionTaskGateway();
    await gateway.list(context);
    expect(calls.get.mock.calls.map(call => call[1].params.spaceId)).toEqual(['space-a', 'space-a']);
    await gateway.create(context, { ...newTaskDraft(context), title: '测试' });
    expect(calls.post).toHaveBeenCalledWith('/api/missions', expect.objectContaining({ spaceId: 'space-a' }));
});
