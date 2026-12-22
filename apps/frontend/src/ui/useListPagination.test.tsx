import { act, renderHook, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { useListPagination } from './useListPagination';

describe('view list pagination', () => {
    it('changes page and resets before a new search/space/tab can consume the old page', () => {
        const { result, rerender } = renderHook(({ scope }) => useListPagination(scope), { initialProps: { scope: 'space-a:all:' } });
        act(() => result.current.onChange(3, 20));
        expect(result.current.page).toBe(3);
        rerender({ scope: 'space-a:all:search' });
        expect(result.current.page).toBe(1);
        act(() => result.current.onChange(2, 50));
        expect(result.current).toMatchObject({ page: 1, pageSize: 50 });
        act(() => result.current.onChange(2, 50));
        rerender({ scope: 'space-b:mine:' });
        expect(result.current).toMatchObject({ page: 1, pageSize: 50 });
    });
    it('clamps after deletion without treating an unknown loading total as zero', () => {
        const { result, rerender } = renderHook(({ total }: { total?: number }) => useListPagination('all', total), { initialProps: { total: 61 as number | undefined } });
        act(() => result.current.onChange(4, 20));
        rerender({ total: undefined });
        expect(result.current.page).toBe(4);
        rerender({ total: 21 });
        expect(result.current.page).toBe(2);
        rerender({ total: 0 });
        expect(result.current.page).toBe(1);
    });
    it('starts a new range at page one instead of clamping an old page to its last page', () => {
        const { result, rerender } = renderHook(({ scope, total }) => useListPagination(scope, total), { initialProps: { scope: 'all', total: 100 } });
        act(() => result.current.onChange(5, 20));
        rerender({ scope: 'personal', total: 30 });
        expect(result.current.page).toBe(1);
    });
});

// Mock only HTTP; use the actual schedule query and pagination implementations.
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import { useScheduleViewsQuery } from '@/api/scheduleCalendarApi';
import { request } from '@/utils/request';
vi.mock('@/utils/request', () => ({ request: { get: vi.fn() } }));

it('requests the selected resource-calendar page and resets page on search', async () => {
    vi.mocked(request.get).mockResolvedValue({ data: { list: [], pinnedViews: [], total: 65 } });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
    const { result, rerender, unmount } = renderHook(({ keyword }) => {
        const pagination = useListPagination(JSON.stringify(['space', 'all', keyword]));
        useScheduleViewsQuery({ spaceId: 'space', tab: 'all', keyword, page: pagination.page, pageSize: pagination.pageSize });
        return pagination;
    }, { initialProps: { keyword: '' }, wrapper });
    await waitFor(() => expect(request.get).toHaveBeenCalled());
    act(() => result.current.onChange(3, 20));
    await waitFor(() => expect(request.get).toHaveBeenCalledWith('/api/query/views', { params: expect.objectContaining({ page: 3, pageSize: 20 }) }));
    rerender({ keyword: 'matching' });
    await waitFor(() => expect(request.get).toHaveBeenCalledWith('/api/query/views', { params: expect.objectContaining({ keyword: 'matching', page: 1, pageSize: 20 }) }));
    expect(vi.mocked(request.get).mock.calls.some(([, config]) => {
        const params = config?.params as { keyword?: string; page?: number } | undefined;
        return params?.keyword === 'matching' && params.page !== 1;
    })).toBe(false);
    act(() => result.current.onChange(1, 50));
    await waitFor(() => expect(request.get).toHaveBeenCalledWith('/api/query/views', { params: expect.objectContaining({ keyword: 'matching', page: 1, pageSize: 50 }) }));
    unmount(); client.clear();
});
