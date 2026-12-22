import { act, cleanup, renderHook, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, expect, it, vi } from 'vitest';
import type { ReactNode } from 'react';
import { request } from '@/utils/request';
import { useSearchRequirementsForRelatedQuery } from './requirementApi';

const clients: QueryClient[] = [];
afterEach(() => {
    cleanup();
    clients.splice(0).forEach((client) => client.clear());
    vi.restoreAllMocks();
});

function wrapper() {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0, notifyOnChangeProps: 'all' } } });
    clients.push(client);
    return ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
}

function requirementPage(page: number, keyword = '需求', total = 25) {
    return {
        list: Array.from({ length: Math.min(20, Math.max(0, total - (page - 1) * 20)) }, (_, index) => ({
            id: `${keyword}-${(page - 1) * 20 + index + 1}`,
            title: `${keyword} ${(page - 1) * 20 + index + 1}`,
        })),
        page, pageSize: 20, total, hasMore: page * 20 < total,
        summary: { total, inProgress: total, completed: 0, terminated: 0 },
    };
}

it('appends page two, excludes the current requirement without losing pagination and stops at the last page', async () => {
    const get = vi.spyOn(request, 'get').mockImplementation(async (url) => ({ data: requirementPage(Number(new URL(url, 'http://localhost').searchParams.get('page'))) }));
    const { result } = renderHook(() => useSearchRequirementsForRelatedQuery('  需求  ', { enabled: true, excludeId: '需求-1', spaceId: 'space-a' }), { wrapper: wrapper() });
    await waitFor(() => expect(result.current.data).toHaveLength(19));
    expect(result.current.hasNextPage).toBe(true);
    await act(async () => { await result.current.fetchNextPage(); });
    await waitFor(() => expect(result.current.data).toHaveLength(24));
    expect(result.current.data?.some((item) => item.id === '需求-25')).toBe(true);
    expect(result.current.data?.some((item) => item.id === '需求-1')).toBe(false);
    expect(result.current.hasNextPage).toBe(false);
    await act(async () => { await result.current.fetchNextPage(); });
    expect(get).toHaveBeenCalledTimes(2);
    expect(get.mock.calls.map(([url]) => {
        const params = new URL(url, 'http://localhost').searchParams;
        return [params.get('page'), params.get('pageSize'), params.get('title'), params.get('spaceId'), params.get('scope')];
    })).toEqual([['1', '20', '需求', 'space-a', 'all'], ['2', '20', '需求', 'space-a', 'all']]);
});

it('keeps searches and spaces separate and starts each new query at page one', async () => {
    const get = vi.spyOn(request, 'get').mockImplementation(async (url) => {
        const params = new URL(url, 'http://localhost').searchParams;
        return { data: requirementPage(Number(params.get('page')), `${params.get('spaceId')}-${params.get('title')}`) };
    });
    const hook = renderHook(({ keyword, spaceId, enabled }) => useSearchRequirementsForRelatedQuery(keyword, { enabled, spaceId }), {
        initialProps: { keyword: '登录', spaceId: 'space-a', enabled: false }, wrapper: wrapper(),
    });
    expect(get).not.toHaveBeenCalled();
    hook.rerender({ keyword: '登录', spaceId: 'space-a', enabled: true });
    await waitFor(() => expect(hook.result.current.data?.[0].id).toBe('space-a-登录-1'));
    await act(async () => { await hook.result.current.fetchNextPage(); });
    hook.rerender({ keyword: '支付', spaceId: 'space-a', enabled: true });
    await waitFor(() => expect(hook.result.current.data?.[0].id).toBe('space-a-支付-1'));
    expect(hook.result.current.data).toHaveLength(20);
    hook.rerender({ keyword: '支付', spaceId: 'space-b', enabled: true });
    await waitFor(() => expect(hook.result.current.data?.[0].id).toBe('space-b-支付-1'));
    expect(get.mock.calls.map(([url]) => new URL(url, 'http://localhost').searchParams.get('page'))).toEqual(['1', '2', '1', '1']);
});

it('preserves the loaded page after a next-page failure and retries the same page', async () => {
    let failed = false;
    const get = vi.spyOn(request, 'get').mockImplementation(async (url) => {
        const page = Number(new URL(url, 'http://localhost').searchParams.get('page'));
        if (page === 2 && !failed) { failed = true; throw new Error('page two failed'); }
        return { data: requirementPage(page) };
    });
    const { result } = renderHook(() => useSearchRequirementsForRelatedQuery('', { enabled: true }), { wrapper: wrapper() });
    await waitFor(() => expect(result.current.data).toHaveLength(20));
    await act(async () => { await result.current.fetchNextPage(); });
    await waitFor(() => expect(result.current.isFetchNextPageError).toBe(true));
    expect(result.current.data).toHaveLength(20);
    await act(async () => { await result.current.fetchNextPage(); });
    await waitFor(() => expect(result.current.data).toHaveLength(25));
    expect(get.mock.calls.map(([url]) => new URL(url, 'http://localhost').searchParams.get('page'))).toEqual(['1', '2', '2']);
});

it('ignores a late next-page response after the search keyword changes', async () => {
    let finishOldPage!: (value: { data: ReturnType<typeof requirementPage> }) => void;
    vi.spyOn(request, 'get').mockImplementation(async (url) => {
        const params = new URL(url, 'http://localhost').searchParams;
        const page = Number(params.get('page'));
        const keyword = params.get('title') || '需求';
        if (keyword === '需求' && page === 2) return new Promise((resolve) => { finishOldPage = resolve; });
        return { data: requirementPage(page, keyword) };
    });
    const hook = renderHook(({ keyword }) => useSearchRequirementsForRelatedQuery(keyword, { enabled: true }), { initialProps: { keyword: '需求' }, wrapper: wrapper() });
    await waitFor(() => expect(hook.result.current.data).toHaveLength(20));
    let pending!: ReturnType<typeof hook.result.current.fetchNextPage>;
    act(() => { pending = hook.result.current.fetchNextPage(); });
    hook.rerender({ keyword: '登录' });
    await waitFor(() => expect(hook.result.current.data?.[0].id).toBe('登录-1'));
    await act(async () => { finishOldPage({ data: requirementPage(2) }); await pending; });
    expect(hook.result.current.data).toHaveLength(20);
    expect(hook.result.current.data?.every((item) => item.id.startsWith('登录-'))).toBe(true);
});
