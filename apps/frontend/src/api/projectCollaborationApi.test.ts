import { afterEach, describe, expect, it, vi } from 'vitest';
import { analyzeProjectStakeholders, getAvailableCollaborationBusinesses, getCollaborationRolePeople, sortCollaborationBusinessOptions, sortCollaborationRoles, type CollaborationCandidates } from './projectCollaborationApi';

it('sorts selected businesses first and then by hierarchy level', () => {
    const options = [{ value: 'third', level: 3 }, { value: 'first', level: 1 }, { value: 'second', level: 2 }, { value: 'selected-third', level: 3 }, { value: 'selected-first', level: 1 }, { value: 'unknown' }];
    expect(sortCollaborationBusinessOptions(options, ['selected-third', 'selected-first']).map((option) => option.value)).toEqual(['selected-first', 'selected-third', 'first', 'second', 'third', 'unknown']);
    expect(options[0].value).toBe('third');
});

it('places PMO and its alias first while preserving the other roles and source array', () => {
    const roles = ['QC', 'pd', 'pm', 'DESIGN'].map((roleKey) => ({ roleKey, users: [] }));
    expect(sortCollaborationRoles(roles).map((role) => role.roleKey)).toEqual(['pm', 'QC', 'pd', 'DESIGN']);
    expect(roles.map((role) => role.roleKey)).toEqual(['QC', 'pd', 'pm', 'DESIGN']);
    expect(sortCollaborationRoles([{ roleKey: 'pmo', users: [] }, { roleKey: 'PD', users: [] }])[0].roleKey).toBe('pmo');
});

it('hides already-added businesses while preserving new options', () => {
    const options = [{ id: 'allowed', name: '可选业务线' }, { id: 'old', name: '已添加业务线' }];
    expect(getAvailableCollaborationBusinesses(options, ['old'], '')).toEqual([
        { value: 'allowed', label: '可选业务线', level: undefined },
    ]);
    expect(getAvailableCollaborationBusinesses(options, ['old'], '已添加')).toEqual([]);
    expect(getAvailableCollaborationBusinesses(options, [], '可选')).toEqual([{ value: 'allowed', label: '可选业务线', level: undefined }]);
});

it('shows and searches the full hierarchy with the business level', () => {
    const options = [{ id: 'third', name: '三级', path: '一级/二级/三级', level: 3 }];
    expect(getAvailableCollaborationBusinesses(options, [], '二级')).toEqual([{ value: 'third', label: '一级/二级/三级', level: 3 }]);
});

describe('协作业务线角色候选人员', () => {
    const candidates: CollaborationCandidates = {
        roles: [{ key: 'PD', label: 'PD' }, { key: 'FE', label: 'FE' }],
        people: [
            { userId: 'pd', name: '产品小李', roleKey: 'PD' },
            { userId: 'fe', name: '前端小王', roleKey: 'FE' },
            { userId: 'rd', name: '研发小张', roleKey: 'RD' },
        ],
    };
    it('只显示该业务线返回的对应角色人员，支持按名称搜索', () => {
        expect(getCollaborationRolePeople(candidates, 'PD', '').map((p) => p.userId)).toEqual(['pd']);
        expect(getCollaborationRolePeople(candidates, 'FE', '小王').map((p) => p.userId)).toEqual(['fe']);
        expect(getCollaborationRolePeople(candidates, 'PD', '小王')).toEqual([]);
        expect(getCollaborationRolePeople(candidates, 'DEV', '')[0].userId).toBe('rd');
    });
});

const { get, post } = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }));
vi.mock('@/utils/request', () => ({ request: { get, post } }));

describe('project stakeholder analysis polling', () => {
    afterEach(() => {
        vi.useRealTimers();
        vi.resetAllMocks();
    });

    it('retries a gateway timeout and a network error against the same run', async () => {
        vi.useFakeTimers();
        const result = { businesses: [{ businessId: 'business', roles: [{ roleKey: 'BE', users: ['owner'] }] }] };
        post.mockResolvedValue({ data: { runId: 'run+1', status: 'running' } });
        get.mockRejectedValueOnce(Object.assign(new Error('Gateway Timeout'), { httpStatus: 504 }))
            .mockRejectedValueOnce(new Error('Network Error'))
            .mockResolvedValueOnce({ data: { status: 'running' } })
            .mockResolvedValueOnce({ data: { status: 'succeeded', result } });
        const analysis = expect(analyzeProjectStakeholders('project')).resolves.toEqual(result);
        await vi.advanceTimersByTimeAsync(6000);
        await analysis;
        expect(post).toHaveBeenCalledOnce();
        expect(get.mock.calls.map(([url]) => url)).toEqual(Array(4).fill('/api/projects/project/stakeholder-analysis?runId=run%2B1'));
    });

    it('surfaces a permanent error without retrying', async () => {
        vi.useFakeTimers();
        post.mockResolvedValue({ data: { runId: 'run', status: 'running' } });
        get.mockRejectedValue(Object.assign(new Error('Forbidden'), { httpStatus: 403 }));
        const analysis = expect(analyzeProjectStakeholders('project')).rejects.toThrow('Forbidden');
        await vi.advanceTimersByTimeAsync(1500);
        await analysis;
        expect(get).toHaveBeenCalledOnce();
    });
});
