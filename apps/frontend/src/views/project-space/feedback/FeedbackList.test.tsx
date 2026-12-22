import { useEffect } from 'react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, expect, it, vi } from 'vitest';
import { request } from '@/utils/request';
import type { LegacyEntityViewState } from '@/components/advanced-entity/LegacyEntityViewToolbar';
import { FeedbackList, FEEDBACK_DEFAULT_COLUMNS } from './FeedbackList';

const toolbar = vi.hoisted(() => ({ props: vi.fn() }));
vi.mock('@/utils/request', () => ({ request: { post: vi.fn(), get: vi.fn() } }));
vi.mock('@/ui', async () => ({ Tag: (await import('@/ui/Tag')).Tag }));
const state: LegacyEntityViewState = {
    view: { id: 'feedback_system_all', entity: 'feedbacks', name: '全部', visibility: 'space', isSystem: true, config: {} },
    config: { baseView: 'all', sort: [{ field: 'feedback_no', order: 'asc' }] },
    fields: [
        { key: 'feedback_no', label: '编号', type: 'text', operators: ['contains'], sortable: true },
        { key: 'title', label: '名称', type: 'text', operators: ['contains'], sortable: true },
        { key: 'list_state', label: '状态', type: 'enum', operators: ['eq'], groupable: true, options: [{ label: '已挂起', value: 'suspended' }] },
    ],
    columns: [
        { key: 'feedback_no', label: '编号', jsonPath: '$.feedbackNo' },
        { key: 'title', label: '名称', jsonPath: '$.title' },
        { key: 'list_state', label: '状态', jsonPath: '$.listState', dictKey: 'list_state' },
    ], isAdvanced: false,
};
// 共享筛选控件在自身套件覆盖；此处验证其状态边界到实际请求、表格出口及旧分组配置兼容。
vi.mock('@/components/advanced-entity/LegacyEntityViewToolbar', () => ({
    LegacyEntityViewToolbar: ({ onChange, leadingActions, systemViews, allowGrouping }: { allowGrouping?: boolean; onChange: (value: LegacyEntityViewState) => void; leadingActions: React.ReactNode; systemViews: LegacyEntityViewState['view'][] }) => {
        toolbar.props({ systemViews, allowGrouping });
        useEffect(() => { onChange(state); }, [onChange]);
        return <div>{systemViews.map((view) => <button key={view.id} role="tab" onClick={() => onChange({ ...state, view })}>{view.name}</button>)}{leadingActions}<button onClick={() => onChange({ ...state, config: { ...state.config, groupBy: ['list_state'] } })}>模拟旧分组配置</button></div>;
    },
}));

const groups = { groups: [{ key: 'list_state', value: 'suspended', count: 1 }], dicts: { list_state: { suspended: '已挂起' } } };
const row = { id: 'fb-1', feedbackNo: 'FB-1', title: '导出流水', listState: 'suspended' };
const list = { entity: 'feedback', items: [row], dicts: { list_state: { suspended: '已挂起' } }, pagination: { page: 1, pageSize: 20, total: 1, hasMore: false } };
function mount(refreshKey = 0, onOpen = vi.fn()) {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 } } });
    const component = (key: number) => <QueryClientProvider client={client}><FeedbackList spaceId="space-1" currentUserId="user-1" refreshKey={key} onOpen={onOpen} /></QueryClientProvider>;
    return { ...render(component(refreshKey)), component, onOpen };
}
beforeEach(() => {
    vi.resetAllMocks();
    vi.mocked(request.post).mockImplementation(async (url) => ({ data: url === '/api/query/groups' ? groups : list }));
});

it('offers 10, 20 and 50 rows and resets to page one when the page size changes', async () => {
    vi.mocked(request.post).mockResolvedValue({ data: { ...list, pagination: { ...list.pagination, total: 80 } } });
    mount();
    const size = await screen.findByRole('combobox', { name: '每页反馈数量' });
    // 与需求列表相同：总数在左，页码之后才是每页条数选择器。
    expect(screen.getByTestId('gate-pagination-next').compareDocumentPosition(size) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(within(size).getAllByRole('option').map((item) => (item as HTMLOptionElement).value).filter(Boolean)).toEqual(['10', '20', '50']);
    fireEvent.click(screen.getByTestId('gate-pagination-next'));
    await waitFor(() => expect(vi.mocked(request.post).mock.calls.some(([, body]) => JSON.stringify(body).includes('"page":2'))).toBe(true));
    fireEvent.change(await screen.findByRole('combobox', { name: '每页反馈数量' }), { target: { value: '50' } });
    await waitFor(() => {
        const calls = vi.mocked(request.post).mock.calls;
        expect(calls[calls.length - 1]?.[1]).toMatchObject({ page: 1, pageSize: 50 });
    });
});

it('renders dictionary values through DataTable and opens the selected feedback', async () => {
    const view = mount();
    const title = await screen.findByText('导出流水');
    const tr = title.closest('tr')!;
    expect(within(tr).getByText('已挂起')).toBeTruthy();
    fireEvent.click(title);
    expect(view.onOpen).toHaveBeenCalledWith('fb-1');
    fireEvent.click(screen.getByRole('tab', { name: /已挂起/ }));
    await waitFor(() => expect(vi.mocked(request.post).mock.calls.some(([url, body]) => url === '/api/query/search' && JSON.stringify(body).includes('suspended'))).toBe(true));
    expect(vi.mocked(request.post).mock.calls.filter(([url]) => url === '/api/query/groups')).toHaveLength(0);
});

it('ignores legacy grouping and keeps flat rows with ordinary pagination', async () => {
    mount();
    await screen.findByText('导出流水');
    expect(toolbar.props.mock.calls[toolbar.props.mock.calls.length - 1]?.[0].allowGrouping).toBe(false);
    fireEvent.click(screen.getByRole('button', { name: '模拟旧分组配置' }));
    expect(screen.getByText('导出流水')).toBeTruthy();
    expect(screen.queryByRole('button', { expanded: true })).toBeNull();
    expect(screen.getByRole('combobox', { name: '每页反馈数量' })).toBeTruthy();
    expect(vi.mocked(request.post).mock.calls.filter(([url]) => url === '/api/query/groups')).toHaveLength(0);
});

it('keeps existing rows during a write refresh without a skeleton or reset', async () => {
    const view = mount();
    await screen.findByText('导出流水');
    let resolve: (value: { data: typeof list }) => void = () => {};
    vi.mocked(request.post).mockImplementation((url) => url === '/api/query/search' ? new Promise((done) => { resolve = done; }) : Promise.resolve({ data: groups }));
    view.rerender(view.component(1));
    await waitFor(() => expect(vi.mocked(request.post).mock.calls.filter(([url]) => url === '/api/query/search').length).toBe(2));
    expect(screen.getByText('导出流水')).toBeTruthy();
    expect(screen.queryByTestId('gate-skeleton')).toBeNull();
    resolve({ data: { ...list, items: [{ ...row, title: '已更新流水' }] } });
    await screen.findByText('已更新流水');
});

it('distinguishes query errors from empty data and supports retry', async () => {
    vi.mocked(request.post).mockImplementation(async (url) => {
        if (url === '/api/query/search') throw new Error('测试失败');
        return { data: groups };
    });
    mount();
    await screen.findByText('反馈列表加载失败');
    expect(screen.queryByText('暂无数据')).toBeNull();
    vi.mocked(request.post).mockResolvedValue({ data: { ...list, items: [], pagination: { ...list.pagination, total: 0 } } });
    fireEvent.click(screen.getByRole('button', { name: '重试' }));
    await screen.findByText('暂无数据');
});

it.each([
    { kind: 'suggestion', stage: 'processing', stageLabel: '受理中', status: 'suspended', statusLabel: '已挂起' },
    { kind: 'issue', stage: 'pending_confirmation', stageLabel: '确认中', status: 'suspended', statusLabel: '已挂起' },
    { kind: 'issue', stage: 'processing', stageLabel: '受理中', status: 'processing', statusLabel: '受理中' },
    { kind: 'issue', stage: 'closed', stageLabel: '已关闭', status: 'closed', statusLabel: '已关闭' },
])('shows separate stage and state columns for $kind in $stage/$status and all current handlers', async ({ kind, stage, stageLabel, status, statusLabel }) => {
    const originalColumns = state.columns;
    const originalConfig = state.config;
    try {
        const expectedColumns = ['title', 'feedback_type', 'business_name', 'stage', 'list_state', 'current_assignees', 'updated_at'];
        const labels: Record<string, string> = { title: '名称', feedback_type: '单据类型', business_name: '业务线', stage: '当前阶段', list_state: '状态', current_assignees: '当前处理人', updated_at: '更新时间' };
        const paths: Record<string, string> = { feedback_type: 'feedbackType', business_name: 'businessName', list_state: 'listState', current_assignees: 'currentAssignees', updated_at: 'updatedAt' };
        state.columns = expectedColumns.map((key) => ({ key, label: labels[key], jsonPath: `$.${paths[key] ?? key}`, dictKey: ['feedback_type', 'stage', 'list_state'].includes(key) ? key : undefined }));
        state.config = { columns: { visible: FEEDBACK_DEFAULT_COLUMNS, order: FEEDBACK_DEFAULT_COLUMNS, widths: {} } };
        vi.mocked(request.post).mockResolvedValue({ data: { ...list,
            items: [{ ...row, businessName: '账户业务', currentAssignees: '处理人甲、处理人乙', stage, listState: status, feedbackType: kind, updatedAt: '2026-10-14' }],
            dicts: { stage: { [stage]: stageLabel }, list_state: { [status]: statusLabel }, feedback_type: { issue: '问题单', suggestion: '建议单' } },
        } });
        mount();
        const businessCell = await screen.findByRole('cell', { name: '账户业务' });
        const systemViews = toolbar.props.mock.calls[toolbar.props.mock.calls.length - 1]![0].systemViews as LegacyEntityViewState['view'][];
        for (const view of systemViews) expect(view.config.columns?.visible).toEqual(expectedColumns);
        expect(screen.getAllByRole('columnheader').map((cell) => cell.textContent)).toEqual(expectedColumns.map((key) => labels[key]));
        const cells = within(businessCell.closest('tr')!).getAllByRole('cell');
        expect(cells[3].textContent).toBe(stageLabel);
        expect(cells[4].textContent).toBe(statusLabel);
        expect(cells[4].querySelector('span')?.className).toContain('rounded-tag-pill');
        expect(screen.getByText('处理人甲、处理人乙')).toBeTruthy();
    } finally {
        state.columns = originalColumns; state.config = originalConfig;
    }
});
