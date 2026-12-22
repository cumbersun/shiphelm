import { createElement, type PropsWithChildren } from 'react';
import { act, cleanup, renderHook, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { request } from '@/utils/request';
import { useRequirementQuery } from './requirementApi';

vi.mock('@/utils/request', () => ({ request: { get: vi.fn(), patch: vi.fn(), post: vi.fn() } }));
vi.mock('@/api/activityApi', () => ({
    requirementPatchShouldRefreshActivityTimeline: () => false,
    scheduleActivityTimelineRefresh: vi.fn(),
}));

let client: QueryClient;
const requirement = { id: 'acceptance-source', title: '曾经可读的需求', cards: {}, participants: {} };
function wrapper({ children }: PropsWithChildren) {
    return createElement(QueryClientProvider, { client }, children);
}
beforeEach(() => {
    vi.clearAllMocks();
    client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } });
    client.setQueryData(['requirement', requirement.id], requirement);
});
afterEach(() => { cleanup(); client.clear(); });

test.each([
    { response: { status: 403 } }, { status: 403 },
    { response: { status: 404 } }, { status: 404 },
])('源需求刷新拒绝后不再向详情返回缓存，恢复成功才重新暴露数据：%j', async error => {
    const query = renderHook(() => ({ ...useRequirementQuery(requirement.id) }), { wrapper });
    expect(query.result.current.data?.title).toBe(requirement.title);
    vi.mocked(request.get).mockRejectedValueOnce(error);
    await act(async () => { await query.result.current.refetch(); });
    await waitFor(() => expect(query.result.current.isError).toBe(true));
    expect(query.result.current.error).toEqual(error);
    // TanStack retains this value on refetch failure. The public hook must
    // mask it so BoardPage enters its restricted-report/error surface.
    expect(client.getQueryData(['requirement', requirement.id])).toEqual(requirement);
    expect(query.result.current.data).toBeUndefined();

    let resolve!: (value: unknown) => void;
    const pending = new Promise(done => { resolve = done; });
    vi.mocked(request.get).mockReturnValueOnce(pending as ReturnType<typeof request.get>);
    let retry!: Promise<unknown>;
    act(() => { retry = query.result.current.refetch(); });
    await waitFor(() => expect(query.result.current.isFetching).toBe(true));
    expect(query.result.current.data).toBeUndefined();
    await act(async () => {
        resolve({ data: { ...requirement, title: '重新授权的需求' } });
        await retry;
    });
    await waitFor(() => expect(query.result.current.data?.title).toBe('重新授权的需求'));
    expect(query.result.current.error).toBeNull();
    expect(request.get).toHaveBeenLastCalledWith('/api/requirements/acceptance-source', { signal: expect.any(AbortSignal) });
});

test('临时服务错误保留原可读详情，不误入受限报告分支', async () => {
    const query = renderHook(() => ({ ...useRequirementQuery(requirement.id) }), { wrapper });
    vi.mocked(request.get).mockRejectedValueOnce({ response: { status: 503 } });
    await act(async () => { await query.result.current.refetch(); });
    await waitFor(() => expect(query.result.current.isError).toBe(true));
    expect(query.result.current.data?.title).toBe(requirement.title);
});
