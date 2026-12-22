import { beforeEach, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({ get: vi.fn() }));

vi.mock('@/utils/request', () => ({ request: { get: mocks.get } }));

import { fetchBusinessDelivery, fetchMetricsOverview, fetchMetricsOverviewSummary, fetchPlatformUsage, fetchPlatformUsageDetails, metricsRequestTimeout, platformUsageQueryKey, platformUsageDetailsQueryKey, type MetricsFilter } from './metricsApi';

beforeEach(() => {
    mocks.get.mockReset();
    mocks.get.mockResolvedValue({ data: {} });
});

it('allows the overview query to run longer than the shared request timeout', async () => {
    await fetchMetricsOverview({ spaceId: 'space-1', from: '2026-09-05', to: '2026-09-18' });

    expect(mocks.get).toHaveBeenCalledWith(
        '/api/metrics/overview?spaceId=space-1&from=2026-09-05&to=2026-09-18',
        { timeout: metricsRequestTimeout },
    );
});

it('uses the same extended timeout for the business delivery aggregate', async () => {
    await fetchBusinessDelivery({ spaceId: 'space-1' });

    expect(mocks.get).toHaveBeenCalledWith(
        '/api/metrics/business-delivery?spaceId=space-1',
        { timeout: metricsRequestTimeout },
    );
});

it('loads the lightweight summary endpoint separately from the full dashboard', async () => {
    await fetchMetricsOverviewSummary({ requirementStatus: 'completed' });

    expect(mocks.get).toHaveBeenCalledWith(
        '/api/metrics/overview/summary?requirementStatus=completed',
        { timeout: metricsRequestTimeout },
    );
});

it('loads platform usage with scope and dates independently of delivery status and outliers', async () => {
    const filter: MetricsFilter = {
        projectId: 'project 1', businessId: 'business-1', spaceId: 'space-1',
        from: '2026-09-01', to: '2026-09-30', requirementStatus: 'completed', excludeDeliveryOutliers: true,
    };
    const response = {
        filter, activeUsers: 0, activityAvailable: false, activityNote: '操作记录未配置',
        total: { created: 2, completed: 0 }, byParentBusiness: [], byBusiness: [],
    };
    mocks.get.mockResolvedValue({ data: response });

    expect(await fetchPlatformUsage(filter)).toEqual(response);
    expect(mocks.get).toHaveBeenCalledWith(
        '/api/metrics/platform-usage?projectId=project+1&businessId=business-1&spaceId=space-1&from=2026-09-01&to=2026-09-30',
        { timeout: metricsRequestTimeout },
    );
    expect(platformUsageQueryKey(filter)).toEqual(platformUsageQueryKey({ ...filter, requirementStatus: 'all', excludeDeliveryOutliers: false } as MetricsFilter));
    expect(platformUsageQueryKey(filter)).not.toEqual(platformUsageQueryKey({ ...filter, businessId: 'business-2' }));
});

it('loads unfiltered platform usage and propagates API failures', async () => {
    await fetchPlatformUsage();
    expect(mocks.get).toHaveBeenCalledWith('/api/metrics/platform-usage', { timeout: metricsRequestTimeout });
    mocks.get.mockRejectedValueOnce(new Error('metrics unavailable'));
    await expect(fetchPlatformUsage()).rejects.toThrow('metrics unavailable');
});

it('loads created and completed throughput details with the same scope and independent date filters', async () => {
    const filter: MetricsFilter = {
        projectId: 'project-1', businessId: 'child-1', spaceId: 'space-1', from: '2026-10-01', to: '2026-10-08',
        requirementStatus: 'completed', excludeDeliveryOutliers: true,
    };
    const page = { limit: 10, offset: 10 };
    const response = { configured: true, source: 'codrive', segment: 'created', total: 15, limit: 10, offset: 10, hasMore: false, items: [{ story_id: '11', segment: 'created', status: 'IN_PROGRESS' }] };
    mocks.get.mockResolvedValue({ data: response });
    expect(await fetchPlatformUsageDetails('created', filter, page)).toEqual(response);
    expect(mocks.get).toHaveBeenLastCalledWith('/api/metrics/platform-usage/details', {
        timeout: metricsRequestTimeout,
        params: { metric: 'created', projectId: 'project-1', businessId: 'child-1', spaceId: 'space-1', from: '2026-10-01', to: '2026-10-08', limit: 10, offset: 10 },
    });
    await fetchPlatformUsageDetails('completed', filter, { limit: 10, offset: 0 });
    expect(mocks.get).toHaveBeenLastCalledWith('/api/metrics/platform-usage/details', {
        timeout: metricsRequestTimeout,
        params: { metric: 'completed', projectId: 'project-1', businessId: 'child-1', spaceId: 'space-1', from: '2026-10-01', to: '2026-10-08', limit: 10, offset: 0 },
    });
    const changedCycleFilters: MetricsFilter = { ...filter, requirementStatus: 'all', excludeDeliveryOutliers: false };
    expect(platformUsageDetailsQueryKey('created', filter, page)).toEqual(platformUsageDetailsQueryKey('created', changedCycleFilters, page));
    expect(platformUsageDetailsQueryKey('created', filter, page)).not.toEqual(platformUsageDetailsQueryKey('completed', filter, page));
    expect(platformUsageDetailsQueryKey('created', filter, page)).not.toEqual(platformUsageDetailsQueryKey('created', filter, { ...page, offset: 0 }));
    expect(platformUsageDetailsQueryKey('created', filter, page)).not.toEqual(platformUsageDetailsQueryKey('created', { ...filter, businessId: 'parent-1' }, page));
    expect(platformUsageDetailsQueryKey('created', filter, page)).not.toEqual(platformUsageDetailsQueryKey('created', { ...filter, from: '2026-09-01' }, page));
});

it('does not invent zero totals when throughput detail loading fails', async () => {
    await fetchPlatformUsageDetails('created');
    expect(mocks.get).toHaveBeenCalledWith('/api/metrics/platform-usage/details', { timeout: metricsRequestTimeout, params: { metric: 'created' } });
    mocks.get.mockRejectedValueOnce(new Error('details unavailable'));
    await expect(fetchPlatformUsageDetails('completed')).rejects.toThrow('details unavailable');
});

it('sends selected outlier limits to aggregate and detail APIs and separates cached samples', async () => {
    const api = await import('./metricsApi');
    const rules = { deliveryCycleMinDays: 0.25, deliveryCycleMaxDays: 40, deliveryStageWaitMaxDays: 12.5 };
    const filter = { ...rules, excludeDeliveryOutliers: true, spaceId: 'space-1' };
    for (const fetcher of [api.fetchMetricsOverview, api.fetchMetricsOverviewSummary, api.fetchBusinessDelivery]) {
        await fetcher(filter);
        const [url] = mocks.get.mock.lastCall!;
        const params = new URL(url, 'http://localhost').searchParams;
        expect(params.get('deliveryCycleMinDays')).toBe('0.25');
        expect(params.get('deliveryCycleMaxDays')).toBe('40');
        expect(params.get('deliveryStageWaitMaxDays')).toBe('12.5');
    }
    for (const fetcher of [() => api.fetchDeliveryCycleDetails('all', filter), () => api.fetchDeliveryCycleExclusions(filter), () => api.fetchNodeDwellDetails('development', 'included', 'latest', filter)]) {
        await fetcher();
        expect(mocks.get.mock.lastCall![1].params).toMatchObject(rules);
    }
    const other = { ...filter, deliveryCycleMaxDays: 31 };
    expect(api.deliveryCycleDetailsQueryKey('all', filter)).not.toEqual(api.deliveryCycleDetailsQueryKey('all', other));
    expect(api.deliveryCycleExclusionsQueryKey(filter)).not.toEqual(api.deliveryCycleExclusionsQueryKey(other));
    expect(api.nodeDwellDetailsQueryKey('development', 'included', 'latest', filter)).not.toEqual(api.nodeDwellDetailsQueryKey('development', 'included', 'latest', other));
    expect(api.platformUsageQueryKey(filter)).toEqual(api.platformUsageQueryKey(other));
});
