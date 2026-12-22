import { type PropsWithChildren } from 'react';
import { act, renderHook, waitFor, cleanup } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, expect, it, vi } from 'vitest';
import { request } from '@/utils/request';
import { usePatchRequirementMutation, useRequirementQuery } from './requirementApi';
import { usePatchWorkItemMutation } from './workItemsApi';
import type { PatchWorkItemPayload } from '@/types/requirementWorkflow';

vi.mock('@/utils/request', () => ({ request: { get: vi.fn(), patch: vi.fn() } }));
vi.mock('@/api/activityApi', () => ({
    requirementPatchShouldRefreshActivityTimeline: () => false,
    scheduleActivityTimelineRefresh: vi.fn(),
}));
afterEach(() => { cleanup(); vi.resetAllMocks(); });

it.each([
    { review_result: 'passed', result: 'passed' },
    { review_result: 'failed', result: 'failed' },
    { review_result: null, result: 'unreviewed' },
] as const)('保存评审结论 $review_result 后读取服务端最新需求评审汇总', async ({ review_result, result }) => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    const wrapper = ({ children }: PropsWithChildren) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
    const previous = { id: 'req-1', cards: {}, participants: {}, reviewResult: 'unreviewed' };
    const updated = { ...previous, reviewResult: result };
    vi.mocked(request.get).mockResolvedValueOnce({ data: previous }).mockResolvedValue({ data: updated });
    vi.mocked(request.patch).mockResolvedValue({ data: { id: 'work-1', requirementId: 'req-1', reviewResult: review_result } });
    const detail = renderHook(() => useRequirementQuery('req-1'), { wrapper });
    const mutation = renderHook(() => usePatchWorkItemMutation(), { wrapper });
    await waitFor(() => expect(detail.result.current.data?.reviewResult).toBe('unreviewed'));
    await act(async () => { await mutation.result.current.mutateAsync({ id: 'work-1', patch: { review_result } }); });
    await waitFor(() => expect(request.get).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(detail.result.current.data?.reviewResult).toBe(result));
    expect(vi.mocked(request.get).mock.calls.slice(-1)[0]?.[0]).toBe('/api/requirements/req-1');
    expect(request.patch).toHaveBeenCalledWith('/api/work-items/work-1', { review_result }, { skipErrorToast: true });
    client.clear();
});

it.each([
    { previous: 'unreviewed', itemResult: 'passed', result: 'passed' },
    { previous: 'failed', itemResult: 'failed', result: 'failed' },
    { previous: 'passed', itemResult: 'passed', result: 'passed' },
] as const)('完成评审任务后刷新需求汇总，原结果 $previous', async ({ previous, itemResult, result }) => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    const wrapper = ({ children }: PropsWithChildren) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
    const requirement = { id: 'req-1', cards: {}, participants: {}, reviewResult: previous };
    vi.mocked(request.get).mockResolvedValueOnce({ data: requirement }).mockResolvedValue({ data: { ...requirement, reviewResult: result } });
    vi.mocked(request.patch).mockResolvedValue({ data: { id: 'work-1', requirementId: 'req-1', status: 'completed', reviewResult: itemResult } });
    const detail = renderHook(() => useRequirementQuery('req-1'), { wrapper });
    const mutation = renderHook(() => usePatchWorkItemMutation(), { wrapper });
    await waitFor(() => expect(detail.result.current.data?.reviewResult).toBe(previous));
    await act(async () => {
        const response = await mutation.result.current.mutateAsync({ id: 'work-1', patch: { status: 'completed' } });
        expect(response.reviewResult).toBe(itemResult);
    });
    await waitFor(() => expect(detail.result.current.data?.reviewResult).toBe(result));
    expect(request.get).toHaveBeenCalledTimes(2);
    expect(request.patch).toHaveBeenCalledWith('/api/work-items/work-1', { status: 'completed' }, { skipErrorToast: true });
    client.clear();
});

it('评审任务完成保存失败保留原侧栏结果', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    const wrapper = ({ children }: PropsWithChildren) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
    vi.mocked(request.get).mockResolvedValue({ data: { id: 'req-1', cards: {}, participants: {}, reviewResult: 'unreviewed' } });
    vi.mocked(request.patch).mockRejectedValue(new Error('完成失败'));
    const detail = renderHook(() => useRequirementQuery('req-1'), { wrapper });
    const mutation = renderHook(() => usePatchWorkItemMutation(), { wrapper });
    await waitFor(() => expect(detail.result.current.isSuccess).toBe(true));
    await act(async () => {
        await expect(mutation.result.current.mutateAsync({ id: 'work-1', patch: { status: 'completed' } })).rejects.toThrow('完成失败');
    });
    expect(request.get).toHaveBeenCalledTimes(1);
    expect(detail.result.current.data?.reviewResult).toBe('unreviewed');
    client.clear();
});

it('评审结论保存失败不刷新或改写需求评审汇总', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    const wrapper = ({ children }: PropsWithChildren) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
    vi.mocked(request.get).mockResolvedValue({ data: { id: 'req-1', cards: {}, participants: {}, reviewResult: 'passed' } });
    vi.mocked(request.patch).mockRejectedValue(new Error('保存失败'));
    const detail = renderHook(() => useRequirementQuery('req-1'), { wrapper });
    const mutation = renderHook(() => usePatchWorkItemMutation(), { wrapper });
    await waitFor(() => expect(detail.result.current.isSuccess).toBe(true));
    await act(async () => {
        await expect(mutation.result.current.mutateAsync({ id: 'work-1', patch: { review_result: 'failed' } })).rejects.toThrow('保存失败');
    });
    expect(request.get).toHaveBeenCalledTimes(1);
    expect(detail.result.current.data?.reviewResult).toBe('passed');
    client.clear();
});

it.each([
    { planned_end_at: '2026-09-25' },
    { planned_end_at: null },
    { release_tag: 'APP' },
] satisfies PatchWorkItemPayload[])('Work Item 保存 %j 后重新获取需求详情的后端日期', async (patch) => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    const wrapper = ({ children }: PropsWithChildren) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
    const old = { id: 'req-1', cards: {}, participants: {}, feExpectedReleaseDate: '2026-09-23' };
    const updated = { ...old, feExpectedReleaseDate: null, appExpectedReleaseDate: '2026-09-25' };
    vi.mocked(request.get).mockResolvedValueOnce({ data: old }).mockResolvedValue({ data: updated });
    vi.mocked(request.patch).mockResolvedValue({ data: { id: 'work-1', requirementId: 'req-1' } });
    const detail = renderHook(() => useRequirementQuery('req-1'), { wrapper });
    const mutation = renderHook(() => usePatchWorkItemMutation(), { wrapper });
    await waitFor(() => expect(detail.result.current.data?.feExpectedReleaseDate).toBe('2026-09-23'));
    await act(async () => { await mutation.result.current.mutateAsync({ id: 'work-1', patch }); });
    await waitFor(() => expect(detail.result.current.data?.appExpectedReleaseDate).toBe('2026-09-25'));
    expect(detail.result.current.data?.feExpectedReleaseDate).toBeNull();
    expect(request.get).toHaveBeenCalledTimes(2);
    expect(vi.mocked(request.get).mock.calls.slice(-1)[0]?.[0]).toBe('/api/requirements/req-1');
    expect(request.patch).toHaveBeenCalledWith('/api/work-items/work-1', patch, { skipErrorToast: true });
    client.clear();
});

it('Work Item 保存失败保留原日期，不刷新需求详情', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    const wrapper = ({ children }: PropsWithChildren) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
    vi.mocked(request.get).mockResolvedValue({ data: { id: 'req-1', cards: {}, feExpectedReleaseDate: '2026-09-23' } });
    vi.mocked(request.patch).mockRejectedValue(new Error('保存失败'));
    const detail = renderHook(() => useRequirementQuery('req-1'), { wrapper });
    const mutation = renderHook(() => usePatchWorkItemMutation(), { wrapper });
    await waitFor(() => expect(detail.result.current.isSuccess).toBe(true));
    await act(async () => {
        await expect(mutation.result.current.mutateAsync({ id: 'work-1', patch: { planned_end_at: null } })).rejects.toThrow('保存失败');
    });
    expect(request.get).toHaveBeenCalledTimes(1);
    expect(detail.result.current.data?.feExpectedReleaseDate).toBe('2026-09-23');
    client.clear();
});

it.each([
    { reviewResult: 'passed' as const },
    { reviewResult: 'failed' as const },
    { reviewResult: 'unreviewed' as const },
])('侧栏保存需求评审结果 $reviewResult 后刷新 work-items 列表', async ({ reviewResult }) => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    const wrapper = ({ children }: PropsWithChildren) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
    const workItemsKey = ['work-items', { requirementId: 'req-1' }];
    client.setQueryData(workItemsKey, { list: [{ id: 'work-1', reviewResult: 'passed' }] });
    vi.mocked(request.patch).mockResolvedValue({ data: { id: 'req-1', reviewResult } });
    const invalidateSpy = vi.spyOn(client, 'invalidateQueries');
    const mutation = renderHook(() => usePatchRequirementMutation('req-1'), { wrapper });
    await act(async () => { await mutation.result.current.mutateAsync({ reviewResult }); });
    expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: ['work-items'] });
    expect(request.patch).toHaveBeenCalledWith('/api/requirements/req-1', { reviewResult });
    client.clear();
});

it('需求 patch 不含 reviewResult 时不刷新 work-items', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    const wrapper = ({ children }: PropsWithChildren) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
    vi.mocked(request.patch).mockResolvedValue({ data: { id: 'req-1', priority: 'P1' } });
    const invalidateSpy = vi.spyOn(client, 'invalidateQueries');
    const mutation = renderHook(() => usePatchRequirementMutation('req-1'), { wrapper });
    await act(async () => { await mutation.result.current.mutateAsync({ priority: 'P1' }); });
    expect(invalidateSpy.mock.calls.some((call) => {
        const arg = call[0] as { queryKey?: unknown[] } | undefined;
        return Array.isArray(arg?.queryKey) && arg.queryKey[0] === 'work-items';
    })).toBe(false);
    client.clear();
});
