import { renderHook, act, waitFor } from '@testing-library/react';
import { expect, test, vi } from 'vitest';
import { useTaskPeople } from './useTaskPeople';
const api = vi.hoisted(() => ({ query: vi.fn(), list: [{ id: 'real-user', username: '真实成员', avatarUrl: '/avatar.png' }] }));
vi.mock('@/api/requirementApi', () => ({ useUsersQuery: (query: unknown) => { api.query(query); return { data: { list: api.list }, isFetching: false, isError: false, refetch: vi.fn() }; } }));
vi.mock('@/store/useCurrentUserStore', () => ({ useCurrentUserStore: (select: any) => select({ user: { userId: 'me', username: '我', avatarUrl: '/me.png' } }) }));
test('使用历史人员查询并保留搜索前已选成员姓名和头像', async () => {
    const { result, rerender } = renderHook(() => useTaskPeople({ spaceId: 's', userId: 'me', userName: '我' }, ['real-user']));
    expect(result.current.options).toContainEqual({ value: 'real-user', label: '真实成员', avatarUrl: '/avatar.png' });
    expect(result.current.options.some(item => item.value === 'demo-colleague')).toBe(false);
    api.list = [];
    act(() => result.current.onSearch('其他人'));
    await waitFor(() => expect(api.query).toHaveBeenCalledWith(expect.objectContaining({ keyword: '其他人', status: 'ACTIVE' })));
    rerender();
    expect(result.current.options).toContainEqual({ value: 'real-user', label: '真实成员', avatarUrl: '/avatar.png' });
});

test('优先使用任务自带的成员资料，不受目录首页限制', () => {
    const { result } = renderHook(() => useTaskPeople(
        { spaceId: 's', userId: 'me', userName: '我' },
        ['watcher'],
        [{ value: 'watcher', label: '任务关注人', avatarUrl: '/watcher.png' }],
    ));
    expect(result.current.options).toContainEqual({ value: 'watcher', label: '任务关注人', avatarUrl: '/watcher.png' });
});
