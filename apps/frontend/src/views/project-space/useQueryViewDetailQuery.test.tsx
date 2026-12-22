import { act, cleanup, renderHook, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import { afterEach, expect, it, vi } from 'vitest';
import type { QueryViewDto } from '@/api/queryPlatformApi';
import { queryViewDetailQueryKey } from './queryViewQuickFilterModel';
import { useQueryViewDetailQuery } from './useQueryViewDetailQuery';

const api = vi.hoisted(() => ({ fetch: vi.fn() }));
vi.mock('@/api/queryPlatformApi', () => ({ fetchQueryView: api.fetch }));
afterEach(() => { cleanup(); api.fetch.mockReset(); });

const view = (value: string) => ({
    id: 'view-a', name: '未排期需求', entity: 'requirement',
    filter: { field: 'title', operator: 'contains', value },
} as QueryViewDto);

function setup() {
    // Even a globally fresh cache must not initialize the next visit's draft.
    const client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity, gcTime: 0 } } });
    client.setQueryData(queryViewDetailQueryKey('view-a'), view('旧条件'));
    const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
    return { client, wrapper };
}

it('waits for the server response before hydrating a reopened view with an older cached filter', async () => {
    const { client, wrapper } = setup();
    let resolve!: (dto: QueryViewDto) => void;
    api.fetch.mockReturnValue(new Promise<QueryViewDto>((done) => { resolve = done; }));
    const { result, unmount } = renderHook(() => useQueryViewDetailQuery('view-a', true), { wrapper });
    expect(api.fetch).toHaveBeenCalledWith('view-a');
    expect(result.current.data?.filter?.value).toBe('旧条件');
    expect(result.current.hydrationData).toBeUndefined();
    await act(async () => { resolve(view('晨会')); });
    await waitFor(() => expect(result.current.hydrationData?.filter?.value).toBe('晨会'));
    unmount();

    // A subsequent visit must reread a filter saved elsewhere, even with the
    // previous successful response still in the shared query cache.
    api.fetch.mockResolvedValue(view('新条件'));
    const reopened = renderHook(() => useQueryViewDetailQuery('view-a', true), { wrapper });
    await waitFor(() => expect(reopened.result.current.hydrationData?.filter?.value).toBe('新条件'));
    expect(api.fetch).toHaveBeenCalledTimes(2);
    reopened.unmount();
    client.clear();
});

it('does not present an old cached filter as a successful reload when the server fails', async () => {
    const { client, wrapper } = setup();
    api.fetch.mockRejectedValue(new Error('读取失败'));
    const { result, unmount } = renderHook(() => useQueryViewDetailQuery('view-a', true), { wrapper });
    await waitFor(() => expect(result.current.isError).toBe(true));
    expect(result.current.hydrationData).toBeUndefined();
    unmount();
    client.clear();
});

it('does not fetch or hydrate a disabled view', () => {
    const { client, wrapper } = setup();
    const { result, unmount } = renderHook(() => useQueryViewDetailQuery('view-a', false), { wrapper });
    expect(api.fetch).not.toHaveBeenCalled();
    expect(result.current.hydrationData).toBeUndefined();
    unmount();
    client.clear();
});
