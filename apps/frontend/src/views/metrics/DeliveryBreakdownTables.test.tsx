import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import { usePlatformUsageQuery, type BusinessDeliveryMetric, type MetricsFilter, type PlatformUsageResponse } from '@/api/metricsApi';
import { request } from '@/utils/request';
import { DeliveryBreakdownTables } from './DeliveryBreakdownTables';
import { PlatformUsageSection } from './PlatformUsageSection';

vi.mock('@/utils/request', () => ({ request: { get: vi.fn() } }));

const clients: QueryClient[] = [];
const metric = (businessId: string, businessName: string, days: number | null): BusinessDeliveryMetric => ({
    businessId, businessName, level: 'parent', total: 9, completed: 4,
    sampleCount: days == null ? 0 : 4, excludedCount: 0, avgDeliveryDays: days,
});
const businesses: BusinessDeliveryMetric[] = [
    metric('fast', '交易业务', 10),
    { ...metric('slow', '增长业务', 30), children: [
        { ...metric('child-fast', '快速子业务', 7), level: 'child', parentBusinessId: 'slow' },
        { ...metric('child-empty', '无样本子业务', null), level: 'child', parentBusinessId: 'slow' },
        { ...metric('child-slow', '缓慢子业务', 40), level: 'child', parentBusinessId: 'slow' },
    ] },
];
const throughput: PlatformUsageResponse = {
    filter: {}, activeUsers: 3, activityAvailable: true, activityNote: '实际操作人数',
    total: { created: 18, completed: 8 },
    byParentBusiness: [
        { businessId: 'fast', businessName: '交易业务', created: 18, completed: 6 },
        { businessId: 'slow', businessName: '增长业务', created: 0, completed: 2 },
    ],
    byBusiness: [
        { businessId: 'child-fast', businessName: '快速子业务', parentBusinessId: 'slow', created: 11, completed: 0 },
        { businessId: 'child-slow', businessName: '缓慢子业务', parentBusinessId: 'slow', created: 7, completed: 2 },
    ],
};

function businessRows() {
    return within(screen.getByRole('region', { name: '业务线交付周期列表' })).getAllByRole('row').slice(1);
}

function countCells(row: HTMLElement) {
    return within(row).getAllByRole('cell').slice(1, 3).map(cell => cell.textContent);
}

beforeEach(() => {
    vi.mocked(request.get).mockReset();
    vi.mocked(request.get).mockResolvedValue({ data: throughput });
});

afterEach(() => clients.splice(0).forEach(client => client.clear()));

it('adds throughput after business name by ID and preserves average-cycle sorting and drilldown', () => {
    const onSelect = vi.fn();
    render(<DeliveryBreakdownTables businesses={businesses} throughput={throughput} businessSelected={false} businessLoading={false} onSelect={onSelect} />);
    const region = screen.getByRole('region', { name: '业务线交付周期列表' });
    expect(within(region).getAllByRole('columnheader').map(header => header.textContent)).toEqual(['业务线', '创建需求数', '完成需求数', '平均周期', '相对基线', '状态']);
    const rows = businessRows();
    expect(within(rows[0]).getByRole('button', { name: '增长业务，查看交付周期有效样本' })).toBeTruthy();
    expect(countCells(rows[0])).toEqual(['0', '2']);
    expect(within(rows[0]).getAllByRole('cell')[3].textContent).toBe('30.00');
    expect(countCells(rows[1])).toEqual(['18', '6']);
    expect(within(rows[1]).getAllByRole('cell')[3].textContent).toBe('10.00');
    fireEvent.click(within(rows[0]).getByRole('button', { name: '增长业务，查看交付周期有效样本' }));
    expect(onSelect).toHaveBeenCalledWith('all', '增长业务 · 交付周期有效样本', 'slow');
});

it('shows second-level counts on expansion, preserving descending averages and missing values', () => {
    render(<DeliveryBreakdownTables businesses={businesses} throughput={throughput} businessSelected={false} businessLoading={false} onSelect={vi.fn()} />);
    fireEvent.click(screen.getByRole('button', { name: '展开 增长业务' }));
    const rows = businessRows();
    expect(rows).toHaveLength(5);
    expect(within(rows[1]).getByRole('button', { name: '缓慢子业务，查看交付周期有效样本' })).toBeTruthy();
    expect(countCells(rows[1])).toEqual(['7', '2']);
    expect(countCells(rows[2])).toEqual(['11', '0']);
    expect(countCells(rows[3])).toEqual(['—', '—']);
    expect((within(rows[3]).getByRole('button', { name: '无样本子业务，查看交付周期有效样本' }) as HTMLButtonElement).disabled).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: '收起 增长业务' }));
    expect(businessRows()).toHaveLength(2);
});

it('uses dashes while throughput is absent or loading without replacing cycle metrics with zeroes', () => {
    const { rerender } = render(<DeliveryBreakdownTables businesses={businesses} businessSelected={false} businessLoading={false} onSelect={vi.fn()} />);
    expect(countCells(businessRows()[0])).toEqual(['—', '—']);
    expect(within(businessRows()[0]).getByText('30.00')).toBeTruthy();
    rerender(<DeliveryBreakdownTables businesses={businesses} throughput={throughput} throughputLoading businessSelected={false} businessLoading={false} onSelect={vi.fn()} />);
    expect(countCells(businessRows()[0])).toEqual(['—', '—']);
});

it('explains the independent creation and completion date windows in column tooltips', () => {
    render(<DeliveryBreakdownTables businesses={businesses} throughput={throughput} businessSelected={false} businessLoading={false} onSelect={vi.fn()} />);
    fireEvent.focus(screen.getByRole('img', { name: '创建需求数计算逻辑' }));
    expect(screen.getByRole('tooltip').textContent).toContain('按需求创建时间');
    expect(screen.getByRole('tooltip').textContent).toContain('不受已完成/全部需求范围和异常排除影响');
    fireEvent.blur(screen.getByRole('img', { name: '创建需求数计算逻辑' }));
    fireEvent.focus(screen.getByRole('img', { name: '完成需求数计算逻辑' }));
    expect(screen.getByRole('tooltip').textContent).toContain('按需求完成时间');
});

function QueryTable({ filter }: { filter: MetricsFilter }) {
    const query = usePlatformUsageQuery(filter);
    return <>
        <PlatformUsageSection filter={filter} />
        <DeliveryBreakdownTables businesses={businesses} throughput={query.isError ? undefined : query.data} throughputLoading={query.isLoading} businessSelected={false} businessLoading={false} onSelect={vi.fn()} />
    </>;
}

function renderQueryTable(filter: MetricsFilter) {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    clients.push(client);
    const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
    return render(<QueryTable filter={filter} />, { wrapper });
}

it('shares the usage request and clears previous throughput immediately after date or scope changes', async () => {
    const filter = { spaceId: 'space-1', from: '2026-09-01', to: '2026-09-30' };
    const { rerender } = renderQueryTable(filter);
    await waitFor(() => expect(countCells(businessRows()[0])).toEqual(['0', '2']));
    expect(request.get).toHaveBeenCalledTimes(1);
    vi.mocked(request.get).mockImplementationOnce(() => new Promise(() => {}));
    rerender(<QueryTable filter={{ ...filter, spaceId: 'space-2', from: '2026-10-01', to: '2026-10-08' }} />);
    expect(countCells(businessRows()[0])).toEqual(['—', '—']);
    expect(countCells(businessRows()[1])).toEqual(['—', '—']);
    await waitFor(() => expect(request.get).toHaveBeenCalledWith('/api/metrics/platform-usage?spaceId=space-2&from=2026-10-01&to=2026-10-08', expect.any(Object)));
    expect(request.get).toHaveBeenCalledTimes(2);
});

it('keeps cycle rows and uses dashes when the throughput query fails', async () => {
    vi.mocked(request.get).mockRejectedValueOnce(new Error('usage down'));
    renderQueryTable({ spaceId: 'space-1' });
    await screen.findByRole('alert');
    expect(countCells(businessRows()[0])).toEqual(['—', '—']);
    expect(within(businessRows()[0]).getByText('30.00')).toBeTruthy();
    expect(request.get).toHaveBeenCalledTimes(1);
    fireEvent.click(screen.getByRole('button', { name: '重试' }));
    await waitFor(() => expect(countCells(businessRows()[0])).toEqual(['0', '2']));
});

const sortableBusinesses: BusinessDeliveryMetric[] = [
    { ...metric('alpha', '甲业务', 10), children: [
        { ...metric('child-zero', '零值子业务', 0), level: 'child', parentBusinessId: 'alpha' },
        { ...metric('child-high', '高值子业务', 30), level: 'child', parentBusinessId: 'alpha' },
        { ...metric('child-tie', '并列子业务', 10), level: 'child', parentBusinessId: 'alpha' },
        { ...metric('child-missing', '缺失子业务', null), level: 'child', parentBusinessId: 'alpha' },
    ] },
    metric('zero', '零值业务', 0),
    metric('beta', '乙业务', 30),
    metric('tie', '并列业务', 10),
    metric('missing', '缺失业务', null),
];
const sortableThroughput: PlatformUsageResponse = {
    ...throughput,
    byParentBusiness: [
        { businessId: 'alpha', businessName: '甲业务', created: 8, completed: 0 },
        { businessId: 'zero', businessName: '零值业务', created: 0, completed: 2 },
        { businessId: 'beta', businessName: '乙业务', created: 8, completed: 6 },
        { businessId: 'tie', businessName: '并列业务', created: 4, completed: 6 },
    ],
    byBusiness: [
        { businessId: 'child-zero', businessName: '零值子业务', parentBusinessId: 'alpha', created: 0, completed: 9 },
        { businessId: 'child-high', businessName: '高值子业务', parentBusinessId: 'alpha', created: 8, completed: 0 },
        { businessId: 'child-tie', businessName: '并列子业务', parentBusinessId: 'alpha', created: 8, completed: 5 },
    ],
};

function rowNames() {
    return businessRows().map(row => {
        const buttons = within(within(row).getAllByRole('cell')[0]).getAllByRole('button');
        return buttons[buttons.length - 1]?.textContent;
    });
}

function sortButton(label: string) {
    return within(screen.getByRole('region', { name: '业务线交付周期列表' })).getByRole('button', { name: label });
}

function sortState(label: string) {
    return sortButton(label).closest('th')?.getAttribute('aria-sort');
}

it('sorts all three numeric columns in both directions and supports keyboard activation without tooltip side effects', async () => {
    const user = userEvent.setup();
    render(<DeliveryBreakdownTables businesses={sortableBusinesses} throughput={sortableThroughput} businessSelected={false} businessLoading={false} onSelect={vi.fn()} />);
    expect(rowNames()).toEqual(['乙业务', '甲业务', '并列业务', '零值业务', '缺失业务']);
    expect(sortState('平均周期')).toBe('descending');
    expect(sortState('创建需求数')).toBe('none');
    expect(sortState('完成需求数')).toBe('none');

    await user.click(sortButton('创建需求数'));
    expect(rowNames()).toEqual(['甲业务', '乙业务', '并列业务', '零值业务', '缺失业务']);
    expect(businessRows().map(countCells)).toEqual([['8', '0'], ['8', '6'], ['4', '6'], ['0', '2'], ['—', '—']]);
    expect(sortState('创建需求数')).toBe('descending');
    expect(sortState('平均周期')).toBe('none');

    const hint = screen.getByRole('img', { name: '创建需求数计算逻辑' });
    expect(sortButton('创建需求数').contains(hint)).toBe(false);
    await user.click(hint);
    expect(sortState('创建需求数')).toBe('descending');
    expect(rowNames()).toEqual(['甲业务', '乙业务', '并列业务', '零值业务', '缺失业务']);

    sortButton('创建需求数').focus();
    await user.keyboard('{Enter}');
    expect(sortState('创建需求数')).toBe('ascending');
    expect(rowNames()).toEqual(['零值业务', '并列业务', '甲业务', '乙业务', '缺失业务']);

    await user.click(sortButton('完成需求数'));
    expect(sortState('完成需求数')).toBe('descending');
    expect(sortState('创建需求数')).toBe('none');
    expect(rowNames()).toEqual(['乙业务', '并列业务', '零值业务', '甲业务', '缺失业务']);
    await user.keyboard(' ');
    expect(sortState('完成需求数')).toBe('ascending');
    expect(rowNames()).toEqual(['甲业务', '零值业务', '乙业务', '并列业务', '缺失业务']);

    await user.click(sortButton('平均周期'));
    expect(rowNames()).toEqual(['乙业务', '甲业务', '并列业务', '零值业务', '缺失业务']);
    expect(sortState('平均周期')).toBe('descending');
    await user.click(sortButton('平均周期'));
    expect(rowNames()).toEqual(['零值业务', '甲业务', '并列业务', '乙业务', '缺失业务']);
    expect(sortState('平均周期')).toBe('ascending');
});

it('keeps expanded children with their parent while sorting siblings with zeroes, stable ties and missing values last', () => {
    render(<DeliveryBreakdownTables businesses={sortableBusinesses} throughput={sortableThroughput} businessSelected={false} businessLoading={false} onSelect={vi.fn()} />);
    fireEvent.click(screen.getByRole('button', { name: '展开 甲业务' }));
    expect(rowNames()).toEqual(['乙业务', '甲业务', '高值子业务', '并列子业务', '零值子业务', '缺失子业务', '并列业务', '零值业务', '缺失业务']);

    fireEvent.click(sortButton('创建需求数'));
    expect(rowNames()).toEqual(['甲业务', '高值子业务', '并列子业务', '零值子业务', '缺失子业务', '乙业务', '并列业务', '零值业务', '缺失业务']);
    expect(businessRows().slice(1, 5).map(countCells)).toEqual([['8', '0'], ['8', '5'], ['0', '9'], ['—', '—']]);
    fireEvent.click(sortButton('创建需求数'));
    expect(rowNames()).toEqual(['零值业务', '并列业务', '甲业务', '零值子业务', '高值子业务', '并列子业务', '缺失子业务', '乙业务', '缺失业务']);

    fireEvent.click(sortButton('完成需求数'));
    expect(rowNames()).toEqual(['乙业务', '并列业务', '零值业务', '甲业务', '零值子业务', '并列子业务', '高值子业务', '缺失子业务', '缺失业务']);
    fireEvent.click(sortButton('完成需求数'));
    expect(rowNames()).toEqual(['甲业务', '高值子业务', '并列子业务', '零值子业务', '缺失子业务', '零值业务', '乙业务', '并列业务', '缺失业务']);

    fireEvent.click(sortButton('平均周期'));
    fireEvent.click(sortButton('平均周期'));
    expect(rowNames()).toEqual(['零值业务', '甲业务', '零值子业务', '并列子业务', '高值子业务', '缺失子业务', '并列业务', '乙业务', '缺失业务']);
    expect(screen.getByRole('button', { name: '收起 甲业务' }).getAttribute('aria-expanded')).toBe('true');
    fireEvent.click(screen.getByRole('button', { name: '收起 甲业务' }));
    expect(rowNames()).toEqual(['零值业务', '甲业务', '并列业务', '乙业务', '缺失业务']);
});

it('leaves unavailable throughput as dashes and continues sorting delivery cycles during loading', () => {
    const props = { businesses: sortableBusinesses, businessSelected: false, businessLoading: false, onSelect: vi.fn() };
    const { rerender } = render(<DeliveryBreakdownTables {...props} throughput={sortableThroughput} />);
    fireEvent.click(sortButton('创建需求数'));
    rerender(<DeliveryBreakdownTables {...props} throughput={sortableThroughput} throughputLoading />);
    expect(businessRows().map(countCells)).toEqual(Array(5).fill(['—', '—']));
    expect(rowNames()).toEqual(['甲业务', '零值业务', '乙业务', '并列业务', '缺失业务']);
    fireEvent.click(sortButton('平均周期'));
    expect(rowNames()).toEqual(['乙业务', '甲业务', '并列业务', '零值业务', '缺失业务']);
    fireEvent.click(sortButton('平均周期'));
    expect(rowNames()).toEqual(['零值业务', '甲业务', '并列业务', '乙业务', '缺失业务']);
    rerender(<DeliveryBreakdownTables {...props} />);
    expect(businessRows().map(countCells)).toEqual(Array(5).fill(['—', '—']));
    expect(sortState('平均周期')).toBe('ascending');
    expect(rowNames()).toEqual(['零值业务', '甲业务', '并列业务', '乙业务', '缺失业务']);
});

it('opens the exact parent or child created/completed throughput rather than the one valid cycle sample', () => {
    const onSelect = vi.fn();
    const onSelectThroughput = vi.fn();
    const regressionBusinesses: BusinessDeliveryMetric[] = [{
        ...metric('parent-five', 'gateai01', 0.15), sampleCount: 1,
        children: [{ ...metric('child-five', 'gateai01-2', 0.15), sampleCount: 1, level: 'child', parentBusinessId: 'parent-five' }],
    }];
    const regressionThroughput: PlatformUsageResponse = {
        ...throughput, total: { created: 5, completed: 5 },
        byParentBusiness: [{ businessId: 'parent-five', businessName: 'gateai01', created: 5, completed: 5 }],
        byBusiness: [{ businessId: 'child-five', businessName: 'gateai01-2', parentBusinessId: 'parent-five', created: 5, completed: 5 }],
    };
    render(<DeliveryBreakdownTables businesses={regressionBusinesses} throughput={regressionThroughput} businessSelected={false} businessLoading={false} onSelect={onSelect} onSelectThroughput={onSelectThroughput} />);
    fireEvent.click(screen.getByRole('button', { name: 'gateai01 创建需求数 5，查看需求明细' }));
    expect(onSelectThroughput).toHaveBeenLastCalledWith('created', 'gateai01 · 创建需求', 'parent-five');
    fireEvent.click(screen.getByRole('button', { name: 'gateai01 完成需求数 5，查看需求明细' }));
    expect(onSelectThroughput).toHaveBeenLastCalledWith('completed', 'gateai01 · 完成需求', 'parent-five');
    expect(onSelect).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '展开 gateai01' }));
    fireEvent.click(screen.getByRole('button', { name: 'gateai01-2 创建需求数 5，查看需求明细' }));
    expect(onSelectThroughput).toHaveBeenLastCalledWith('created', 'gateai01-2 · 创建需求', 'child-five');
    fireEvent.click(screen.getByRole('button', { name: 'gateai01-2 完成需求数 5，查看需求明细' }));
    expect(onSelectThroughput).toHaveBeenLastCalledWith('completed', 'gateai01-2 · 完成需求', 'child-five');
    fireEvent.click(screen.getByRole('button', { name: 'gateai01-2 平均周期 0.15 天，查看交付周期有效样本' }));
    expect(onSelect).toHaveBeenLastCalledWith('all', 'gateai01-2 · 交付周期有效样本', 'child-five');
    const name = screen.getByRole('button', { name: 'gateai01-2，查看交付周期有效样本' });
    expect(name.getAttribute('title')).toContain('交付周期有效样本');
    fireEvent.click(name);
    expect(onSelect).toHaveBeenLastCalledWith('all', 'gateai01-2 · 交付周期有效样本', 'child-five');
});

it('allows real zero counts to open an empty detail list and leaves missing or loading counts unclickable', () => {
    const onSelectThroughput = vi.fn();
    const props = { businesses, businessSelected: false, businessLoading: false, onSelect: vi.fn(), onSelectThroughput };
    const { rerender } = render(<DeliveryBreakdownTables {...props} throughput={throughput} />);
    const zero = screen.getByRole('button', { name: '增长业务 创建需求数 0，查看需求明细' });
    expect((zero as HTMLButtonElement).disabled).toBe(false);
    fireEvent.click(zero);
    expect(onSelectThroughput).toHaveBeenLastCalledWith('created', '增长业务 · 创建需求', 'slow');
    fireEvent.click(screen.getByRole('button', { name: '展开 增长业务' }));
    const missingCells = within(businessRows()[3]).getAllByRole('cell');
    expect(missingCells.slice(1, 4).map(cell => within(cell).queryByRole('button'))).toEqual([null, null, null]);
    rerender(<DeliveryBreakdownTables {...props} throughput={throughput} throughputLoading />);
    expect(screen.queryByRole('button', { name: /查看需求明细/ })).toBeNull();
    expect(businessRows().map(countCells)).toEqual(Array(5).fill(['—', '—']));
    expect(screen.getByRole('button', { name: '增长业务 平均周期 30.00 天，查看交付周期有效样本' })).toBeTruthy();
});
