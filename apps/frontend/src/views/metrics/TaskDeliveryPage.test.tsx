import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { TaskDeliveryQuery } from '@/api/taskDeliveryApi';
import { TaskDeliveryPage } from './TaskDeliveryPage';

const queries: TaskDeliveryQuery[] = [];
const queryState = vi.hoisted(() => ({ phase: 'ready' as 'ready' | 'loading' | 'refreshing' | 'error' }));
beforeEach(() => { queryState.phase = 'ready'; });

vi.mock('@/api/taskDeliveryApi', () => ({
    useTaskDelivery: (query: TaskDeliveryQuery) => {
        queries.push(query);
        if (queryState.phase === 'loading' || queryState.phase === 'error') {
            return { isLoading: queryState.phase === 'loading', isFetching: queryState.phase === 'loading', isError: queryState.phase === 'error', data: undefined };
        }
        return {
            isLoading: false,
            isFetching: queryState.phase === 'refreshing',
            isError: false,
            data: {
                asOf: '2026-11-11',
                range: query.range,
                dimension: query.dimension,
                summary: { total: 46, scheduled: 37, scheduleRate: 0.8, onTime: 28, due: 32, onTimeRate: 0.875, overdueOpen: 1, unscheduled: 9 },
                groups: query.q ? [] : [{
                    key: 'ada', name: 'Ada', people: 1, total: 4, scheduled: 4, scheduleRate: 1, onTime: 2, due: 4, onTimeRate: 0.5, overdueOpen: 1, unscheduled: 0,
                    tasks: [{ id: 't1', title: '写方案', ownerName: 'Ada', role: '产品', business: '交易', requirementId: 'r1', requirementNo: 'REQ-1', requirementTitle: '钱包', start: '2026-11-01', due: '2026-11-08', done: '', status: '逾期未完成 · 已超 3 天', tone: 'danger' }],
                }],
            },
        };
    },
}));

vi.mock('@/api/parentBusinessApi', () => ({
    useBusinessTreeQuery: () => ({ data: { list: [] }, isLoading: false }),
    getSelectableBusinessTreeCascaderOptions: () => [{ value: 'space', label: '空间', nonSelectable: true, children: [
        { value: 'pay', label: '支付', children: [{ value: 'wallet', label: '钱包' }] },
        { value: 'spot', label: '现货' },
    ] }],
}));

vi.mock('@/components/BusinessLineMultiCascader', () => ({
    BusinessLineMultiCascader: ({ value = [], onChange, targetComponent }: {
        value?: string[];
        onChange: (value: string[]) => void;
        targetComponent: (props: object) => JSX.Element;
    }) => {
        const labels: Record<string, string> = { pay: '支付', wallet: '钱包', spot: '现货' };
        const toggle = (id: string) => onChange(value.includes(id) ? value.filter((item) => item !== id) : [...value, id]);
        return (
            <div>
                {targetComponent({ value, selectedOptions: value.map((id) => ({ value: id, label: labels[id] })), onClick: () => undefined, onRemove: () => undefined })}
                {Object.entries(labels).map(([id, label]) => <button key={id} type="button" onClick={() => toggle(id)}>切换{label}</button>)}
            </div>
        );
    },
}));

vi.mock('@/components/advanced-entity/ManagementDatePicker', () => ({
    ManagementDateRangePicker: ({ 'aria-label': label }: { 'aria-label': string }) => <input aria-label={label} />,
}));

function renderPage() {
    queries.length = 0;
    const client = new QueryClient();
    const page = () => <QueryClientProvider client={client}><TaskDeliveryPage /></QueryClientProvider>;
    const view = render(page());
    return { ...view, refresh: () => view.rerender(page()) };
}

describe('TaskDeliveryPage', () => {
    it('keeps the page structure while loading and replaces skeletons with real data', () => {
        queryState.phase = 'loading';
        const view = renderPage();
        expect(screen.getByRole('status').textContent).toBe('正在加载任务度量');
        expect(screen.getByRole('heading', { name: '任务概览' })).toBeTruthy();
        expect(screen.getByRole('heading', { name: '任务表现' })).toBeTruthy();
        expect(screen.getByLabelText('搜索人名')).toBeTruthy();
        expect(document.querySelectorAll('[data-dt-skeleton-row]')).toHaveLength(8);
        expect(screen.queryByText('暂无数据')).toBeNull();
        expect(screen.queryByText('0')).toBeNull();
        expect(screen.queryByText('88%')).toBeNull();

        queryState.phase = 'ready';
        view.refresh();
        expect(screen.queryByRole('status')).toBeNull();
        expect(document.querySelectorAll('[data-dt-skeleton-row]')).toHaveLength(0);
        expect(screen.getByText('88%')).toBeTruthy();
        expect(screen.getByText('Ada')).toBeTruthy();
    });

    it('retains data and expanded details while showing a small refresh indicator', () => {
        const view = renderPage();
        fireEvent.click(screen.getByText('Ada'));
        queryState.phase = 'refreshing';
        view.refresh();
        expect(screen.getByRole('status').textContent).toBe('更新中');
        expect(screen.getByText('88%')).toBeTruthy();
        expect(screen.getByText('写方案')).toBeTruthy();
        expect(document.querySelectorAll('[data-dt-skeleton-row]')).toHaveLength(0);
        expect(screen.queryByLabelText('正在刷新')).toBeNull();
    });

    it('exits the skeleton state on failure without showing empty results', () => {
        queryState.phase = 'loading';
        const view = renderPage();
        queryState.phase = 'error';
        view.refresh();
        expect(screen.getByText('任务度量加载失败')).toBeTruthy();
        expect(screen.queryByRole('status')).toBeNull();
        expect(document.querySelectorAll('[data-dt-skeleton-row]')).toHaveLength(0);
        expect(screen.queryByText('暂无数据')).toBeNull();
    });

    it('shows the summary cards and the worst-first group', () => {
        renderPage();
        expect(screen.getByText('88%')).toBeTruthy();
        expect(screen.getByText('按时完成 28 / 应完成 32')).toBeTruthy();
        expect(screen.getByText('已排期 37 / 任务总数 46')).toBeTruthy();
        const sortButton = screen.getByRole('columnheader', { name: '按时完成率' }).querySelector('button')!;
        expect(sortButton.getAttribute('aria-sort')).toBe('ascending');
        expect(screen.getByText('Ada')).toBeTruthy();
        expect(screen.getByText('2/4')).toBeTruthy();
        fireEvent.click(screen.getByText('Ada'));
        expect(screen.getByText('写方案').className).toContain('truncate');
        expect(screen.getByText('逾期未完成 · 已超 3 天').className).toContain('truncate');
        fireEvent.click(sortButton);
        expect(sortButton.getAttribute('aria-sort')).toBe('descending');
        fireEvent.click(screen.getByRole('button', { name: '按角色' }));
        expect(screen.getByText('1 人')).toBeTruthy();
    });

    it('shows the date range only for a custom range and sends it with the other filters', () => {
        renderPage();
        expect(screen.queryByLabelText('自定义时间范围')).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '自定义' }));
        expect(screen.getByLabelText('自定义时间范围')).toBeTruthy();
        const custom = queries[queries.length - 1];
        expect(custom.range).toBe('custom');
        expect(custom.from).toMatch(/^\d{4}-\d{2}-\d{2}$/);
        expect(custom.to).toMatch(/^\d{4}-\d{2}-\d{2}$/);

        fireEvent.click(screen.getByRole('button', { name: '切换支付' }));
        fireEvent.click(screen.getByRole('button', { name: '切换钱包' }));
        fireEvent.change(screen.getByLabelText('搜索人名'), { target: { value: 'Ad' } });
        fireEvent.click(screen.getByRole('button', { name: '按业务线' }));
        expect((screen.getByLabelText('搜索人名') as HTMLInputElement).value).toBe('Ad');
        expect(screen.getByRole('button', { name: '业务线' }).textContent).toContain('支付钱包');
        expect(queries[queries.length - 1]).toMatchObject({ range: 'custom', from: custom.from, to: custom.to, q: 'Ad', businessIds: ['pay', 'wallet'], dimension: 'biz' });
        expect(screen.getByText('没有符合筛选条件的任务')).toBeTruthy();

        fireEvent.click(screen.getByRole('button', { name: '近 30 天' }));
        expect(screen.queryByLabelText('自定义时间范围')).toBeNull();
    });

    it('clears child businesses together with a deselected parent and shows the overflow count', () => {
        renderPage();
        ['切换支付', '切换钱包', '切换现货'].forEach((name) => fireEvent.click(screen.getByRole('button', { name })));
        expect(screen.getByText('+1')).toBeTruthy();
        expect(queries[queries.length - 1].businessIds).toEqual(['pay', 'wallet', 'spot']);

        fireEvent.click(screen.getByRole('button', { name: '切换支付' }));
        expect(queries[queries.length - 1].businessIds).toEqual(['spot']);
        expect(screen.getByRole('button', { name: '业务线' }).textContent).toBe('现货');

        fireEvent.click(screen.getByRole('button', { name: '清除选择' }));
        expect(queries[queries.length - 1].businessIds).toEqual([]);
        expect(screen.getByRole('button', { name: '业务线' }).textContent).toContain('全部业务线');
    });
});
