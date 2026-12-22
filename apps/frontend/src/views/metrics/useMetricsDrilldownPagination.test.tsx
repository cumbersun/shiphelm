import { beforeEach, expect, it, vi } from 'vitest';
import { act, renderHook, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import { useDeliveryCycleDetailsQuery, usePlatformUsageDetailsQuery, metricsRequestTimeout, type RequirementThroughputMetricType } from '@/api/metricsApi';
import { request } from '@/utils/request';
import { useMetricsDrilldownPagination } from './useMetricsDrilldownPagination';

it('uses page one immediately when target or filters change, including returning to an earlier target', () => {
    const { result, rerender } = renderHook(({ scope }) => useMetricsDrilldownPagination(scope, 20), { initialProps: { scope: 'A:month1' } });
    act(() => result.current.setPage(5));
    expect(result.current.page).toBe(5);
    rerender({ scope: 'B:month1' });
    expect(result.current.page).toBe(1);
    act(() => result.current.setPage(3));
    rerender({ scope: 'B:month2' });
    expect(result.current.page).toBe(1);
    rerender({ scope: 'A:month1' });
    expect(result.current.page).toBe(1);
});
it('converges to the last valid page after the server reports a smaller total', () => {
    const { result } = renderHook(() => useMetricsDrilldownPagination('A', 20));
    act(() => result.current.setPage(5));
    act(() => result.current.syncTotal(25));
    expect(result.current.page).toBe(2);
    act(() => result.current.syncTotal(0));
    expect(result.current.page).toBe(1);
});

// The API boundary is mocked; pagination and TanStack Query use their real implementations.

vi.mock('@/utils/request', () => ({ request: { get: vi.fn() } }));
beforeEach(() => vi.mocked(request.get).mockReset());
it('requests offset zero for a newly selected business instead of leaking the previous page', async () => {
    vi.mocked(request.get).mockResolvedValue({ data: { items: [], total: 120 } });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
    const { result, rerender, unmount } = renderHook(({ businessId }) => {
        const pagination = useMetricsDrilldownPagination(businessId, 20);
        useDeliveryCycleDetailsQuery('all', { businessId }, { enabled: true }, { limit: 20, offset: (pagination.page - 1) * 20 });
        return pagination;
    }, { initialProps: { businessId: 'A' }, wrapper });
    await waitFor(() => expect(request.get).toHaveBeenCalled());
    act(() => result.current.setPage(5));
    await waitFor(() => expect(request.get).toHaveBeenCalledWith('/api/metrics/delivery-cycle/details', { params: { segment: 'all', businessId: 'A', limit: 20, offset: 80 } }));
    rerender({ businessId: 'B' });
    await waitFor(() => expect(request.get).toHaveBeenCalledWith('/api/metrics/delivery-cycle/details', { params: { segment: 'all', businessId: 'B', limit: 20, offset: 0 } }));
    expect(vi.mocked(request.get).mock.calls.some(([, config]) => {
        const params = config?.params as { businessId?: string; offset?: number } | undefined;
        return params?.businessId === 'B' && params.offset !== 0;
    })).toBe(false);
    unmount(); client.clear();
});

it('paginates throughput independently and resets offsets when business, metric or date scope changes', async () => {
    vi.mocked(request.get).mockResolvedValue({ data: { items: [], total: 25 } });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
    const initialProps = { businessId: 'parent-A', metric: 'created' as RequirementThroughputMetricType, from: '2026-10-01', requirementStatus: 'completed', excludeDeliveryOutliers: true };
    const { result, rerender, unmount } = renderHook(props => {
        const filter = { businessId: props.businessId, from: props.from, requirementStatus: props.requirementStatus, excludeDeliveryOutliers: props.excludeDeliveryOutliers };
        const pagination = useMetricsDrilldownPagination(JSON.stringify([props.businessId, props.metric, props.from]), 10);
        usePlatformUsageDetailsQuery(props.metric, filter, { enabled: true }, { limit: 10, offset: (pagination.page - 1) * 10 });
        return pagination;
    }, { initialProps, wrapper });
    const expected = (metric: RequirementThroughputMetricType, businessId: string, from: string, offset: number) => ({ timeout: metricsRequestTimeout, params: { metric, businessId, from, limit: 10, offset } });
    await waitFor(() => expect(request.get).toHaveBeenCalledWith('/api/metrics/platform-usage/details', expected('created', 'parent-A', '2026-10-01', 0)));
    act(() => result.current.setPage(2));
    await waitFor(() => expect(request.get).toHaveBeenCalledWith('/api/metrics/platform-usage/details', expected('created', 'parent-A', '2026-10-01', 10)));
    const requestsBeforeCycleChange = vi.mocked(request.get).mock.calls.length;
    rerender({ ...initialProps, requirementStatus: 'all', excludeDeliveryOutliers: false });
    expect(result.current.page).toBe(2);
    expect(request.get).toHaveBeenCalledTimes(requestsBeforeCycleChange);
    rerender({ ...initialProps, businessId: 'child-B' });
    expect(result.current.page).toBe(1);
    await waitFor(() => expect(request.get).toHaveBeenCalledWith('/api/metrics/platform-usage/details', expected('created', 'child-B', '2026-10-01', 0)));
    act(() => result.current.setPage(2));
    rerender({ ...initialProps, businessId: 'child-B', metric: 'completed' });
    expect(result.current.page).toBe(1);
    await waitFor(() => expect(request.get).toHaveBeenCalledWith('/api/metrics/platform-usage/details', expected('completed', 'child-B', '2026-10-01', 0)));
    act(() => result.current.setPage(2));
    rerender({ ...initialProps, businessId: 'child-B', metric: 'completed', from: '2026-09-01' });
    expect(result.current.page).toBe(1);
    await waitFor(() => expect(request.get).toHaveBeenCalledWith('/api/metrics/platform-usage/details', expected('completed', 'child-B', '2026-09-01', 0)));
    expect(vi.mocked(request.get).mock.calls.some(([, config]) => {
        const params = config?.params as { metric?: string; businessId?: string; from?: string; offset?: number } | undefined;
        return params?.from === '2026-09-01' && params.offset !== 0;
    })).toBe(false);
    unmount(); client.clear();
});
