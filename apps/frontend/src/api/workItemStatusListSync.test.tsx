import { createElement, type PropsWithChildren } from 'react';
import { act, renderHook, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider, useQuery } from '@tanstack/react-query';
import { afterEach, expect, it, vi } from 'vitest';
import { request } from '@/utils/request';
import { usePatchWorkItemMutation } from './workItemsApi';
import { REQUIREMENT_LIST_REFRESH_EVENT } from './requirementApi';
vi.mock('@/utils/request', () => ({ request: { patch: vi.fn() } }));
vi.mock('@/api/activityApi', () => ({ scheduleActivityTimelineRefresh: vi.fn() }));
afterEach(() => vi.clearAllMocks());

it.each(['pending', 'completed'])('任务变为 %s 时弹层不关闭也会刷新需求列表', async status => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } });
    const wrapper = ({ children }: PropsWithChildren) => createElement(QueryClientProvider, { client }, children);
    let serverStatus = '测试中';
    let listStatus = serverStatus;
    // 对齐需求列表实际使用的事件刷新入口，不 Mock 缓存刷新函数。
    const refreshList = vi.fn(() => { listStatus = serverStatus; });
    window.addEventListener(REQUIREMENT_LIST_REFRESH_EVENT, refreshList);
    client.setQueryData(['requirement', 'req-1'], { statusText: serverStatus });
    const detail = renderHook(() => useQuery({ queryKey: ['requirement', 'req-1'], queryFn: async () => ({ statusText: serverStatus }) }), { wrapper });
    vi.mocked(request.patch).mockImplementation(async () => {
        serverStatus = status === 'pending' ? '开发中' : '测试中';
        return { data: { id: 'task-1', requirementId: 'req-1', status } };
    });
    const mutation = renderHook(() => usePatchWorkItemMutation(), { wrapper });
    try {
        await act(async () => { await mutation.result.current.mutateAsync({ id: 'task-1', patch: { status } }); });
        await waitFor(() => expect(detail.result.current.data?.statusText).toBe(serverStatus));
        expect(refreshList).toHaveBeenCalledTimes(1);
        expect(listStatus).toBe(detail.result.current.data?.statusText);
    } finally {
        window.removeEventListener(REQUIREMENT_LIST_REFRESH_EVENT, refreshList);
        detail.unmount(); mutation.unmount(); client.clear();
    }
});

it('状态保存失败时不广播列表更新', async () => {
    const client = new QueryClient({ defaultOptions: { mutations: { retry: false } } });
    const wrapper = ({ children }: PropsWithChildren) => createElement(QueryClientProvider, { client }, children);
    const refreshList = vi.fn();
    window.addEventListener(REQUIREMENT_LIST_REFRESH_EVENT, refreshList);
    vi.mocked(request.patch).mockRejectedValueOnce(new Error('保存失败'));
    const mutation = renderHook(() => usePatchWorkItemMutation(), { wrapper });
    try {
        await act(async () => {
            await expect(mutation.result.current.mutateAsync({ id: 'task-1', patch: { status: 'pending' } })).rejects.toThrow('保存失败');
        });
        expect(refreshList).not.toHaveBeenCalled();
    } finally {
        window.removeEventListener(REQUIREMENT_LIST_REFRESH_EVENT, refreshList);
        mutation.unmount(); client.clear();
    }
});
