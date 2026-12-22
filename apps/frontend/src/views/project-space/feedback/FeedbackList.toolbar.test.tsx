import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router-dom';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, expect, it, vi } from 'vitest';
import { request } from '@/utils/request';
import type { EntityView } from '@/components/advanced-entity/advancedEntityTypes';
import { LegacyEntityViewToolbar } from '@/components/advanced-entity/LegacyEntityViewToolbar';
import { saveEntityListPreferences } from '@/components/advanced-entity/entityListPreferenceStorage';
import { FeedbackList } from './FeedbackList';

vi.mock('@/utils/request', () => ({ request: { get: vi.fn(), post: vi.fn() } }));
vi.mock('@/ui', async () => ({ Tag: (await import('@/ui/Tag')).Tag }));
vi.mock('@/components/advanced-entity/AdvancedFilterPopover', () => ({ AdvancedFilterPopover: () => null }));
vi.mock('@/components/advanced-entity/EntitySortPopover', () => ({ EntitySortPopover: () => null }));
vi.mock('@/components/advanced-entity/EntityGroupPopover', () => ({ EntityGroupPopover: () => <button>分组</button> }));
vi.mock('@/components/advanced-entity/SaveManagedEntityViewModal', () => ({ SaveManagedEntityViewModal: ({ trigger, open, onOpenChange }: any) => <><span onClick={() => onOpenChange(true)}>{trigger}</span>{open && <button>保存测试视图</button>}</> }));
// 只隔离标签控件，使用真实 LegacyEntityViewToolbar 的视图选择、配置和通知逻辑。
vi.mock('@/components/advanced-entity/EntityViewTabs', () => ({
    EntityViewTabs: ({ views, onChange, activeViewId }: { views: EntityView[]; activeViewId?: string; onChange: (id: string) => void }) => <div role="tablist">
        {views.map((view) => <button key={view.id} role="tab" aria-selected={view.id === activeViewId} onClick={() => onChange(view.id)}>{view.name}</button>)}
    </div>,
}));
beforeEach(() => {
    vi.resetAllMocks();
    localStorage.clear();
    vi.mocked(request.get).mockImplementation(async (url) => {
        if (url === '/api/query/schema') return { data: { entity: 'feedback', fieldGroups: [{ dataType: 'mixed', displayName: '反馈', fields: [
            { key: 'title', label: '名称', dataType: 'text', capability: { filterable: true, filterUIVisible: true, searchable: true, sortable: true, columnable: true, operators: [{ operator: 'contains' }] }, columnDisplay: { jsonPath: '$.title' } },
            { key: 'creator', label: '创建人', dataType: 'user', capability: { columnable: true }, columnDisplay: { jsonPath: '$.creator' } },
            { key: 'stage', label: '当前阶段', dataType: 'enum', capability: { columnable: true }, columnDisplay: { jsonPath: '$.stage', dictKey: 'stage' } },
            { key: 'list_state', label: '状态', dataType: 'enum', capability: { filterable: true, filterUIVisible: true, groupable: true, columnable: true, operators: [{ operator: 'equals' }] }, columnDisplay: { jsonPath: '$.listState', dictKey: 'list_state' } },
        ] }] } };
        return { data: { list: [], total: 0, items: [] } };
    });
    vi.mocked(request.post).mockImplementation(async (url, payload) => ({ data: url === '/api/query/views'
        ? { ...(payload as object), id: 'view-1', createdAt: 1, updatedAt: 1 }
        : url === '/api/query/groups'
        ? { groups: [{ key: 'list_state', value: 'suspended', count: 1 }], dicts: { list_state: { suspended: '已挂起' } } }
        : { entity: 'feedback', items: [{ id: 'fb-1', title: '导出流水', listState: 'suspended' }], dicts: { list_state: { suspended: '已挂起' } }, pagination: { page: 1, pageSize: 20, total: 1, hasMore: false } } }));
});

it('keeps status and search queries available without offering view saving', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 } } });
    render(<QueryClientProvider client={client}><MemoryRouter><FeedbackList spaceId="space-1" currentUserId="user-1" /></MemoryRouter></QueryClientProvider>);
    await screen.findByText('导出流水');
    expect(screen.queryByRole('button', { name: /存为视图/ })).toBeNull();
    expect(screen.queryByRole('button', { name: '分组' })).toBeNull();
    fireEvent.click(screen.getByRole('tab', { name: /已挂起/ }));
    const search = screen.getByRole('searchbox', { name: '搜索反馈' });
    fireEvent.change(search, { target: { value: '流水' } });
    fireEvent.keyDown(search, { key: 'Enter' });
    await waitFor(() => expect(vi.mocked(request.post).mock.calls.some(([url, body]) => url === '/api/query/search' && JSON.stringify(body).includes('suspended') && JSON.stringify(body).includes('流水'))).toBe(true));
    expect(screen.queryByRole('button', { name: /存为视图/ })).toBeNull();
    expect(screen.queryByRole('button', { name: '分组' })).toBeNull();
    expect(screen.queryByRole('button', { name: '保存测试视图' })).toBeNull();
    expect(vi.mocked(request.post).mock.calls.some(([url]) => url === '/api/query/views')).toBe(false);
});

it('preserves the shared toolbar default for pages that allow saving views', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 } } });
    const systemView: EntityView = { id: 'all', entity: 'feedbacks', name: '全部', visibility: 'space', isSystem: true, config: { baseView: 'all' } };
    render(<QueryClientProvider client={client}><MemoryRouter><LegacyEntityViewToolbar queryEntity="feedback" frontendEntity="feedbacks" systemViews={[systemView]} defaultViewId="all" context={{ spaceId: 'space-1', currentUserId: 'user-1' }} onChange={() => {}} /></MemoryRouter></QueryClientProvider>);
    fireEvent.click(await screen.findByRole('button', { name: /存为视图/ }));
    expect(screen.getByRole('button', { name: '保存测试视图' })).toBeTruthy();
    expect(screen.getByRole('button', { name: '分组' })).toBeTruthy();
});

it('shows status names without counts and selects the corresponding feedback query', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 } } });
    render(<QueryClientProvider client={client}><MemoryRouter><FeedbackList spaceId="space-1" currentUserId="user-1" /></MemoryRouter></QueryClientProvider>);
    await screen.findByText('导出流水');
    expect(screen.getAllByRole('tab').map((tab) => tab.textContent)).toEqual(['全部', '待受理', '受理中', '确认中', '审核中', '已挂起', '已关闭']);
    fireEvent.click(screen.getByRole('tab', { name: /已挂起/ }));
    await waitFor(() => expect(screen.getByRole('tab', { name: /已挂起/ }).getAttribute('aria-selected')).toBe('true'));
    await waitFor(() => expect(vi.mocked(request.post).mock.calls.some(([url, body]) => url === '/api/query/search' && JSON.stringify(body).includes('suspended'))).toBe(true));
    expect(vi.mocked(request.post).mock.calls.filter(([url]) => url === '/api/query/groups')).toHaveLength(0);
    expect(screen.getByRole('tab', { name: /已挂起/ }).getAttribute('aria-selected')).toBe('true');
});

it.each([
    { kind: 'suggestion', stage: 'processing', label: '受理中' },
    { kind: 'issue', stage: 'pending_confirmation', label: '确认中' },
])('keeps the $kind phase and status visible after restoring old six-column preferences', async ({ kind, stage, label }) => {
    const previousColumns = ['title', 'feedback_type', 'business_name', 'stage', 'current_assignees', 'updated_at'];
    saveEntityListPreferences({ entity: 'feedbacks', spaceId: 'space-1', currentUserId: 'user-1', viewId: 'feedback_system_all' }, {
        columns: { visible: previousColumns, order: previousColumns, widths: {} },
        filter: { type: 'group', logic: 'and', children: [{ type: 'condition', field: 'title', op: 'contains', value: '流水' }] },
        sort: [{ field: 'title', order: 'desc' }],
        groupBy: ['list_state'],
    });
    vi.mocked(request.post).mockResolvedValue({ data: {
        entity: 'feedback', items: [{ id: 'fb-1', title: '导出流水', feedbackType: kind, stage, listState: 'suspended' }],
        dicts: { stage: { [stage]: label }, list_state: { suspended: '已挂起' } },
        pagination: { page: 1, pageSize: 20, total: 1, hasMore: false },
    } });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 } } });
    render(<QueryClientProvider client={client}><MemoryRouter><FeedbackList spaceId="space-1" currentUserId="user-1" /></MemoryRouter></QueryClientProvider>);
    const title = await screen.findByText('导出流水');
    expect(screen.queryByRole('button', { name: '分组' })).toBeNull();
    expect(vi.mocked(request.post).mock.calls.some(([url]) => url === '/api/query/groups')).toBe(false);
    expect(screen.getAllByRole('columnheader').map((cell) => cell.textContent)).toEqual(['名称', '当前阶段', '状态']);
    const cells = within(title.closest('tr')!).getAllByRole('cell');
    expect(cells.map((cell) => cell.textContent)).toEqual(['导出流水', label, '已挂起']);
    expect(vi.mocked(request.post).mock.calls.some(([url, body]) => url === '/api/query/search'
        && JSON.stringify(body).includes('流水')
        && JSON.stringify(body).includes('"key":"title","direction":"desc"'))).toBe(true);
    for (const tab of screen.getAllByRole('tab')) {
        fireEvent.click(tab);
        await waitFor(() => expect(tab.getAttribute('aria-selected')).toBe('true'));
        expect(screen.getAllByRole('columnheader').map((cell) => cell.textContent)).toEqual(['名称', '当前阶段', '状态']);
    }
});


it('applies feedback columns locally, cancels drafts and restores them on remount without querying again', async () => {
    const mount = () => {
        const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 } } });
        return render(<QueryClientProvider client={client}><MemoryRouter><FeedbackList spaceId="space-1" currentUserId="user-1" /></MemoryRouter></QueryClientProvider>);
    };
    const page = mount();
    await screen.findByText('导出流水');
    const queryCount = () => vi.mocked(request.post).mock.calls.filter(([url]) => url === '/api/query/search').length;
    const count = queryCount();
    expect(screen.getAllByRole('columnheader').map(cell => cell.textContent)).toEqual(['名称', '当前阶段', '状态']);
    fireEvent.click(screen.getByRole('button', { name: '列配置' }));
    expect((screen.getByRole('checkbox', { name: '名称' }) as HTMLInputElement).disabled).toBe(true);
    fireEvent.click(screen.getByRole('checkbox', { name: '当前阶段' }));
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    expect(screen.getAllByRole('columnheader').map(cell => cell.textContent)).toContain('当前阶段');
    fireEvent.click(screen.getByRole('button', { name: '列配置' }));
    fireEvent.click(screen.getByRole('checkbox', { name: '当前阶段' }));
    fireEvent.click(screen.getByRole('button', { name: '应用' }));
    await waitFor(() => expect(screen.getAllByRole('columnheader').map(cell => cell.textContent)).toEqual(['名称', '状态']));
    expect(queryCount()).toBe(count);
    page.unmount();
    mount();
    await screen.findByText('导出流水');
    expect(screen.getAllByRole('columnheader').map(cell => cell.textContent)).toEqual(['名称', '状态']);
});
