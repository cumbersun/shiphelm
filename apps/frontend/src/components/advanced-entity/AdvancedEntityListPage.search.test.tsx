import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { MemoryRouter } from 'react-router-dom';
import { ThemeProvider } from '@gate/gate-ui';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { AdvancedEntityListPage } from './AdvancedEntityListPage';
import type { EntityListConfig, EntityQueryResponse } from './advancedEntityTypes';

const managed = vi.hoisted(() => ({ catalog: vi.fn(), spaces: vi.fn(), create: vi.fn(), search: vi.fn(), invalidate: vi.fn() }));
vi.mock('@/api/queryViewManagementApi', async (original) => ({ ...await original<object>(), fetchViewManagementCatalog: managed.catalog }));
vi.mock('@/api/spaceApi', async (original) => ({ ...await original<object>(), fetchSpaces: managed.spaces }));
vi.mock('@/views/project-space/requirementManagementQueryAdapter', async (original) => ({ ...await original<object>(), createAllQueryEntityViewStore: () => ({ create: managed.create }), searchQueryViewCollaborators: managed.search }));
vi.mock('./viewManagementCache', async (original) => ({ ...await original<object>(), invalidateViewManagement: managed.invalidate }));
// Configuration editing has its own suite; here retain the real save form and async lifecycle.
vi.mock('./ViewCreationConfigEditor', () => ({ ViewCreationConfigEditor: () => null }));

vi.mock('@gate/gate-ui', async (importOriginal) => ({
    ...await importOriginal<object>(), showNotification: vi.fn(),
}));
vi.unmock('@gate/popover');
// Isolate table layout; retain the production search, query effect and feedback.
vi.mock('antd', async (importOriginal) => ({
    ...await importOriginal<object>(),
    Table: ({ dataSource, columns }: { dataSource: Array<{ id: string; kind?: string; row?: { title: string } }>; columns: Array<{ key: string; fixed?: string; title: React.ReactNode; render?: (value: unknown, row: unknown) => React.ReactNode }> }) =>
        <div>{columns.map((column) => <div role="columnheader" data-fixed={column.fixed} key={column.key}>{column.title}</div>)}{dataSource.map((item) => <div key={item.id}>{item.kind === 'group' ? columns[0]?.render?.(undefined, item) : item.row?.title}</div>)}</div>,
}));

beforeEach(() => {
    managed.catalog.mockResolvedValue({ folders: [{ id: 'personal', name: '个人目录', scope: 'personal', parentId: '', canMaintain: true }], favorites: [], businesses: [], canCreateRoot: true, canCreateSpaceView: true });
    managed.spaces.mockResolvedValue({ list: [{ id: 'space-1', name: '当前空间' }] });
    managed.search.mockResolvedValue([]);
    managed.invalidate.mockReset().mockResolvedValue(undefined);
    managed.create.mockReset();
    localStorage.clear();
    sessionStorage.clear();
    vi.stubGlobal('matchMedia', vi.fn((media: string) => ({ matches: false, media,
        addListener: vi.fn(), removeListener: vi.fn(), addEventListener: vi.fn(), removeEventListener: vi.fn() })));
});
afterEach(() => vi.unstubAllGlobals());

type Row = { id: string; title: string };
const response = (title: string): EntityQueryResponse<Row> => ({ list: [{ id: title, title }], total: 1, page: 1, pageSize: 20 });
function mount(query: EntityListConfig<Row>['query'], columnKey = 'title', overrides: Partial<EntityListConfig<Row>> = {}) {
    const config: EntityListConfig<Row> = {
        entity: 'requirements', title: '需求', rowKey: 'id', defaultViewId: 'all', fields: [{ key: 'title', label: '需求名称', type: 'text', sortable: true, operators: ['contains', 'empty'] }],
        columns: [{ key: columnKey, sortField: 'title', label: '名称', render: (row) => row.title }],
        systemViews: [{ id: 'all', name: '全部', entity: 'requirements', visibility: 'space', isSystem: true,
            config: { sort: [{ field: 'title', order: 'asc' }] } }],
        query, getDetailPath: () => '/', groupingConfigurable: false, ...overrides,
    };
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <ThemeProvider><MemoryRouter initialEntries={['/list?spaceId=space-1']}><AdvancedEntityListPage spaceId="space-1" config={config} /></MemoryRouter></ThemeProvider>
    </QueryClientProvider>);
}

it('keeps clear usable during a request and ignores a late search response after clearing', async () => {
    let finishOld!: (value: EntityQueryResponse<Row>) => void;
    const query = vi.fn<EntityListConfig<Row>['query']>().mockImplementation(async (request) => {
        if (request.config.keyword === 'old') return new Promise((resolve) => { finishOld = resolve; });
        return response('全部需求');
    });
    mount(query);
    await screen.findByText('全部需求');
    expect(screen.getByPlaceholderText('搜索需求名称 / 编号')).toBeTruthy();
    expect(screen.queryByText(/找到 \d+ 条需求/)).toBeNull();
    fireEvent.change(screen.getByRole('searchbox'), { target: { value: 'old' } });
    fireEvent.keyDown(screen.getByRole('searchbox'), { key: 'Enter' });
    await waitFor(() => expect(finishOld).toBeTypeOf('function'));
    expect(screen.getByText('正在搜索…')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '清空搜索' }));
    await waitFor(() => expect(screen.queryByText('正在搜索…')).toBeNull());
    expect(screen.queryByText(/找到 \d+ 条需求/)).toBeNull();
    const lastRequest = query.mock.calls[query.mock.calls.length - 1][0];
    expect(lastRequest.config.keyword).toBe('');
    expect(lastRequest.config.sort).toEqual([{ field: 'title', order: 'asc' }]);
    expect(lastRequest.page).toBe(1);
    await act(async () => finishOld(response('过期搜索结果')));
    expect(screen.queryByText('过期搜索结果')).toBeNull();
    expect(screen.getByText('全部需求')).toBeTruthy();
});

it('preserves the keyword and existing rows on failure and retries the same search', async () => {
    let fail = true;
    const query = vi.fn<EntityListConfig<Row>['query']>().mockImplementation(async (request) => {
        if (!request.config.keyword) return response('原有需求');
        if (fail) throw new Error('搜索暂时不可用');
        return { ...response('匹配需求'), total: 0, list: [] };
    });
    mount(query);
    await screen.findByText('原有需求');
    fireEvent.change(screen.getByRole('searchbox'), { target: { value: '测试' } });
    fireEvent.keyDown(screen.getByRole('searchbox'), { key: 'Enter' });
    await screen.findByText('搜索失败，请重试');
    expect(screen.getByText('原有需求')).toBeTruthy();
    expect((screen.getByRole('searchbox') as HTMLInputElement).value).toBe('测试');
    fail = false;
    fireEvent.click(screen.getByRole('button', { name: '重试搜索' }));
    await screen.findByText('找到 0 条需求');
    expect(query.mock.calls[query.mock.calls.length - 1][0].config.keyword).toBe('测试');
});

it('sends only the committed Chinese keyword and does not duplicate Enter searches', async () => {
    const query = vi.fn<EntityListConfig<Row>['query']>().mockResolvedValue(response('需求记录'));
    mount(query);
    await screen.findByText('需求记录');
    query.mockClear();
    const input = screen.getByRole('searchbox');
    fireEvent.compositionStart(input);
    fireEvent.change(input, { target: { value: 'ce shi' } });
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 350)); });
    expect(query).not.toHaveBeenCalled();
    fireEvent.keyDown(input, { key: 'Enter', keyCode: 229, isComposing: true });
    expect(query).not.toHaveBeenCalled();
    fireEvent.change(input, { target: { value: '测试' } });
    fireEvent.compositionEnd(input);
    await waitFor(() => expect(query).toHaveBeenCalledTimes(1));
    expect(query.mock.calls[0][0].config.keyword).toBe('测试');
    query.mockClear();
    fireEvent.change(input, { target: { value: 'Workflow' } });
    fireEvent.keyDown(input, { key: 'Enter' });
    await waitFor(() => expect(query).toHaveBeenCalledTimes(1));
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 350)); });
    expect(query).toHaveBeenCalledTimes(1);
});


it('does not query while editing or clearing filter drafts; cancel retains applied results', async () => {
    const query = vi.fn<EntityListConfig<Row>['query']>().mockImplementation(async (request) =>
        response(request.config.filter ? '已筛选需求' : '全部需求'));
    mount(query);
    await screen.findByText('全部需求');
    fireEvent.click(screen.getByRole('button', { name: '筛选' }));
    fireEvent.click(screen.getByRole('button', { name: '添加筛选条件' }));
    fireEvent.change(screen.getByRole('textbox', { name: '需求名称目标值' }), { target: { value: 'Workflow' } });
    fireEvent.click(screen.getByRole('button', { name: '应用' }));
    await screen.findByText('已筛选需求');
    query.mockClear();
    expect(screen.queryByRole('dialog')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '筛选 (1)' }));
    expect(screen.getByRole('button', { name: '关闭' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '清空全部条件' }));
    expect(screen.getByText('已筛选需求')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    expect(query).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '筛选 (1)' }));
    fireEvent.click(screen.getByRole('button', { name: '清空全部条件' }));
    fireEvent.click(screen.getByRole('button', { name: '应用' }));
    await screen.findByText('全部需求');
    expect(query).toHaveBeenCalledTimes(1);
});

it('closes on apply, reports pending/error/retry when reopened, and cancels only the latest draft', async () => {
    let finish!: (value: EntityQueryResponse<Row>) => void;
    let reject!: (reason: Error) => void;
    const query = vi.fn<EntityListConfig<Row>['query']>().mockImplementation(async (request) => {
        if (!request.config.filter) return response('全部需求');
        return new Promise((resolve, fail) => { finish = resolve; reject = fail; });
    });
    mount(query);
    await screen.findByText('全部需求');
    fireEvent.click(screen.getByRole('button', { name: '筛选' }));
    fireEvent.click(screen.getByRole('button', { name: '添加筛选条件' }));
    const input = screen.getByRole('textbox', { name: '需求名称目标值' });
    fireEvent.change(input, { target: { value: 'A' } });
    expect(screen.queryByRole('group', { name: '已应用筛选条件' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '应用' }));
    await waitFor(() => expect(finish).toBeTypeOf('function'));
    expect(screen.queryByRole('dialog')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '筛选 (1)' }));
    expect(screen.getByRole('button', { name: '筛选 (1)' }).getAttribute('aria-busy')).toBe('true');
    expect(screen.getByRole('button', { name: '筛选 (1)' }).querySelector('.app-concentric-loading')).toBeTruthy();
    expect(screen.queryByText('筛选更新中…')).toBeNull();
    expect(within(screen.getByRole('dialog')).getByRole('status').textContent).toContain('更新中');
    expect(within(screen.getByRole('dialog')).getByRole('status').closest('.advanced-filter-heading')).toBeTruthy();
    const requests = query.mock.calls.length;
    fireEvent.click(screen.getByRole('button', { name: '应用' }));
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(query).toHaveBeenCalledTimes(requests);
    fireEvent.click(screen.getByRole('button', { name: '筛选 (1)' }));
    await act(async () => finish(response('A结果')));
    expect(screen.getByRole('button', { name: '筛选 (1)' }).hasAttribute('aria-busy')).toBe(false);
    expect(screen.getByRole('button', { name: '筛选 (1)' }).querySelector('.app-concentric-loading')).toBeNull();
    expect(screen.getByText('已应用 · 共 1 条需求').closest('.advanced-filter-heading')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '应用' }));
    expect(query).toHaveBeenCalledTimes(requests);
    expect(screen.queryByRole('dialog')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '筛选 (1)' }));
    fireEvent.change(screen.getByRole('textbox', { name: '需求名称目标值' }), { target: { value: 'B' } });
    expect(screen.getByRole('group', { name: '已应用筛选条件' }).textContent).toContain('A');
    expect(screen.getByRole('group', { name: '已应用筛选条件' }).textContent).not.toContain('B');
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    expect(screen.getByText('A结果')).toBeTruthy();
    expect(screen.queryByRole('button', { name: /展开全部/ })).toBeNull();
    expect(query).toHaveBeenCalledTimes(requests);
    fireEvent.click(screen.getByRole('button', { name: '编辑筛选：需求名称包含：A' }));
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('textbox', { name: '需求名称目标值' })));
    expect(query).toHaveBeenCalledTimes(requests);
    expect((screen.getByRole('textbox', { name: '需求名称目标值' }) as HTMLInputElement).value).toBe('A');
    fireEvent.change(screen.getByRole('textbox', { name: '需求名称目标值' }), { target: { value: 'B' } });
    fireEvent.click(screen.getByRole('button', { name: '应用' }));
    await waitFor(() => expect(query.mock.calls.length).toBe(requests + 1));
    await act(async () => reject(new Error('测试查询失败')));
    fireEvent.click(screen.getByRole('button', { name: '筛选 (1)' }));
    expect(screen.getByText('更新失败，当前列表尚未更新')).toBeTruthy();
    expect(screen.getByText('A结果')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '重试筛选查询' }));
    await waitFor(() => expect(query.mock.calls.length).toBe(requests + 2));
    expect(query.mock.lastCall?.[0].config.filter?.children[0]).toMatchObject({ value: 'B' });
    await act(async () => finish({ ...response('无结果'), list: [], total: 0 }));
    expect(screen.getByText('已应用 · 共 0 条需求')).toBeTruthy();
    expect(screen.getByRole('dialog')).toBeTruthy();
    fireEvent.change(screen.getByRole('textbox', { name: '需求名称目标值' }), { target: { value: 'C' } });
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    fireEvent.click(screen.getByRole('button', { name: '筛选 (1)' }));
    expect((screen.getByRole('textbox', { name: '需求名称目标值' }) as HTMLInputElement).value).toBe('B');
});

it('keeps failure feedback and retry available after closing the filter editor', async () => {
    let fail = true;
    const query = vi.fn<EntityListConfig<Row>['query']>().mockImplementation(async (request) => {
        if (request.config.filter && fail) throw new Error('暂时失败');
        return response(request.config.filter ? '重试成功' : '全部需求');
    });
    mount(query);
    await screen.findByText('全部需求');
    fireEvent.click(screen.getByRole('button', { name: '筛选' }));
    fireEvent.click(screen.getByRole('button', { name: '添加筛选条件' }));
    fireEvent.change(screen.getByRole('textbox', { name: '需求名称目标值' }), { target: { value: 'A' } });
    fireEvent.click(screen.getByRole('button', { name: '应用' }));
    await screen.findByText('更新失败，当前列表尚未更新');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(screen.getByText('更新失败，当前列表尚未更新')).toBeTruthy();
    expect(screen.getByRole('group', { name: '已应用筛选条件' }).textContent).toContain('A');
    fail = false;
    fireEvent.click(screen.getByRole('button', { name: '重试筛选查询' }));
    await screen.findByText('重试成功');
    expect(screen.queryByText('更新失败，当前列表尚未更新')).toBeNull();
});


it('queries sorting only on apply, preserves search, closes immediately and retries failed ordering', async () => {
    let finish!: (value: EntityQueryResponse<Row>) => void;
    let fail!: (error: Error) => void;
    const query = vi.fn<EntityListConfig<Row>['query']>().mockResolvedValue(response('原有需求'));
    mount(query, 'displayTitle');
    await screen.findByText('原有需求');
    expect(screen.getByRole('img', { name: '名称：升序' })).toBeTruthy();
    fireEvent.change(screen.getByRole('searchbox'), { target: { value: '标题' } });
    fireEvent.keyDown(screen.getByRole('searchbox'), { key: 'Enter' });
    await screen.findByText('找到 1 条需求');
    query.mockClear();
    fireEvent.click(screen.getByRole('button', { name: '排序 (1)' }));
    fireEvent.click(screen.getByRole('radio', { name: '降序' }));
    expect(query).not.toHaveBeenCalled();
    expect(screen.getByRole('img', { name: '名称：升序' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    fireEvent.click(screen.getByRole('button', { name: '排序 (1)' }));
    expect(screen.getByRole('radio', { name: '升序' }).getAttribute('aria-checked')).toBe('true');
    fireEvent.click(screen.getByRole('radio', { name: '降序' }));
    query.mockImplementationOnce(() => new Promise((resolve, reject) => { finish = resolve; fail = reject; }));
    fireEvent.click(screen.getByRole('button', { name: '应用' }));
    await waitFor(() => expect(query).toHaveBeenCalledTimes(1));
    expect(screen.getByRole('img', { name: '名称：升序' })).toBeTruthy();
    expect(query.mock.calls[0][0].config.keyword).toBe('标题');
    expect(query.mock.calls[0][0].config.sort).toEqual([{ field: 'title', order: 'desc' }]);
    expect(query.mock.calls[0][0].page).toBe(1);
    expect(screen.queryByTestId('entity-sort-panel')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '排序 (1)' }));
    expect(screen.getByRole('button', { name: '排序 (1)' }).getAttribute('aria-busy')).toBe('true');
    expect(screen.getByRole('button', { name: '排序 (1)' }).querySelector('.app-concentric-loading')).toBeTruthy();
    fireEvent.click(within(screen.getByTestId('entity-sort-panel')).getByRole('button', { name: '应用' }));
    expect(screen.queryByRole('dialog')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '排序 (1)' }));
    expect(query).toHaveBeenCalledTimes(1);
    await act(async () => fail(new Error('排序查询失败')));
    expect(screen.getByRole('button', { name: '排序 (1)' }).hasAttribute('aria-busy')).toBe(false);
    expect(screen.getByRole('button', { name: '排序 (1)' }).querySelector('.app-concentric-loading')).toBeNull();
    expect(await screen.findByText('更新失败，当前列表尚未更新')).toBeTruthy();
    expect(screen.getByRole('img', { name: '名称：升序' })).toBeTruthy();
    expect(screen.getByText('原有需求')).toBeTruthy();
    query.mockImplementationOnce(() => new Promise((resolve) => { finish = resolve; }));
    fireEvent.click(screen.getByRole('button', { name: '重试排序查询' }));
    await waitFor(() => expect(query).toHaveBeenCalledTimes(2));
    expect(screen.getByRole('button', { name: '排序 (1)' }).getAttribute('aria-busy')).toBe('true');
    expect(query.mock.calls[1][0].config.sort).toEqual([{ field: 'title', order: 'desc' }]);
    await act(async () => finish(response('已排序需求')));
    expect(await screen.findByText('已应用 · 共 1 条记录')).toBeTruthy();
    expect(screen.getByRole('button', { name: '排序 (1)' }).hasAttribute('aria-busy')).toBe(false);
    expect(screen.getByRole('button', { name: '排序 (1)' }).querySelector('.app-concentric-loading')).toBeNull();
    expect(screen.getByRole('img', { name: '名称：降序' })).toBeTruthy();
    expect(screen.queryByRole('img', { name: '名称：升序' })).toBeNull();
    expect(screen.getByTestId('entity-sort-panel')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '应用' }));
    expect(query).toHaveBeenCalledTimes(2);
});


it('clears applied filters immediately, preserves search and sort, restores focus and retries a failed clear', async () => {
    let failClear = false;
    const query = vi.fn<EntityListConfig<Row>['query']>().mockImplementation(async (request) => {
        if (!request.config.filter && failClear) throw new Error('清空后查询失败');
        return response(request.config.filter ? '筛选结果' : '未筛选结果');
    });
    mount(query);
    await screen.findByText('未筛选结果');
    fireEvent.change(screen.getByRole('searchbox'), { target: { value: 'work' } });
    fireEvent.keyDown(screen.getByRole('searchbox'), { key: 'Enter' });
    await screen.findByText('找到 1 条需求');
    fireEvent.click(screen.getByRole('button', { name: '筛选' }));
    fireEvent.click(screen.getByRole('button', { name: '添加筛选条件' }));
    fireEvent.change(screen.getByRole('textbox', { name: '需求名称目标值' }), { target: { value: 'A' } });
    fireEvent.click(screen.getByRole('button', { name: '应用' }));
    await screen.findByText('筛选结果');
    expect(screen.queryByRole('dialog')).toBeNull();
    query.mockClear();
    failClear = true;
    fireEvent.click(screen.getByRole('button', { name: '清空筛选条件' }));
    await screen.findByRole('button', { name: '重试筛选查询' });
    expect(query).toHaveBeenCalledTimes(1);
    expect(query.mock.lastCall?.[0]).toMatchObject({ page: 1, config: {
        keyword: 'work', sort: [{ field: 'title', order: 'asc' }],
    } });
    expect(query.mock.lastCall?.[0].config.filter).toBeUndefined();
    expect(screen.queryByRole('group', { name: '已应用筛选条件' })).toBeNull();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: '筛选' }));
    expect(screen.getByText('筛选结果')).toBeTruthy();
    failClear = false;
    fireEvent.click(screen.getByRole('button', { name: '重试筛选查询' }));
    await screen.findByText('未筛选结果');
    fireEvent.click(screen.getByRole('button', { name: '筛选' }));
    expect(screen.queryByRole('textbox', { name: '需求名称目标值' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '关闭' }));
    expect(query).toHaveBeenCalledTimes(2);
});


it('groups only on apply, preserves the query context, retries failures and clears back to the flat list', async () => {
    let resolveGroups!: (value: { groups: Array<{ key: string; value: string; count: number }> }) => void;
    let rejectGroups!: (error: Error) => void;
    const queryGroups = vi.fn<NonNullable<EntityListConfig<Row>['queryGroups']>>().mockImplementation(() => new Promise((resolve, reject) => {
        resolveGroups = resolve; rejectGroups = reject;
    }));
    const query = vi.fn<EntityListConfig<Row>['query']>().mockImplementation(async (request) => response(request.groupPath?.length ? '组内需求' : '平铺需求'));
    mount(query, 'title', { groupingConfigurable: true, queryGroups,
        fields: [{ key: 'title', label: '需求名称', type: 'text', sortable: true, groupable: true, operators: ['contains', 'empty'] }],
    });
    await screen.findByText('平铺需求');
    fireEvent.change(screen.getByRole('searchbox'), { target: { value: 'work' } });
    fireEvent.keyDown(screen.getByRole('searchbox'), { key: 'Enter' });
    await screen.findByText('找到 1 条需求');
    fireEvent.click(screen.getByRole('button', { name: '分组' }));
    fireEvent.click(screen.getByRole('button', { name: '添加分组' }));
    fireEvent.click(screen.getByRole('textbox', { name: '第 1 级分组字段' }));
    fireEvent.click(await screen.findByRole('option', { name: '需求名称' }));
    expect(queryGroups).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    expect(queryGroups).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '分组' }));
    expect(screen.queryByRole('textbox', { name: '第 1 级分组字段' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '添加分组' }));
    fireEvent.click(screen.getByRole('textbox', { name: '第 1 级分组字段' }));
    fireEvent.click(await screen.findByRole('option', { name: '需求名称' }));
    fireEvent.click(screen.getByRole('button', { name: '应用' }));
    await waitFor(() => expect(queryGroups).toHaveBeenCalledTimes(1));
    expect(queryGroups.mock.lastCall?.[0].groupMode).toBe('combination');
    expect(queryGroups.mock.lastCall?.[0].config).toMatchObject({ keyword: 'work', sort: [{ field: 'title', order: 'asc' }], groupBy: ['title'] });
    expect(screen.getByRole('button', { name: '分组 (1)' }).getAttribute('aria-busy')).toBe('true');
    expect(screen.queryByRole('dialog')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '分组 (1)' }));
    fireEvent.click(screen.getByRole('button', { name: '应用' }));
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(queryGroups).toHaveBeenCalledTimes(1);
    fireEvent.click(screen.getByRole('button', { name: '分组 (1)' }));
    await act(async () => rejectGroups(new Error('测试分组失败')));
    fireEvent.click(await screen.findByRole('button', { name: '重试分组查询' }));
    await waitFor(() => expect(queryGroups).toHaveBeenCalledTimes(2));
    await act(async () => resolveGroups({ groups: [{ key: 'title', value: '分组值', count: 1 }] }));
    await screen.findByText('组内需求');
    expect(screen.getByRole('dialog', { name: '设置分组' })).toBeTruthy();
    expect(screen.getByRole('button', { name: '分组 (1)' }).hasAttribute('aria-busy')).toBe(false);
    expect(query.mock.lastCall?.[0].groupPath).toEqual([{ key: 'title', value: '分组值' }]);
    expect(query.mock.lastCall?.[0].groupMode).toBe('combination');
    fireEvent.click(screen.getByRole('button', { name: '清空全部条件' }));
    expect(screen.getByText('组内需求')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '应用' }));
    await screen.findByText('平铺需求');
    expect(query.mock.lastCall?.[0].config).toMatchObject({ keyword: 'work', sort: [{ field: 'title', order: 'asc' }] });
    expect(query.mock.lastCall?.[0].config.groupBy).toBeUndefined();
    expect(query.mock.lastCall?.[0].page).toBe(1);
    expect(screen.queryByRole('dialog', { name: '设置分组' })).toBeNull();
});

it('applies column layout without cancelling an in-flight search or querying again', async () => {
    let finish!: (value: EntityQueryResponse<Row>) => void;
    const query = vi.fn<EntityListConfig<Row>['query']>().mockImplementation(async (request) => {
        if (request.config.keyword === '保留') return new Promise((resolve) => { finish = resolve; });
        return response('原有列表');
    });
    mount(query, 'title', { columns: [{ key: 'title', label: '名称' }, { key: 'id', label: '编号' }] });
    await screen.findByText('原有列表');
    fireEvent.change(screen.getByRole('searchbox'), { target: { value: '保留' } });
    fireEvent.keyDown(screen.getByRole('searchbox'), { key: 'Enter' });
    await waitFor(() => expect(finish).toBeTypeOf('function'));
    const calls = query.mock.calls.length;
    fireEvent.click(screen.getByRole('button', { name: '列配置' }));
    fireEvent.click(screen.getByRole('checkbox', { name: '编号' }));
    expect(screen.getByRole('columnheader', { name: '编号' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '应用' }));
    expect(screen.queryByRole('columnheader', { name: '编号' })).toBeNull();
    expect(screen.queryByRole('dialog', { name: '设置显示列' })).toBeNull();
    expect(query).toHaveBeenCalledTimes(calls);
    await act(async () => finish(response('新搜索结果')));
    await screen.findByText('新搜索结果');
    expect(query).toHaveBeenCalledTimes(calls);
    expect(query.mock.lastCall?.[0].config.sort).toEqual([{ field: 'title', order: 'asc' }]);
    expect((screen.getByPlaceholderText('搜索需求名称 / 编号') as HTMLInputElement).value).toBe('保留');
});

it('keeps the current page when applying columns', async () => {
    const query = vi.fn<EntityListConfig<Row>['query']>().mockImplementation(async (request) => ({
        ...response(`第${request.page}页记录`), page: request.page ?? 1, total: 60,
    }));
    mount(query, 'title', { columns: [{ key: 'title', label: '名称' }, { key: 'id', label: '编号' }] });
    await screen.findByText('第1页记录');
    fireEvent.click(screen.getByRole('button', { name: '2' }));
    await screen.findByText('第2页记录');
    const calls = query.mock.calls.length;
    fireEvent.click(screen.getByRole('button', { name: '列配置' }));
    fireEvent.click(screen.getByRole('checkbox', { name: '编号' }));
    fireEvent.click(screen.getByRole('button', { name: '应用' }));
    expect(screen.getByText('第2页记录')).toBeTruthy();
    expect(query).toHaveBeenCalledTimes(calls);
    expect(screen.getByRole('button', { name: '2' }).getAttribute('data-active')).toBe('true');
});

it('uses compact page numbers on narrow screens without losing navigation', async () => {
    vi.stubGlobal('matchMedia', vi.fn((media: string) => ({ matches: media === '(max-width: 768px)', media,
        addListener: vi.fn(), removeListener: vi.fn(), addEventListener: vi.fn(), removeEventListener: vi.fn() })));
    const query = vi.fn<EntityListConfig<Row>['query']>().mockImplementation(async (request) => ({
        ...response(`第${request.page}页记录`), page: request.page ?? 1, total: 600,
    }));
    mount(query);
    await screen.findByText('第1页记录');
    expect(screen.queryByRole('button', { name: '5' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '2' }));
    await screen.findByText('第2页记录');
    expect(query.mock.lastCall?.[0].page).toBe(2);
    expect(screen.getByRole('button', { name: '30' })).toBeTruthy();
});

it('preserves collapsed groups and loaded leaf rows when applying columns', async () => {
    const query = vi.fn<EntityListConfig<Row>['query']>().mockResolvedValue(response('缓存组内需求'));
    const queryGroups = vi.fn<NonNullable<EntityListConfig<Row>['queryGroups']>>().mockResolvedValue({ groups: [{ key: 'title', value: '测试分组', count: 1 }] });
    mount(query, 'title', { groupingConfigurable: true, queryGroups,
        fields: [{ key: 'title', label: '需求名称', type: 'text', groupable: true, operators: ['contains'] }],
        columns: [{ key: 'title', label: '名称' }, { key: 'id', label: '编号' }],
        systemViews: [{ id: 'all', name: '全部', entity: 'requirements', visibility: 'space', isSystem: true, config: { groupBy: ['title'] } }],
    });
    await screen.findByText('缓存组内需求');
    const group = screen.getByRole('button', { name: /测试分组\s*1/ });
    fireEvent.click(group);
    expect(group.getAttribute('aria-expanded')).toBe('false');
    expect(screen.queryByText('缓存组内需求')).toBeNull();
    const calls = query.mock.calls.length;
    const groupCalls = queryGroups.mock.calls.length;
    fireEvent.click(screen.getByRole('button', { name: '列配置' }));
    fireEvent.click(screen.getByRole('checkbox', { name: '编号' }));
    fireEvent.click(screen.getByRole('button', { name: '应用' }));
    expect(screen.getByRole('button', { name: /测试分组\s*1/ }).getAttribute('aria-expanded')).toBe('false');
    expect(screen.queryByRole('dialog')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: /测试分组\s*1/ }));
    expect(await screen.findByText('缓存组内需求')).toBeTruthy();
    expect(query).toHaveBeenCalledTimes(calls);
    expect(queryGroups).toHaveBeenCalledTimes(groupCalls);
});

it('saves only applied configuration, keeps failed drafts, and does not retry creation after refresh failure', async () => {
    const created = { id: 'saved-view', name: '保存验证', entity: 'requirements' as const, visibility: 'space' as const,
        config: { sort: [{ field: 'title', order: 'asc' as const }] } };
    const create = managed.create.mockRejectedValueOnce(new Error('保存服务不可用')).mockResolvedValue(created);
    managed.invalidate.mockRejectedValueOnce(new Error('刷新不可用'));
    const fetch = vi.fn().mockResolvedValueOnce([]).mockRejectedValue(new Error('刷新不可用'));
    mount(async () => response('列表内容'), 'title', { allowSaveSystemViews: true,
        views: { fetch, create, update: vi.fn(), delete: vi.fn() } });
    await screen.findByText('列表内容');
    fireEvent.change(screen.getByRole('searchbox'), { target: { value: '不保存的搜索词' } });
    fireEvent.keyDown(screen.getByRole('searchbox'), { key: 'Enter' });
    fireEvent.click(screen.getByRole('button', { name: '存为视图' }));
    await waitFor(() => expect((screen.getByLabelText('所属文件夹') as HTMLInputElement).value).toBe('个人目录'));
    fireEvent.change(screen.getByRole('textbox', { name: '视图名称' }), { target: { value: '保存验证' } });
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    await screen.findByText('保存服务不可用');
    expect(screen.getByDisplayValue('保存验证')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '重试保存' }));
    await waitFor(() => expect(screen.queryByRole('dialog', { name: '存为视图' })).toBeNull());
    expect(create).toHaveBeenCalledTimes(2);
    expect(managed.invalidate).toHaveBeenCalledTimes(1);
    expect(create.mock.calls[1][0].config.keyword).toBeUndefined();
    expect(create.mock.calls[1][0].config.sort).toEqual([{ field: 'title', order: 'asc' }]);
    expect(screen.queryByText('重试保存')).toBeNull();
});


it('applies fixed column layout without querying and supports explicit unpin-all', async () => {
    const query = vi.fn<EntityListConfig<Row>['query']>().mockResolvedValue(response('固定列测试'));
    mount(query, 'title', { columns: [{ key: 'title', label: '名称', fixed: 'left' }, { key: 'status', label: '状态' }] });
    await screen.findByText('固定列测试'); query.mockClear();
    expect(screen.getByRole('columnheader', { name: /名称/ }).getAttribute('data-fixed')).toBe('left');
    fireEvent.click(screen.getByRole('button', { name: '列配置' }));
    fireEvent.click(screen.getByRole('button', { name: '固定到左侧状态' }));
    expect(screen.getByRole('columnheader', { name: '状态' }).hasAttribute('data-fixed')).toBe(false);
    fireEvent.click(screen.getByRole('button', { name: '应用' }));
    expect(screen.getByRole('columnheader', { name: '状态' }).getAttribute('data-fixed')).toBe('left');
    fireEvent.click(screen.getByRole('button', { name: '列配置' }));
    fireEvent.click(screen.getByRole('button', { name: '取消固定名称' }));
    fireEvent.click(screen.getByRole('button', { name: '取消固定状态' }));
    fireEvent.click(screen.getByRole('button', { name: '应用' }));
    expect(screen.getAllByRole('columnheader').every((item) => !item.hasAttribute('data-fixed'))).toBe(true);
    expect(query).not.toHaveBeenCalled();
});

it('does not show sort loading for the initial query, search, pagination, or a later search after sorting', async () => {
    let finish!: (value: EntityQueryResponse<Row>) => void;
    const query = vi.fn<EntityListConfig<Row>['query']>().mockImplementation(() => new Promise((resolve) => { finish = resolve; }));
    mount(query);
    await waitFor(() => expect(query).toHaveBeenCalled());
    const sort = () => screen.getByRole('button', { name: '排序 (1)' });
    expect(sort().hasAttribute('aria-busy')).toBe(false);
    await act(async () => finish({ ...response('初始需求'), total: 60 }));
    fireEvent.click(screen.getByRole('button', { name: '2' }));
    await waitFor(() => expect(query.mock.lastCall?.[0].page).toBe(2));
    expect(sort().hasAttribute('aria-busy')).toBe(false);
    await act(async () => finish({ ...response('第二页'), total: 60, page: 2 }));
    fireEvent.click(sort()); fireEvent.click(screen.getByRole('radio', { name: '降序' }));
    fireEvent.click(screen.getByRole('button', { name: '应用' }));
    await waitFor(() => expect(sort().getAttribute('aria-busy')).toBe('true'));
    await act(async () => finish(response('排序完成')));
    expect(screen.queryByRole('dialog')).toBeNull();
    fireEvent.change(screen.getByRole('searchbox'), { target: { value: '新搜索' } });
    expect(sort().hasAttribute('aria-busy')).toBe(false);
    fireEvent.keyDown(screen.getByRole('searchbox'), { key: 'Enter' });
    await waitFor(() => expect(query.mock.lastCall?.[0].config.keyword).toBe('新搜索'));
    expect(sort().hasAttribute('aria-busy')).toBe(false);
    await act(async () => finish(response('搜索完成')));
});

it.each(['排序 (1)', '分组', '列配置'])('dismisses %s summary on close without losing focus or a fresh hover', async (name) => {
    const user = (await import('@testing-library/user-event')).default.setup();
    mount(async () => response('记录'), 'title', { groupingConfigurable: true,
        fields: [{ key: 'title', label: '需求名称', type: 'text', sortable: true, groupable: true, operators: ['contains'] }] });
    await screen.findByText('记录');
    const trigger = screen.getByRole('button', { name });
    await user.hover(trigger);
    if (name === '分组') expect(screen.queryByRole('tooltip')).toBeNull();
    else expect(await screen.findByRole('tooltip')).toBeTruthy();
    await user.click(trigger); await waitFor(() => expect(screen.queryByRole('tooltip')).toBeNull());
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(document.activeElement).toBe(trigger);
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 320)); });
    expect(screen.queryByRole('tooltip')).toBeNull();
    await user.unhover(trigger); await user.hover(trigger);
    if (name === '分组') expect(screen.queryByRole('tooltip')).toBeNull();
    else expect(await screen.findByRole('tooltip')).toBeTruthy();
    await user.unhover(trigger);
});

it('retains the save-view trigger label and spinner while blocking duplicate submissions', async () => {
    let finish!: (value: unknown) => void;
    const create = managed.create.mockImplementation(() => new Promise((resolve) => { finish = resolve; }));
    mount(async () => response('列表'), 'title', { allowSaveSystemViews: true,
        views: { fetch: vi.fn().mockResolvedValue([]), create, update: vi.fn(), delete: vi.fn() } });
    await screen.findByText('列表');
    fireEvent.click(screen.getByRole('button', { name: '存为视图' }));
    await waitFor(() => expect((screen.getByLabelText('所属文件夹') as HTMLInputElement).value).toBe('个人目录'));
    fireEvent.change(screen.getByRole('textbox', { name: '视图名称' }), { target: { value: '保存验证' } });
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    await waitFor(() => expect(create).toHaveBeenCalledTimes(1));
    const trigger = screen.getByRole('button', { name: '存为视图' });
    expect(trigger.textContent).toContain('存为视图');
    const saving = screen.getByRole('button', { name: '保存中…' }) as HTMLButtonElement;
    expect(saving.disabled).toBe(true);
    fireEvent.click(saving);
    expect(create).toHaveBeenCalledTimes(1);
    const triggerBusy = trigger.getAttribute('aria-busy');
    const triggerSpinner = trigger.querySelector('.app-concentric-loading');
    await act(async () => finish({ id: 'saved', name: '保存验证', entity: 'requirements', visibility: 'space', config: {} }));
    expect(triggerBusy).toBe('true');
    expect(triggerSpinner).toBeTruthy();
});


it.each(['筛选', '排序', '分组'] as const)('attributes loading only to %s when all three conditions are active', async (source) => {
    const groups = { groups: [{ key: 'title', value: '分组值', count: 1 }] };
    const queryGroups = vi.fn<NonNullable<EntityListConfig<Row>['queryGroups']>>().mockResolvedValue(groups);
    const query = vi.fn<EntityListConfig<Row>['query']>().mockResolvedValue(response('组内需求'));
    mount(query, 'title', { groupingConfigurable: true, queryGroups,
        fields: [{ key: 'title', label: '需求名称', type: 'text', sortable: true, groupable: true, operators: ['contains', 'empty'] }],
        systemViews: [{ id: 'all', name: '全部', entity: 'requirements', visibility: 'space', isSystem: true,
            config: { filter: { type: 'group', logic: 'and', children: [{ type: 'condition', field: 'title', op: 'contains', value: 'A' }] },
                sort: [{ field: 'title', order: 'asc' }], groupBy: ['title'] } }],
    });
    await screen.findByText('组内需求');
    let finish!: () => void;
    if (source === '分组') query.mockImplementation(() => new Promise((resolve) => { finish = () => resolve(response('平铺需求')); }));
    else queryGroups.mockImplementation(() => new Promise((resolve) => { finish = () => resolve(groups); }));
    query.mockClear(); queryGroups.mockClear();
    const trigger = (name: string) => (screen.queryByRole('button', { name }) ?? screen.getByRole('button', { name: `${name} (1)` }));
    fireEvent.click(trigger(source));
    if (source === '筛选') fireEvent.change(screen.getByRole('textbox', { name: '需求名称目标值' }), { target: { value: 'B' } });
    else if (source === '排序') fireEvent.click(screen.getByRole('radio', { name: '降序' }));
    else fireEvent.click(screen.getByRole('button', { name: '清空全部条件' }));
    fireEvent.click(screen.getByRole('button', { name: '应用' }));
    await waitFor(() => expect(finish).toBeTypeOf('function'));
    expect(screen.queryByRole('dialog')).toBeNull();
    for (const name of ['筛选', '排序', '分组']) {
        expect(trigger(name).getAttribute('aria-busy')).toBe(name === source ? 'true' : null);
    }
    const calls = [query.mock.calls.length, queryGroups.mock.calls.length];
    fireEvent.click(trigger(source));
    fireEvent.click(screen.getByRole('button', { name: '应用' }));
    expect(screen.queryByRole('dialog')).toBeNull();
    expect([query.mock.calls.length, queryGroups.mock.calls.length]).toEqual(calls);
    await act(async () => finish());
    await waitFor(() => expect(trigger(source).hasAttribute('aria-busy')).toBe(false));
});

it.each(['筛选', '排序 (1)', '分组', '列配置'])('closes unchanged %s without querying again', async (name) => {
    const query = vi.fn<EntityListConfig<Row>['query']>().mockResolvedValue(response('需求记录'));
    mount(query, 'title', { groupingConfigurable: true, fields: [{ key: 'title', label: '需求名称', type: 'text', sortable: true, groupable: true, operators: ['contains'] }] });
    await screen.findByText('需求记录');
    query.mockClear();
    fireEvent.click(screen.getByRole('button', { name }));
    fireEvent.click(screen.getByRole('button', { name: '应用' }));
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(query).not.toHaveBeenCalled();
});

it.each(['projects', 'bugs', 'tasks'] as const)('%s uses applied summaries and an anchored save-view form', async (entity) => {
    const query = vi.fn<EntityListConfig<Row>['query']>().mockImplementation(async request => response(request.config.filter ? '筛选结果' : '全部记录'));
    mount(query, 'title', { entity, allowSaveSystemViews: true, systemViews: [{ id: 'all', entity, name: '全部', visibility: 'space', isSystem: true, config: { sort: [{ field: 'title', order: 'asc' }] } }] });
    await screen.findByText('全部记录');
    fireEvent.click(screen.getByRole('button', { name: '筛选' }));
    fireEvent.click(screen.getByRole('button', { name: '添加筛选条件' }));
    fireEvent.change(screen.getByRole('textbox', { name: '需求名称目标值' }), { target: { value: '示例' } });
    expect(screen.queryByRole('group', { name: '已应用筛选条件' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '应用' }));
    await screen.findByText('筛选结果');
    expect(screen.getByRole('group', { name: '已应用筛选条件' }).textContent).toContain('示例');
    fireEvent.click(screen.getByRole('button', { name: '存为视图' }));
    expect(screen.getByRole('dialog', { name: '存为视图' }).className).toContain('save-view-panel');
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    fireEvent.click(screen.getByRole('button', { name: '清空筛选条件' }));
    await screen.findByText('全部记录');
    expect(query.mock.calls[query.mock.calls.length - 1][0].config.sort).toEqual([{ field: 'title', order: 'asc' }]);
});

it('expands group-only fields without converting paths to filters', async () => {
    const entity = 'requirements' as const;
    const { buildQueryEntitySearchRequest, buildQueryEntityGroupsRequest } = await import('@/views/project-space/requirementManagementQueryAdapter');
    const fields: EntityListConfig<Row>['fields'] = [{ key: 'requires_translation', label: '需要翻译', type: 'boolean', groupable: true, groupOnly: true, operators: [] }];
    const queryEntity = 'requirement';
    const queryGroups = vi.fn<NonNullable<EntityListConfig<Row>['queryGroups']>>().mockImplementation(async input => {
        const built = buildQueryEntityGroupsRequest(queryEntity, input, fields).request;
        expect(built.groupMode).toBe('combination');
        return { groups: [{ key: 'requires_translation', value: ['false'], count: 1 }, { key: 'requires_translation', value: [], count: 1 }] };
    });
    const query = vi.fn<EntityListConfig<Row>['query']>().mockImplementation(async input => {
        const built = buildQueryEntitySearchRequest(queryEntity, input, fields).request;
        if (Object.keys(built.filter ?? {}).length) throw new Error('仅可分组字段不支持筛选');
        expect(built.groupMode).toBe('combination');
        expect(built.groupPath).toEqual(input.groupPath);
        expect(built.spaceId).toBe('space-1');
        return response((input.groupPath?.[0].value as string[]).length ? '无需翻译记录' : '未设置记录');
    });
    mount(query, 'title', { entity, fields, queryGroups, groupingConfigurable: true,
        systemViews: [{ id: 'all', name: '全部', entity, visibility: 'space', isSystem: true, config: { groupBy: ['requires_translation'] } }],
    });
    await screen.findByText('无需翻译记录');
    await screen.findByText('未设置记录');
    expect(screen.queryByText('仅可分组字段不支持筛选')).toBeNull();
    expect(query).toHaveBeenCalledTimes(2);
});
