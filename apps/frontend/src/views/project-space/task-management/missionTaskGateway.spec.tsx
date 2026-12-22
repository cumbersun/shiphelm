import { describe, expect, test, vi } from 'vitest';
import { missionToTask, taskDraftToMissionInput, createMissionTaskGateway } from './missionTaskGateway';
import { newTaskDraft } from './taskManagementModel';

const http = vi.hoisted(() => ({ patch: vi.fn() }));
vi.mock('@/utils/request', () => ({request: http}));

const context = { spaceId: 'space', userId: 'me', userName: '我' };

describe('Mission 接口契约映射', () => {
    test('把后端 Mission 成员、业务线和状态映射成任务详情', () => {
        const task = missionToTask({
            id: 'mission', spaceId: 'space', missionNo: 'MIS-1', title: '临时任务', description: '<p>说明</p>', priority: 'P1', status: 'canceled',
            iterationId: 'iteration', assigneeUserId: 'owner', estimateDays: 2.5,
            plannedStartAt: '2026-09-14T00:00:00Z', plannedEndAt: '2026-09-17T00:00:00Z', startedAt: null, completedAt: null,
            businesses: [{ businessId: 'lead', businessType: 'LEAD' }, { businessId: 'collab', businessType: 'COLLABORATION' }],
            members: [
                { id: '1', userId: 'owner', username: '负责人', memberType: 'OWNER' },
                { id: '2', userId: 'participant', username: '参与者', memberType: 'PARTICIPANT' },
                { id: '3', userId: 'watcher', username: '关注者', memberType: 'WATCHER' },
            ],
            createdBy: 'creator', creator: { id: 'creator', userId: 'creator', username: '创建人', memberType: '' },
            updatedBy: 'owner', createdAt: '2026-09-14T08:00:00Z', updatedAt: '2026-09-15T08:00:00Z',
        }, context);

        expect(task).toMatchObject({
            id: 'mission', status: 'canceled', businessLineId: 'lead', collaborationBusinessIds: ['collab'],
            assigneeId: 'owner', participantIds: ['participant'], followerIds: ['watcher'], startDate: '2026-09-14', endDate: '2026-09-17',
        });
        expect(task.people).toEqual(expect.arrayContaining([
            { value: 'watcher', label: '关注者', avatarUrl: undefined },
            { value: 'creator', label: '创建人', avatarUrl: undefined },
        ]));
    });

    test('创建和编辑请求保留未在表单展示的协作业务线与参与者', () => {
        const input = taskDraftToMissionInput({
            ...newTaskDraft(context), title: '临时任务', businessLineId: 'lead', collaborationBusinessIds: ['collab'],
            assigneeId: 'owner', participantIds: ['participant'], followerIds: ['watcher'], startDate: '2026-09-14', endDate: '2026-09-17',
        });

        expect(input.businesses).toEqual([
            { businessId: 'lead', businessType: 'LEAD' },
            { businessId: 'collab', businessType: 'COLLABORATION' },
        ]);
        expect(input.members).toEqual([
            { userId: 'owner', memberType: 'OWNER' },
            { userId: 'participant', memberType: 'PARTICIPANT' },
            { userId: 'watcher', memberType: 'WATCHER' },
        ]);
        expect(input.plannedStartAt).toBe('2026-09-14T00:00:00.000Z');
        expect(input.plannedEndAt).toBe('2026-09-17T00:00:00.000Z');
    });
});

test('验收任务保留结果版本、后端能力及上海排他截止日期，允许普通编辑与删除', () => {
    const task = missionToTask({
        id: 'review', spaceId: 'space', missionNo: 'MIS-2', title: '验收', description: 'https://codrive.test/req', taskType: 'acceptance', priority: 'P2', status: 'pending', iterationId: '', estimateDays: 1.5,
        plannedStartAt: '2026-11-05T16:00:00Z', plannedEndAt: '2026-11-13T16:00:00Z', startedAt: null, completedAt: null,
        businesses: [], members: [], createdBy: '', creator: {userId: '', memberType: ''}, updatedBy: '', createdAt: '2026-11-06T09:00:00Z', updatedAt: '2026-11-06T09:00:00Z',
        acceptance: { requirementId: 'req', role: 'leader', reviewerId: 'me', assignmentState: 'assigned', result: 'failed', resultVersion: 4, canSubmitAcceptance: true, canComplete: true, canManage: false },
    }, context);
    expect(task).toMatchObject({taskType: 'acceptance', version: Date.parse('2026-11-06T09:00:00Z'), startDate: '2026-11-06', endDate: '2026-11-13', acceptance: {result: 'failed', resultVersion: 4, canManage: false}, permissions: {edit: true, delete: true}});
});

test('验收任务通过普通 PATCH 保存全部字段和上海日期，不提交结果', async () => {
    const draft = {...newTaskDraft(context), taskType: 'acceptance' as const, title: '修改标题', description: '<p>需求链接</p>', assigneeId: 'reviewer', businessLineId: 'business', startDate: '2026-11-06', endDate: '2026-11-13', status: 'completed' as const};
    http.patch.mockResolvedValue({data: {id:'review',spaceId:'space',taskType:'acceptance',createdAt:'',updatedAt:'',members:[],businesses:[]}});
    await createMissionTaskGateway().update(context,'review',2,draft);
    expect(http.patch).toHaveBeenLastCalledWith('/api/missions/review',expect.objectContaining({title:'修改标题',description:'<p>需求链接</p>',status:'completed',plannedStartAt:'2026-11-05T16:00:00.000Z',plannedEndAt:'2026-11-13T16:00:00.000Z',members:[{userId:'reviewer',memberType:'OWNER'}],businesses:[{businessId:'business',businessType:'LEAD'}]}), {skipErrorToast: true});
    expect(http.patch.mock.calls[0][1]).not.toHaveProperty('acceptanceAction');
    expect(http.patch.mock.calls[0][1]).not.toHaveProperty('result');
    expect(http.patch.mock.calls[0][1]).not.toHaveProperty('expectedMissionVersion');
});
