import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import type { MetricsFilter, PlatformUsageResponse } from '@/api/metricsApi';
import { request } from '@/utils/request';
import { PlatformUsageSection } from './PlatformUsageSection';

vi.mock('@/utils/request', () => ({ request: { get: vi.fn() } }));

const clients: QueryClient[] = [];
const response: PlatformUsageResponse = {
    filter: {},
    activeUsers: 7,
    activityAvailable: true,
    activityNote: '人数按实际操作记录去重，不包含系统自动操作。',
    total: { created: 12, completed: 4 },
    byParentBusiness: [{ businessId: 'parent-1', businessName: '交易业务', created: 12, completed: 4 }],
    byBusiness: [{ businessId: 'child-1', parentBusinessId: 'parent-1', businessName: '合约业务', created: 5, completed: 0 }],
};

function renderSection(filter: MetricsFilter = {}) {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    clients.push(client);
    const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
    return render(<PlatformUsageSection filter={filter} />, { wrapper });
}

beforeEach(() => {
    vi.mocked(request.get).mockReset();
    vi.mocked(request.get).mockResolvedValue({ data: response });
});

afterEach(() => {
    clients.splice(0).forEach(client => client.clear());
});

it('shows total usage and throughput without adding a separate business table', async () => {
    renderSection();
    const summary = await screen.findByRole('generic', { name: '平台使用与需求吞吐总览' });
    // 指标数值带滚动动效，等待滚动结束后再断言最终值。
    await waitFor(() => {
        expect(within(summary).getByText('7')).toBeTruthy();
        expect(within(summary).getByText('12')).toBeTruthy();
        expect(within(summary).getByText('4')).toBeTruthy();
    });
    expect(screen.getByText(response.activityNote)).toBeTruthy();

    expect(screen.queryByRole('table')).toBeNull();
    expect(screen.queryByRole('tab')).toBeNull();
    expect(vi.mocked(request.get)).toHaveBeenCalledTimes(1);
});

it('sends scope/date changes while status and outlier changes retain the same usage query', async () => {
    const filter: MetricsFilter = { spaceId: 'space-1', businessId: 'business-1', projectId: 'project-1', from: '2026-09-01', to: '2026-09-30', requirementStatus: 'completed', excludeDeliveryOutliers: true };
    const { rerender } = renderSection(filter);
    await screen.findByText('7');
    expect(request.get).toHaveBeenCalledWith('/api/metrics/platform-usage?projectId=project-1&businessId=business-1&spaceId=space-1&from=2026-09-01&to=2026-09-30', expect.any(Object));

    rerender(<PlatformUsageSection filter={{ ...filter, requirementStatus: 'all', excludeDeliveryOutliers: false }} />);
    expect(request.get).toHaveBeenCalledTimes(1);

    rerender(<PlatformUsageSection filter={{ ...filter, spaceId: 'space-2', businessId: 'business-2', from: '2026-10-01', to: '2026-10-08' }} />);
    await waitFor(() => expect(request.get).toHaveBeenCalledWith('/api/metrics/platform-usage?projectId=project-1&businessId=business-2&spaceId=space-2&from=2026-10-01&to=2026-10-08', expect.any(Object)));
});

it('shows unavailable activity separately from real zero throughput', async () => {
    vi.mocked(request.get).mockResolvedValue({ data: { ...response, activeUsers: 0, activityAvailable: false, activityNote: '操作记录未配置，无法统计平台使用人数。', total: { created: 0, completed: 0 }, byParentBusiness: [], byBusiness: [] } });
    renderSection();
    await screen.findByText('不可用');
    const summary = screen.getByRole('generic', { name: '平台使用与需求吞吐总览' });
    expect(within(summary).getAllByText('0')).toHaveLength(2);
    expect(screen.getByText('操作记录未配置，无法统计平台使用人数。')).toBeTruthy();
    expect(screen.queryByText('暂无数据')).toBeNull();
});

it('shows zero active users when the activity source is available', async () => {
    vi.mocked(request.get).mockResolvedValue({ data: { ...response, activeUsers: 0, total: { created: 0, completed: 0 } } });
    renderSection();
    await screen.findByText(response.activityNote);
    expect(within(screen.getByRole('generic', { name: '平台使用与需求吞吐总览' })).getAllByText('0')).toHaveLength(3);
    expect(screen.queryByText('不可用')).toBeNull();
});

it('renders loading skeletons without empty state or false zeroes until the API finishes', () => {
    vi.mocked(request.get).mockImplementation(() => new Promise(() => {}));
    const { container } = renderSection();
    expect(container.querySelector('[aria-busy="true"]')).toBeTruthy();
    expect(screen.getAllByTestId('gate-skeleton')).toHaveLength(3);
    expect(screen.queryByText('暂无数据')).toBeNull();
    expect(screen.queryByText('0')).toBeNull();
});

it('reports load failure and retries successfully without showing an empty table', async () => {
    vi.mocked(request.get).mockRejectedValueOnce(new Error('network down'));
    renderSection();
    expect(await screen.findByRole('alert')).toBeTruthy();
    expect(screen.queryByText('暂无数据')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '重试' }));
    await screen.findByText('7');
    expect(screen.queryByRole('alert')).toBeNull();
    expect(request.get).toHaveBeenCalledTimes(2);
});
