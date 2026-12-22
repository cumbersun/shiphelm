import { beforeEach, describe, expect, test, vi } from 'vitest';

const http = vi.hoisted(() => ({
    get: vi.fn(),
    post: vi.fn(),
    patch: vi.fn(),
    delete: vi.fn(),
}));

vi.mock('@/utils/request', () => ({ request: http, getApiErrorCode: (error: { status?: number }) => String(error.status ?? '') }));

import { createMissionExecution, createMission, deleteMission, listAllMissions, patchMission, type MissionData, type MissionWriteInput } from '@/api/taskMissionApi';
import { fetchActivityTimeline } from '@/api/activityApi';

const mission = { id: 'mission-1', title: '临时任务' } as MissionData;
const input: MissionWriteInput = {
    title: '临时任务',
    description: '<p>说明</p>',
    priority: 'P2',
    status: 'in_progress',
    iterationId: 'iteration-1',
    estimateDays: 1.5,
    plannedStartAt: '2026-09-16T00:00:00.000Z',
    plannedEndAt: '2026-09-17T00:00:00.000Z',
    businesses: [{ businessId: 'business-1', businessType: 'LEAD' }],
    members: [{ userId: 'user-1', memberType: 'OWNER' }],
};

beforeEach(() => vi.clearAllMocks());

describe('临时任务 HTTP 边界', () => {
    test('创建不发送后端固定的初始状态，编辑保留状态和成员关系', async () => {
        http.post.mockResolvedValue({ data: mission });
        http.patch.mockResolvedValue({ data: mission });

        await createMission({ ...input, spaceId: 'space-1' });
        await patchMission('mission/1', input);

        expect(http.post).toHaveBeenCalledWith('/api/missions', {
            spaceId: 'space-1',
            title: input.title,
            description: input.description,
            priority: input.priority,
            iterationId: input.iterationId,
            estimateDays: input.estimateDays,
            plannedStartAt: input.plannedStartAt,
            plannedEndAt: input.plannedEndAt,
            businesses: input.businesses,
            members: input.members,
        });
        expect(http.patch).toHaveBeenCalledWith('/api/missions/mission%2F1', input);
    });

    test('列表按后端上限翻页，删除对路径参数编码', async () => {
        http.get
            .mockResolvedValueOnce({ data: { list: [mission], page: 1, pageSize: 100, total: 2, hasMore: true } })
            .mockResolvedValueOnce({ data: { list: [{ ...mission, id: 'mission-2' }], page: 2, pageSize: 100, total: 2, hasMore: false } });
        http.delete.mockResolvedValue({ data: undefined });

        await expect(listAllMissions('space-1')).resolves.toHaveLength(2);
        await deleteMission('mission/1');

        expect(http.get).toHaveBeenNthCalledWith(1, '/api/missions', { params: { spaceId: 'space-1', page: 1, pageSize: 100 } });
        expect(http.get).toHaveBeenNthCalledWith(2, '/api/missions', { params: { spaceId: 'space-1', page: 2, pageSize: 100 } });
        expect(http.delete).toHaveBeenCalledWith('/api/missions/mission%2F1', { skipErrorToast: true });
    });

    test('详情动态以 mission 资源类型复用活动流接口', async () => {
        http.get.mockResolvedValue({ data: { items: [], hasMore: false } });

        await fetchActivityTimeline({ objectType: 'mission', objectId: 'mission-1' });

        expect(http.get).toHaveBeenCalledWith('/api/activity/timeline', {
            params: {
                objectType: 'mission',
                objectId: 'mission-1',
                includeSystemEvents: true,
                includeReplyPreview: true,
                replyPreviewLimit: 3,
                pageSize: 20,
            },
        });
    });
});

test('本地执行使用 mission 归属，不发送 workItemId，接口失败向调用方抛出', async () => {
    const input = { skillIds: ['skill-1'], agentIds: ['agent-1'], prompt: '', launchPlatform: 'codex-cli' };
    http.post.mockResolvedValueOnce({ data: { id: 'execution-1' } });
    expect(await createMissionExecution('mission/1', input)).toEqual({ id: 'execution-1' });
    expect(http.post).toHaveBeenCalledWith('/api/missions/mission%2F1/tasks', input);
    http.post.mockRejectedValueOnce(new Error('无权执行'));
    await expect(createMissionExecution('mission/1', input)).rejects.toThrow('无权执行');
});


test('删除权限不足映射明确提示，其余服务错误保持原错误供页面处理', async () => {
    http.delete.mockRejectedValueOnce({ status: 403 });
    await expect(deleteMission('mission/1')).rejects.toThrow('仅任务创建人、所属空间管理员或系统管理员可删除该任务。');
    const failure = Object.assign(new Error('service unavailable'), { status: 500 });
    http.delete.mockRejectedValueOnce(failure);
    await expect(deleteMission('mission/1')).rejects.toBe(failure);
    expect(http.delete).toHaveBeenLastCalledWith('/api/missions/mission%2F1', { skipErrorToast: true });
});
