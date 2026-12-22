import { expect, test, vi } from 'vitest';
import { renderHook } from '@testing-library/react';
import { changeWorkflowField, useWorkflowFieldOptions } from './useWorkflowFieldOptions';
import type { RuntimeField } from './runtimeApi';
const mocks = vi.hoisted(() => ({ projects: vi.fn(), iterations: vi.fn(), businesses: vi.fn(), users: vi.fn() }));
vi.mock('@/api/requirementApi', () => ({
    useRequirementQuery: () => ({ data: { spaceId: 'space', leadBusinessId: 'lead' } }),
    useProjectsQuery: (...args: unknown[]) => { mocks.projects(...args); return { data: { list: [{ id: 'project', name: '项目一' }] } }; },
    useAllUsersQuery: (...args: unknown[]) => { mocks.users(...args); return { data: [{ id: 'user', username: '关注人一' }] }; },
}));
vi.mock('@/api/parentBusinessApi', async original => ({ ...await original<typeof import('@/api/parentBusinessApi')>(), useBusinessTreeQuery: (...args: unknown[]) => { mocks.businesses(...args); return { data: { list: [{ id: 'space', name: '空间', status: 'ACTIVE', businesses: [{ id: 'lead', name: '主导', status: 'ACTIVE', iterationType: 'week' }, { id: 'other', name: '协作', status: 'ACTIVE' }] }] } }; } }));
vi.mock('@/api/iterationApi', async original => ({ ...await original<typeof import('@/api/iterationApi')>(), useIterationsQuery: (...args: unknown[]) => { mocks.iterations(...args); return { data: { list: [] } }; } }));

test('review dependencies use requirement context and existing scoped option APIs', () => {
    const fields: RuntimeField[] = [
        { fieldKey: 'project_id', label: '所属项目', formType: 'SINGLE_SELECT', required: true, optionsSource: 'PROJECTS' },
        { fieldKey: 'collaboration_business_ids', label: '协作业务线', formType: 'MULTI_SELECT', required: false, optionsSource: 'BUSINESS_LINES' },
        { fieldKey: 'iteration_id', label: '所属迭代', formType: 'SINGLE_SELECT', required: false, optionsSource: 'ITERATIONS' },
        { fieldKey: 'follower_user_ids', label: '关注人', formType: 'MULTI_SELECT', required: false, optionsSource: 'USERS' },
    ];
    const { result } = renderHook(() => useWorkflowFieldOptions('requirement', fields, {}));
    expect(mocks.projects).toHaveBeenCalledWith({ spaceId: 'space' }, { enabled: true });
    expect(mocks.iterations).toHaveBeenCalledWith({ iterationType: 'week' }, { enabled: true });
    expect(result.current.fields[0].options).toEqual([{ value: 'project', displayName: '项目一' }]);
    expect(result.current.fields[1].options?.map(option => option.value)).toEqual(['other']);
    expect(result.current.fields[3].options).toEqual([{ value: 'user', displayName: '关注人一' }]);
});

test('changing lead clears only configured dependent fields', () => {
    expect(changeWorkflowField({ title: '需求', lead_business_id: 'old' }, 'lead_business_id', 'new')).toEqual({ title: '需求', lead_business_id: 'new' });
    expect(changeWorkflowField({ lead_business_id: 'old', iteration_id: 'iteration', collaboration_business_ids: ['new', 'other'] }, 'lead_business_id', 'new')).toEqual({ lead_business_id: 'new', iteration_id: '', collaboration_business_ids: ['other'] });
});
