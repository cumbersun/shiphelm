import { useDetailArrival } from '@/lib/analytics/navigationUsage';
import { reportWorkbenchEvent } from '@/lib/analytics/workbench';
import { WORKBENCH_EVENTS } from '@/lib/analytics';
import { forwardRef, useImperativeHandle, type ReactNode } from 'react';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter, useLocation } from 'react-router-dom';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { BoardCard, BoardColumnPageResponse, BoardResponse, BoardStatus } from '@/api/workbenchApi';
import { workbenchBoardQueryKey } from '@/api/workbenchApi';
import type { WorkbenchQuickFilter } from './workbenchFilterContracts';
import type { WorkItem } from '@/types/requirementWorkflow';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { workbenchPreferencesKey } from './workbenchPreferences';
import { bugProgressFixture } from './bugProgressTestFixtures';

const mocks = vi.hoisted(() => ({ post: vi.fn(), get: vi.fn(), patch: vi.fn(), put: vi.fn(), notify: vi.fn(), dragEnd: undefined as undefined | ((event: unknown) => void) }));
vi.mock('@/lib/analytics/workbench', () => ({ reportWorkbenchEvent: vi.fn() }));
vi.mock('@/utils/request', () => ({ request: { post: mocks.post, get: mocks.get, patch: mocks.patch, put: mocks.put } }));
vi.mock('@/api/requirementApi', () => ({ useUsersQuery: () => ({ data: { list: [{ id: 'user-2', userKey: 'user-2', username: '新负责人', status: 'ACTIVE', roles: [], createdAt: 0, updatedAt: 0 }] } }) }));
vi.mock('@/views/requirement-lifecycle/RequirementDetailPreviewDrawer', () => ({
    RequirementDetailPreviewDrawer: ({ open, requirementId, initialWorkItemId, initialSelectedCardId }: {
        open: boolean; requirementId?: string; initialWorkItemId?: string; initialSelectedCardId?: string;
    }) => {
        useDetailArrival(initialWorkItemId ? 'task' : 'requirement', open ? initialWorkItemId ?? requirementId : undefined, open);
        return open ? <div role="dialog" aria-label="需求详情" data-work-item-id={initialWorkItemId} data-selected-card-id={initialSelectedCardId}>{requirementId}</div> : null;
    },
}));
vi.mock('@/views/project-space/bugs/BugDetailPreviewDrawer', () => ({ BugDetailPreviewDrawer: (props: { open: boolean; bugId?: string; width?: string; withOverlay?: boolean; closeOnClickOutside?: boolean; initialCommentId?: string; onOpenChange: (open: boolean) => void }) => props.open ? <div role="dialog" aria-label="Bug详情" data-width={props.width} data-overlay={String(props.withOverlay)} data-outside={String(props.closeOnClickOutside)} data-comment={props.initialCommentId}><span>{props.bugId}</span><button onClick={() => props.onOpenChange(false)}>关闭Bug详情</button></div> : null }));
vi.mock('@/views/project-space/project-manage/detail/ProjectDetailDrawer', () => ({ ProjectDetailDrawer: () => null }));
vi.mock('@/views/project-space/task-management/taskManagementRuntime', () => ({
    getTaskGateway: async () => (await import('@/views/project-space/task-management/missionTaskGateway')).createMissionTaskGateway(),
    useIndependentTasks: () => ({ data: [] }),
    useTaskContext: () => ({ spaceId: '', userId: '', userName: '' }),
    useRefreshTasks: () => async () => undefined,
}));
vi.mock('@/views/project-space/task-management/taskProjections', () => ({ independentBoardCards: () => [] }));
vi.mock('@/store/selectedProjectSpaceId', () => ({ readSelectedProjectSpaceId: () => '' }));
vi.mock('@/views/project-space/task-management/TaskDrawer', () => ({ TaskDrawer: () => null }));
vi.mock('@dnd-kit/react', () => ({
    DragDropProvider: ({ children, onDragEnd }: { children: ReactNode; onDragEnd: (event: unknown) => void }) => { mocks.dragEnd = onDragEnd; return children; },
    DragOverlay: () => null,
    PointerSensor: { configure: () => ({}) }, KeyboardSensor: {},
    useDraggable: () => ({ ref: () => undefined, isDragging: false }),
    useDroppable: () => ({ ref: () => undefined }),
}));
vi.mock('@dnd-kit/dom', () => ({ PointerActivationConstraints: { Distance: class {} } }));
vi.mock('@/ui/DatePicker', () => ({
    DatePickerDesktop: forwardRef(function DatePicker({ targetComponent, onChange, footerSection, disabled }: { targetComponent: (props: object) => ReactNode; onChange: (date: Date) => void; footerSection: ReactNode; disabled?: boolean }, ref) {
        useImperativeHandle(ref, () => ({ closeDropdown: () => undefined }));
        return <div>{targetComponent({ 'data-dropdown-open': false })}<button disabled={disabled} onClick={() => onChange(new Date(2026, 8, 11))}>选择测试截止日期</button>{footerSection}</div>;
    }),
    DateRangePickerDesktop: forwardRef(function DatePicker({ targetComponent, onChange }: { targetComponent: (props: object) => ReactNode; onChange: (dates: Date[]) => void }, ref) {
        useImperativeHandle(ref, () => ({ close: () => undefined, closeDropdown: () => undefined }));
        return <div>{targetComponent({ 'data-dropdown-open': false })}<button onClick={() => onChange([new Date(2026, 8, 10), new Date(2026, 8, 11)])}>选择测试排期</button></div>;
    }),
}));

const gateMocks = await import('@gate/gate-ui');
vi.doMock('@gate/gate-ui', () => ({ ...gateMocks, showNotification: mocks.notify, hideNotification: vi.fn() }));
const { WorkbenchBoardPage } = await import('../WorkbenchBoardPage');

const generatedAt = '2026-09-10T04:00:00Z';
const statuses: BoardStatus[] = ['pending', 'in_progress', 'pending_review', 'completed'];
function card(id: string, status: BoardStatus = 'pending'): BoardCard {
    return { id, kind: 'task', title: `任务${id}`, status, priority: 'P1', hasMaterials: false, updatedAt: generatedAt, assignee: { id: 'user-1', name: '测试用户' }, parentRequirementId: 'req-1', parentRequirementTitle: '工作台体验优化需求' };
}
function board(cards: BoardCard[] = [card('a'), card('b', 'in_progress')]): BoardResponse {
    return { generatedAt, columns: statuses.map((status) => {
        const items = cards.filter((item) => item.status === status);
        return { status, count: items.length, hasMore: false, groups: items.length ? [{ requirementId: 'req-1', requirementTitle: '工作台体验优化需求', cards: items }] : [] };
    }) };
}
function deferred<T>() {
    let resolve!: (value: T) => void;
    const promise = new Promise<T>((done) => { resolve = done; });
    return { promise, resolve };
}
function Location() { return <output data-testid="location">{useLocation().search}</output>; }
const clients: QueryClient[] = [];
function mount(search = '', prepare?: (client: QueryClient) => void) {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 }, mutations: { retry: false } } });
    clients.push(client);
    prepare?.(client);
    render(<QueryClientProvider client={client}><MemoryRouter initialEntries={[`/workbench${search}`]}><WorkbenchBoardPage /><Location /></MemoryRouter></QueryClientProvider>);
    return client;
}
const filterLabels: Record<Exclude<WorkbenchQuickFilter, 'all'>, string> = { unscheduled: '未排期任务', overdue: '已逾期任务', due_today: '今日到期', starts_today: '今日开始', task: '仅看任务', bug: '仅看 Bug' };
async function chooseFilter(filter: WorkbenchQuickFilter) {
    fireEvent.click(screen.getByRole('button', { name: '筛选' }));
    fireEvent.click(await screen.findByRole('menuitemradio', { name: filter === 'all' ? '全部' : filterLabels[filter] }));
}
function collapseControl(region: HTMLElement) { return within(region).getByRole('button', { name: /^(收起|展开)(?!本列)/ }); }
function last<T>(items: T[]): T | undefined { return items[items.length - 1]; }
function boardCalls() { return mocks.post.mock.calls.filter(([url]) => url === '/api/workbench/board/query'); }
let observers: Array<IntersectionObserverCallback> = [];
beforeEach(() => {
    vi.restoreAllMocks();
    window.localStorage.clear();
    // Existing interaction scenarios exercise the complete snapshot, including unscheduled cards.
    const user = { ...useCurrentUserStore.getState().user, userId: 'workbench-regression-user' } as NonNullable<ReturnType<typeof useCurrentUserStore.getState>['user']>;
    useCurrentUserStore.setState({ user });
    localStorage.setItem(workbenchPreferencesKey(user.userId), JSON.stringify({ showAllTasks: true }));
    vi.clearAllMocks();
    observers = [];
    vi.stubGlobal('IntersectionObserver', class { constructor(callback: IntersectionObserverCallback) { observers.push(callback); } observe() {} disconnect() {} unobserve() {} });
    HTMLElement.prototype.scrollTo = vi.fn();
    mocks.get.mockResolvedValue({ data: { list: [], unreadCount: 0 } });
    mocks.post.mockImplementation(async (url: string) => ({ data: url.endsWith('/transition') ? { id: 'a', from: 'pending', to: 'in_progress', updatedAt: generatedAt } : board() }));
    mocks.patch.mockResolvedValue({ data: { id: 'a', title: '任务a', updatedAt: generatedAt } });
});
afterEach(() => { clients.splice(0).forEach((client) => client.clear()); vi.unstubAllGlobals(); });

describe('Bug 推进与推荐快照', () => {
    it('opens a visible Bug action at its successful Abee comment without granting a rank', async () => {
        const bug: BoardCard = { ...card('bug'), kind: 'bug', bug: { id: 'bug-1', status: 'resolved' }, bugProgress: bugProgressFixture, recommendationRank: null, canEdit: false };
        mocks.post.mockResolvedValue({ data: board([bug]) });
        mount();
        fireEvent.click(await screen.findByText('立即回归验证'));
        const detail = await screen.findByRole('dialog', { name: 'Bug详情' });
        expect(detail.getAttribute('data-comment')).toBe('bug-abee-comment');
        expect(screen.queryByLabelText(/推荐处理顺序/)).toBeNull();
    });

    it.each(['conflict', 'version-mismatch'])('replaces the whole board after a %s page response', async (mode) => {
        const initial: BoardResponse = { ...board([card('旧快照')]), boardVersion: 'old', recommendationVersion: 'old-rank' };
        initial.columns[0] = { ...initial.columns[0], hasMore: true, nextCursor: 'old-cursor', count: 2 };
        let first = true;
        mocks.post.mockImplementation(async (_url, body) => {
            if (body.cursor) {
                if (mode === 'conflict') throw new Error('BOARD_SNAPSHOT_STALE');
                return { data: { generatedAt, boardVersion: 'other', recommendationVersion: 'other-rank', column: board([card('过时分页')]).columns[0] } };
            }
            if (first) { first = false; return { data: initial }; }
            return { data: { ...board([card('新快照')]), boardVersion: 'new', recommendationVersion: 'new-rank' } };
        });
        const client = mount();
        await screen.findByText('任务旧快照');
        await waitFor(() => expect(observers.length).toBeGreaterThan(0));
        act(() => last(observers)!([{ isIntersecting: true } as IntersectionObserverEntry], {} as IntersectionObserver));
        await screen.findByText('任务新快照');
        expect(screen.queryByText('任务过时分页')).toBeNull();
        expect(screen.queryByText('任务旧快照')).toBeNull();
        expect(client.getQueryData<BoardResponse>(workbenchBoardQueryKey('all'))).toMatchObject({ boardVersion: 'new', recommendationVersion: 'new-rank' });
        expect(mocks.notify).not.toHaveBeenCalled();
    });
});

describe('工作台操作任务详情入口', () => {
    const operationItem = (patch: Partial<WorkItem> = {}): WorkItem => ({
        id: 'a', requirementId: 'req-1', requirementNodeId: 'release-node', nodeCode: 'release_1',
        nodeTitle: '生产发布', title: '任务a', workItemType: 'requirement', taskKind: 'operation',
        assigneeName: '测试用户', status: 'pending', ...patch,
    });

    it.each(['default', 'review', 'release', undefined] as const)('点击 operation/%s 打开所属需求节点，仍可编辑标题', async (taskSubType) => {
        mocks.post.mockResolvedValue({ data: board([{ ...card('a'), taskKind: 'operation', taskSubType }]) });
        mocks.get.mockImplementation((url) => Promise.resolve({ data: url === '/api/work-items/a' ? operationItem({ taskSubType }) : { list: [], unreadCount: 0 } }));
        mount();
        fireEvent.click((await screen.findByText('任务a')).closest('article')!);
        const detail = await screen.findByRole('dialog', { name: '需求详情' });
        expect(detail.getAttribute('data-selected-card-id')).toBe('release_1');
        expect(detail.hasAttribute('data-work-item-id')).toBe(false);
        const params = new URLSearchParams(screen.getByTestId('location').textContent ?? '');
        expect(params.get('requirement')).toBe('req-1');
        expect(params.get('cardId')).toBe('release_1');
        expect(params.has('workItem')).toBe(false);
        fireEvent.click(screen.getByRole('button', { name: '任务a' }));
        expect(screen.getByRole('textbox', { name: '编辑工作项名称' })).toBeTruthy();
    });

    it.each(['default', 'review', 'release', undefined] as const)('地址直达 operation/%s 定位真实节点，清理执行和评论参数', async (taskSubType) => {
        const pending = deferred<{ data: object }>();
        mocks.get.mockImplementation((url) => url === '/api/work-items/off-page' ? pending.promise : Promise.resolve({ data: { list: [], unreadCount: 0 } }));
        mount('?requirement=req-1&workItem=off-page&workItemId=old-task&comment=c&parentComment=p&cardId=old-node&requirementFullscreen=1&tab=mentions&spaceId=space-1');
        await waitFor(() => expect(mocks.get).toHaveBeenCalledWith('/api/work-items/off-page'));
        expect(screen.queryByRole('dialog', { name: '需求详情' })).toBeNull();
        await act(async () => pending.resolve({ data: operationItem({ id: 'off-page', taskSubType }) }));
        const detail = await screen.findByRole('dialog', { name: '需求详情' });
        expect(detail.getAttribute('data-selected-card-id')).toBe('release_1');
        expect(detail.hasAttribute('data-work-item-id')).toBe(false);
        const params = new URLSearchParams(screen.getByTestId('location').textContent ?? '');
        ['workItem', 'workItemId', 'comment', 'parentComment'].forEach((key) => expect(params.has(key)).toBe(false));
        expect(params.get('requirement')).toBe('req-1');
        expect(params.get('cardId')).toBe('release_1');
        expect(params.get('requirementFullscreen')).toBe('1');
        expect(params.get('tab')).toBe('mentions');
        expect(params.get('spaceId')).toBe('space-1');
        expect(mocks.notify).not.toHaveBeenCalled();
    });

    it('有旧的交付类型缓存也必须先确认最新类型，不能闪现操作任务详情', async () => {
        const pending = deferred<{ data: object }>();
        mocks.get.mockImplementation((url) => url === '/api/work-items/a' ? pending.promise : Promise.resolve({ data: { list: [], unreadCount: 0 } }));
        mount('?requirement=req-1&workItem=a', (client) => client.setQueryData(['work-item', 'a'], { id: 'a', taskKind: 'delivery' }));
        await waitFor(() => expect(mocks.get).toHaveBeenCalledWith('/api/work-items/a'));
        expect(screen.queryByRole('dialog', { name: '需求详情' })).toBeNull();
        await act(async () => pending.resolve({ data: operationItem() }));
        const detail = await screen.findByRole('dialog', { name: '需求详情' });
        expect(detail.getAttribute('data-selected-card-id')).toBe('release_1');
        expect(detail.hasAttribute('data-work-item-id')).toBe(false);
    });

    it.each([
        { nodeCode: undefined, extra: { cardId: 'release_1' }, expected: 'release_1' },
        { nodeCode: undefined, extra: undefined, expected: 'release-node' },
    ])('复用已有节点解析兼容历史工作项：$expected', async ({ expected, ...patch }) => {
        mocks.get.mockImplementation((url) => Promise.resolve({ data: url === '/api/work-items/a' ? operationItem(patch) : { list: [], unreadCount: 0 } }));
        mount('?requirement=req-1&workItem=a');
        expect((await screen.findByRole('dialog', { name: '需求详情' })).getAttribute('data-selected-card-id')).toBe(expected);
    });

    it('同一需求不同操作任务按各自节点打开，不沿用上一次定位', async () => {
        mocks.post.mockResolvedValue({ data: board(['a', 'b'].map(id => ({ ...card(id), taskKind: 'operation' }))) });
        mocks.get.mockImplementation((url) => Promise.resolve({ data: url === '/api/work-items/a' ? operationItem()
            : url === '/api/work-items/b' ? operationItem({ id: 'b', nodeCode: 'test_1' }) : { list: [], unreadCount: 0 } }));
        mount();
        fireEvent.click((await screen.findByText('任务a')).closest('article')!);
        expect((await screen.findByRole('dialog', { name: '需求详情' })).getAttribute('data-selected-card-id')).toBe('release_1');
        fireEvent.click(screen.getByText('任务b').closest('article')!);
        await waitFor(() => expect(screen.getByRole('dialog', { name: '需求详情' }).getAttribute('data-selected-card-id')).toBe('test_1'));
    });

    it('规范化后的节点链接刷新时直接定位，不再查询工作项', async () => {
        mount('?requirement=req-1&cardId=release_1');
        expect((await screen.findByRole('dialog', { name: '需求详情' })).getAttribute('data-selected-card-id')).toBe('release_1');
        expect(mocks.get.mock.calls.some(([url]) => url.startsWith('/api/work-items/'))).toBe(false);
    });

    it('操作任务缺少节点关联时提示失败，不打开其他节点', async () => {
        mocks.get.mockImplementation((url) => Promise.resolve({ data: url === '/api/work-items/a' ? operationItem({ nodeCode: undefined, requirementNodeId: '' }) : { list: [], unreadCount: 0 } }));
        mount('?requirement=req-1&workItem=a&workItemId=old-task');
        await waitFor(() => expect(mocks.notify).toHaveBeenCalledWith({ type: 'information', message: '该操作任务缺少节点信息，无法定位需求节点' }));
        expect(screen.queryByRole('dialog', { name: '需求详情' })).toBeNull();
        expect(screen.getByTestId('location').textContent).toBe('');
    });

    it.each(['delivery', null])('非操作任务（%s）确认后正常打开详情，保留评论定位', async (taskKind) => {
        const pending = deferred<{ data: object }>();
        mocks.get.mockImplementation((url) => url === '/api/work-items/a' ? pending.promise : Promise.resolve({ data: { list: [], unreadCount: 0 } }));
        mount('?requirement=req-1&workItem=a&comment=c');
        expect(screen.queryByRole('dialog', { name: '需求详情' })).toBeNull();
        await act(async () => pending.resolve({ data: { id: 'a', taskKind } }));
        expect((await screen.findByRole('dialog', { name: '需求详情' })).getAttribute('data-work-item-id')).toBe('a');
        expect(new URLSearchParams(screen.getByTestId('location').textContent ?? '').get('comment')).toBe('c');
    });

    it('类型查询失败时不打开详情，并给出失败反馈', async () => {
        mocks.get.mockImplementation((url) => url === '/api/work-items/a' ? Promise.reject(new Error('offline')) : Promise.resolve({ data: { list: [], unreadCount: 0 } }));
        mount('?requirement=req-1&workItem=a');
        await waitFor(() => expect(mocks.notify).toHaveBeenCalledWith({ type: 'error', message: '任务加载失败，请重试' }));
        expect(screen.queryByRole('dialog', { name: '需求详情' })).toBeNull();
        expect(screen.getByTestId('location').textContent).toBe('');
    });

    it('仅打开需求详情不检查任务类型', async () => {
        mount('?requirement=req-1');
        expect(await screen.findByRole('dialog', { name: '需求详情' })).toBeTruthy();
        expect(mocks.get.mock.calls.some(([url]) => url.startsWith('/api/work-items/'))).toBe(false);
    });
});

describe('WorkbenchBoardPage 筛选与需求分组', () => {
    it('defaults to all and renders the server cards', async () => {
        mount();
        expect(await screen.findByText('任务a')).toBeTruthy();
        expect(boardCalls()[0][1]).toMatchObject({ quickFilter: 'all' });
    });
    it.each(Object.entries(filterLabels) as Array<[Exclude<WorkbenchQuickFilter, 'all'>, string]>)('sends %s to the API and renders its result', async (filter) => {
        mocks.post.mockImplementation(async (_url, body) => ({ data: board([card(body.quickFilter === filter ? '匹配' : '初始')]) }));
        mount();
        await screen.findByText('任务初始');
        await chooseFilter(filter);
        expect(await screen.findByText('任务匹配')).toBeTruthy();
        expect(screen.queryByText('任务初始')).toBeNull();
        expect(last(boardCalls())?.[1]).toMatchObject({ quickFilter: filter });
    });
    it('keeps the selected option unchanged and clears explicitly with all', async () => {
        mount();
        await screen.findByText('任务a');
        await chooseFilter('unscheduled');
        await waitFor(() => expect(last(boardCalls())?.[1].quickFilter).toBe('unscheduled'));
        const calls = boardCalls().length;
        await chooseFilter('unscheduled');
        expect(boardCalls()).toHaveLength(calls);
        expect(window.localStorage.getItem('workbench-board-quick-filter')).toBe('unscheduled');
        await chooseFilter('all');
        await waitFor(() => expect(last(boardCalls())?.[1].quickFilter).toBe('all'));
    });
    it.each(Object.entries(filterLabels) as Array<[Exclude<WorkbenchQuickFilter, 'all'>, string]>)('restores %s after leaving and mounting a fresh page', async (filter, label) => {
        mount();
        await screen.findByText('任务a');
        await chooseFilter(filter);
        expect(window.localStorage.getItem('workbench-board-quick-filter')).toBe(filter);
        cleanup();
        mocks.post.mockClear();
        mount();
        await screen.findByText('任务a');
        expect(screen.getByRole('button', { name: '筛选' }).textContent).toContain(label);
        expect(boardCalls()[0][1].quickFilter).toBe(filter);
    });
    it('persists clearing the selected filter', async () => {
        window.localStorage.setItem('workbench-board-quick-filter', 'unscheduled');
        mount();
        await screen.findByText('任务a');
        expect(boardCalls()[0][1].quickFilter).toBe('unscheduled');
        expect(screen.queryByRole('button', { name: '清除筛选' })).toBeNull();
        await chooseFilter('all');
        expect(window.localStorage.getItem('workbench-board-quick-filter')).toBe('all');
        cleanup();
        mocks.post.mockClear();
        mount();
        await screen.findByText('任务a');
        expect(boardCalls()[0][1].quickFilter).toBe('all');
    });
    it('selects 全部 to return to the unfiltered board', async () => {
        window.localStorage.setItem('workbench-board-quick-filter', 'overdue');
        mount();
        await screen.findByText('任务a');
        fireEvent.click(screen.getByRole('button', { name: '筛选' }));
        fireEvent.click(await screen.findByRole('menuitemradio', { name: '全部' }));
        await waitFor(() => expect(last(boardCalls())?.[1].quickFilter).toBe('all'));
        await waitFor(() => expect(screen.getByRole('button', { name: '筛选' }).textContent).toBe('筛选'));
        expect(window.localStorage.getItem('workbench-board-quick-filter')).toBe('all');
    });
    it('ignores an unsupported stored filter', async () => {
        window.localStorage.setItem('workbench-board-quick-filter', 'invalid');
        mount();
        await screen.findByText('任务a');
        expect(boardCalls()[0][1].quickFilter).toBe('all');
    });
    it('keeps filtering when local storage is unavailable', async () => {
        mocks.post.mockResolvedValue({ data: board([{ ...card('a'), overdueHint: true }]) });
        vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => { throw new Error('unavailable'); });
        vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new Error('unavailable'); });
        mount();
        await screen.findByText('任务a');
        expect(boardCalls()[0][1].quickFilter).toBe('all');
        await chooseFilter('overdue');
        await waitFor(() => expect(last(boardCalls())?.[1].quickFilter).toBe('overdue'));
    });
    it('keeps a late previous-filter page out of the new filter results', async () => {
        const latePage = deferred<{ data: BoardColumnPageResponse }>();
        const initial = board([card('初始')]);
        initial.columns[0] = { ...initial.columns[0], count: 2, hasMore: true, nextCursor: 'cursor-all' };
        mocks.post.mockImplementation(async (_url, body) => body.cursor ? latePage.promise : { data: body.quickFilter === 'due_today' ? board([card('今天')]) : initial });
        mount();
        await screen.findByText('任务初始');
        await waitFor(() => expect(observers.length).toBeGreaterThan(0));
        act(() => last(observers)!([{ isIntersecting: true } as IntersectionObserverEntry], {} as IntersectionObserver));
        await waitFor(() => expect(boardCalls().some(([, body]) => body.cursor === 'cursor-all')).toBe(true));
        expect(boardCalls().find(([, body]) => body.cursor)?.[1]).toMatchObject({ quickFilter: 'all' });
        await chooseFilter('due_today');
        await screen.findByText('任务今天');
        await act(async () => latePage.resolve({ data: { generatedAt, column: board([card('旧页')]).columns[0] } }));
        expect(screen.queryByText('任务旧页')).toBeNull();
        expect(screen.getByText('任务今天')).toBeTruthy();
    });
    it('ignores a stale same-filter page after a schedule change refreshes membership', async () => {
        const latePage = deferred<{ data: BoardColumnPageResponse }>();
        let scheduled = false;
        mocks.post.mockImplementation(async (_url, body) => {
            if (body.cursor) return latePage.promise;
            const data = board([card(scheduled ? 'b' : 'a')]);
            if (body.quickFilter === 'unscheduled') {
                // A sibling page may retain the same anchor across a membership change.
                data.columns[0] = { ...data.columns[0], count: 2, hasMore: true, nextCursor: 'unchanged-anchor' };
            }
            return { data };
        });
        mocks.patch.mockImplementation(async () => {
            scheduled = true;
            return { data: { id: 'a', title: '任务a', updatedAt: generatedAt } };
        });
        mount();
        await screen.findByText('任务a');
        await chooseFilter('unscheduled');
        await screen.findByRole('button', { name: '选择测试排期' });
        await waitFor(() => expect(observers.length).toBeGreaterThan(0));
        act(() => last(observers)!([{ isIntersecting: true } as IntersectionObserverEntry], {} as IntersectionObserver));
        await waitFor(() => expect(boardCalls().some(([, body]) => body.cursor === 'unchanged-anchor' && body.quickFilter === 'unscheduled')).toBe(true));
        fireEvent.click(screen.getByRole('button', { name: '选择测试排期' }));
        await screen.findByText('任务b');
        expect(screen.queryByText('任务a')).toBeNull();

        await act(async () => latePage.resolve({ data: { generatedAt, column: board([card('a')]).columns[0] } }));
        await waitFor(() => expect(screen.queryByText('加载更多')).toBeNull());
        expect(screen.queryByText('任务a')).toBeNull();
        expect(screen.getByText('任务b')).toBeTruthy();
    });
    it('retains a read-only previous board during filtering and ignores a late older result', async () => {
        const older = deferred<{ data: BoardResponse }>();
        const latest = deferred<{ data: BoardResponse }>();
        mocks.post.mockImplementation(async (_url, body) => body.quickFilter === 'overdue'
            ? older.promise : body.quickFilter === 'due_today' ? latest.promise : { data: board() });
        const client = mount('?requirement=req-1');
        await screen.findByText('任务a');
        await chooseFilter('overdue');
        expect(screen.getByText('正在更新筛选，暂时显示上次结果')).toBeTruthy();
        const toolbar = screen.getByRole('navigation', { name: '工作台视图' });
        expect(within(toolbar).getByRole('status').textContent).toContain('正在更新筛选');
        expect(screen.getByText('任务a').closest('[inert]')).toBeTruthy();
        expect(screen.getByRole('button', { name: '筛选' }).getAttribute('aria-busy')).toBe('true');
        expect(client.getQueryData(workbenchBoardQueryKey('overdue'))).toBeUndefined();
        await act(async () => mocks.dragEnd!({ canceled: false, operation: {
            source: { data: { card: card('a') } }, target: { data: { status: 'in_progress' } },
        } }));
        expect(mocks.post.mock.calls.some(([url]) => url.endsWith('/transition'))).toBe(false);
        await chooseFilter('due_today');
        await act(async () => latest.resolve({ data: board([card('最新')]) }));
        await screen.findByText('任务最新');
        expect(screen.getByText('任务最新').closest('[inert]')).toBeNull();
        expect(screen.getByRole('button', { name: '筛选' }).getAttribute('aria-busy')).toBeNull();
        await act(async () => older.resolve({ data: board([card('过时')]) }));
        expect(screen.queryByText('任务过时')).toBeNull();
        expect(screen.getByText('任务最新')).toBeTruthy();
        expect(screen.getByTestId('location').textContent).toBe('?requirement=req-1');
        expect(screen.getByRole('dialog', { name: '需求详情' })).toBeTruthy();
    });
    it('does not mark the filter busy for initial loading or an ordinary refresh', async () => {
        const initial = deferred<{ data: BoardResponse }>();
        mocks.post.mockReturnValue(initial.promise);
        const client = mount();
        const trigger = screen.getByRole('button', { name: '筛选' });
        expect(trigger.getAttribute('aria-busy')).toBeNull();
        await act(async () => initial.resolve({ data: board() }));
        await screen.findByText('任务a');
        const refreshed = deferred<{ data: BoardResponse }>();
        mocks.post.mockReturnValue(refreshed.promise);
        act(() => { void client.invalidateQueries({ queryKey: workbenchBoardQueryKey('all') }); });
        await waitFor(() => expect(boardCalls()).toHaveLength(2));
        expect(trigger.getAttribute('aria-busy')).toBeNull();
        expect(screen.getByText('任务a').closest('[inert]')).toBeNull();
        await act(async () => refreshed.resolve({ data: board([card('刷新')]) }));
        await screen.findByText('任务刷新');
    });
    it('shows error and allows retry to the selected filter empty state', async () => {
        mocks.post.mockImplementation(async (_url, body) => { if (body.quickFilter === 'overdue') throw new Error('offline'); return { data: board() }; });
        mount();
        await screen.findByText('任务a');
        await chooseFilter('overdue');
        expect(await screen.findByText('筛选更新失败，当前显示上次结果')).toBeTruthy();
        expect(within(screen.getByRole('navigation', { name: '工作台视图' })).getByRole('button', { name: '重试筛选' })).toBeTruthy();
        expect(screen.getByText('任务a').closest('[inert]')).toBeTruthy();
        expect(screen.getByRole('button', { name: '筛选' }).getAttribute('aria-busy')).toBeNull();
        mocks.post.mockResolvedValue({ data: board([]) });
        fireEvent.click(screen.getByRole('button', { name: '重试筛选' }));
        await waitFor(() => expect(screen.getAllByText('暂无数据')).toHaveLength(4));
        expect(last(boardCalls())?.[1].quickFilter).toBe('overdue');
    });
    it('opens requirement details from its name and clears conflicting URL details', async () => {
        mount('?workItem=old&comment=old&parentComment=parent&bug=bug&project=project');
        fireEvent.click((await screen.findAllByText('工作台体验优化需求'))[0]);
        await waitFor(() => expect(screen.getByRole('dialog', { name: '需求详情' }).textContent).toBe('req-1'));
        const params = new URLSearchParams(screen.getByTestId('location').textContent ?? '');
        expect(params.get('requirement')).toBe('req-1');
        ['workItem', 'comment', 'parentComment', 'bug', 'project'].forEach((key) => expect(params.has(key)).toBe(false));
        expect(screen.getByText('任务a')).toBeTruthy();
    });
    it('collapses only the selected column group, preserves count, and expands it again', async () => {
        mount();
        await screen.findByText('任务a');
        const pending = screen.getByRole('region', { name: '待处理' });
        const progress = screen.getByRole('region', { name: '处理中' });
        const toggle = collapseControl(pending);
        const icon = toggle.querySelector('svg')!;
        expect(icon.getAttribute('viewBox')).toBe('0 0 12 12');
        expect(icon.classList.contains('size-3')).toBe(true);
        expect(icon.classList.contains('rotate-180')).toBe(false);
        expect(toggle.getAttribute('aria-expanded')).toBe('true');
        fireEvent.click(toggle);
        expect(icon.classList.contains('rotate-180')).toBe(true);
        expect(toggle.getAttribute('aria-expanded')).toBe('false');
        expect(within(pending).queryByText('任务a')).toBeNull();
        expect(within(progress).getByText('任务b')).toBeTruthy();
        expect(within(pending).getByText('1')).toBeTruthy();
        expect(screen.getByTestId('location').textContent).toBe('');
        fireEvent.click(toggle);
        expect(within(pending).getByText('任务a')).toBeTruthy();
    });
    it('toggles all groups in one column and preserves other columns across mounting and global collapse', async () => {
        const data = board();
        data.columns[0].groups.push({ requirementId: 'req-2', requirementTitle: '第二个需求', cards: [{ ...card('c'), parentRequirementId: 'req-2', parentRequirementTitle: '第二个需求' }] });
        data.columns[0].count = 2;
        mocks.post.mockResolvedValue({ data });
        mount();
        await screen.findByText('任务c');
        const pending = within(screen.getByRole('region', { name: '待处理' }));
        fireEvent.click(pending.getByRole('button', { name: '收起工作台体验优化需求' }));
        const columnHeader = pending.getByRole('button', { name: '收起本列任务' });
        expect(columnHeader.classList.contains('workbench-lane-header')).toBe(true);
        fireEvent.click(within(columnHeader).getByText('待处理'));
        expect(pending.queryByText('任务a')).toBeNull();
        expect(pending.queryByText('任务c')).toBeNull();
        expect(pending.getByText('第二个需求')).toBeTruthy();
        expect(pending.getByText('2')).toBeTruthy();
        expect(screen.getByText('任务b')).toBeTruthy();
        expect(pending.getByRole('button', { name: '展开本列任务' }).getAttribute('aria-expanded')).toBe('false');
        cleanup();
        mount();
        await screen.findByText('任务b');
        const restored = within(screen.getByRole('region', { name: '待处理' }));
        fireEvent.click(restored.getByRole('button', { name: '展开本列任务' }));
        expect(restored.getByText('任务a')).toBeTruthy();
        expect(restored.getByText('任务c')).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: '一键收起' }));
        fireEvent.click(restored.getByRole('button', { name: '展开本列任务' }));
        expect(restored.getByText('任务a')).toBeTruthy();
        expect(screen.queryByText('任务b')).toBeNull();
        expect(screen.getByRole('button', { name: '一键收起' })).toBeTruthy();
    });
    it('disables the column collapse action when the column is empty', async () => {
        mount();
        await screen.findByText('任务a');
        const empty = within(screen.getByRole('region', { name: '待完成' }));
        expect((empty.getByRole('button', { name: '收起本列任务' }) as HTMLButtonElement).disabled).toBe(true);
        expect(empty.getByText('暂无数据')).toBeTruthy();
    });
    it('restores collapsed groups independently and persists expanding them again', async () => {
        mount();
        await screen.findByText('任务a');
        fireEvent.click(collapseControl(screen.getByRole('region', { name: '待处理' })));
        expect(JSON.parse(window.localStorage.getItem('workbench-board-collapsed-groups')!)).toEqual(['pending:req-1']);
        cleanup();
        mount();
        await screen.findByText('任务b');
        const pending = screen.getByRole('region', { name: '待处理' });
        expect(collapseControl(pending).getAttribute('aria-expanded')).toBe('false');
        expect(within(pending).queryByText('任务a')).toBeNull();
        expect(within(pending).getByText('工作台体验优化需求')).toBeTruthy();
        expect(collapseControl(screen.getByRole('region', { name: '处理中' })).getAttribute('aria-expanded')).toBe('true');
        fireEvent.click(collapseControl(pending));
        cleanup();
        mount();
        expect(await screen.findByText('任务a')).toBeTruthy();
        expect(collapseControl(screen.getByRole('region', { name: '待处理' })).getAttribute('aria-expanded')).toBe('true');
    });
    it.each(['invalid json', '{}', '[null, 1]', 'null'])('defaults to expanded for invalid collapsed-group storage: %s', async (stored) => {
        window.localStorage.setItem('workbench-board-collapsed-groups', stored);
        mount();
        expect(await screen.findByText('任务a')).toBeTruthy();
        expect(collapseControl(screen.getByRole('region', { name: '待处理' })).getAttribute('aria-expanded')).toBe('true');
    });
    it('can collapse and expand when storage reads and writes fail', async () => {
        mocks.post.mockResolvedValue({ data: board([{ ...card('a'), overdueHint: true }]) });
        vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => { throw new Error('unavailable'); });
        vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new Error('unavailable'); });
        mount();
        await screen.findByText('任务a');
        const toggle = collapseControl(screen.getByRole('region', { name: '待处理' }));
        fireEvent.click(toggle);
        expect(screen.queryByText('任务a')).toBeNull();
        fireEvent.click(toggle);
        expect(screen.getByText('任务a')).toBeTruthy();
    });
    it('preserves independent collapsed groups after loading a new filter and returning to all', async () => {
        const filtered = deferred<{ data: BoardResponse }>();
        mocks.post.mockImplementation(async (_url, body) => body.quickFilter === 'unscheduled' ? filtered.promise : { data: board() });
        mount();
        await screen.findByText('任务a');
        fireEvent.click(collapseControl(screen.getByRole('region', { name: '待处理' })));
        expect(screen.queryByText('任务a')).toBeNull();
        expect(screen.getByText('任务b')).toBeTruthy();
        await chooseFilter('unscheduled');
        await waitFor(() => expect(last(boardCalls())?.[1].quickFilter).toBe('unscheduled'));
        await act(async () => filtered.resolve({ data: board() }));
        await screen.findByRole('region', { name: '待处理' });
        const calls = boardCalls().length;
        await chooseFilter('unscheduled');
        expect(boardCalls()).toHaveLength(calls);
        expect(window.localStorage.getItem('workbench-board-quick-filter')).toBe('unscheduled');
        await chooseFilter('all');
        await waitFor(() => expect(last(boardCalls())?.[1].quickFilter).toBe('all'));
        await screen.findByRole('region', { name: '待处理' });
        expect(collapseControl(screen.getByRole('region', { name: '待处理' })).getAttribute('aria-expanded')).toBe('false');
        expect(screen.queryByText('任务a')).toBeNull();
        expect(screen.getByText('任务b')).toBeTruthy();
    });
    it('does not navigate for an unlinked group but still allows collapse', async () => {
        const data = board([card('a')]);
        data.columns[0].groups[0].requirementId = undefined;
        data.columns[0].groups[0].requirementTitle = '未关联需求';
        mocks.post.mockResolvedValue({ data });
        mount();
        fireEvent.click(await screen.findByText('未关联需求'));
        expect(screen.getByTestId('location').textContent).toBe('');
        fireEvent.click(collapseControl(screen.getByRole('region', { name: '待处理' })));
        expect(screen.queryByText('任务a')).toBeNull();
    });
    it('refreshes server membership after editing schedule under unscheduled filter', async () => {
        let scheduled = false;
        mocks.post.mockImplementation(async (_url, body) => ({ data: board(scheduled && body.quickFilter === 'unscheduled' ? [] : [card('a')]) }));
        mocks.patch.mockImplementation(async () => { scheduled = true; return { data: { id: 'a', title: '任务a', updatedAt: generatedAt } }; });
        mount();
        await screen.findByText('任务a');
        await chooseFilter('unscheduled');
        await waitFor(() => expect(last(boardCalls())?.[1].quickFilter).toBe('unscheduled'));
        fireEvent.click(await screen.findByRole('button', { name: '选择测试排期' }));
        await waitFor(() => expect(mocks.patch).toHaveBeenCalledWith('/api/work-items/a', expect.objectContaining({ planned_start_at: '2026-09-10T00:00:00+08:00', planned_end_at: '2026-09-11T23:59:59+08:00' })));
        await waitFor(() => expect(screen.queryByText('任务a')).toBeNull());
        expect(last(boardCalls())?.[1].quickFilter).toBe('unscheduled');
    });
    it.each([
        ['default', undefined], ['review', undefined], ['release', undefined], [undefined, undefined],
        ['default', '2026-09-09T16:00:00Z'], ['release', '2026-09-09T16:00:00Z'],
    ])('operation %s 单选、清空只提交截止时间，保留原开始时间 %s', async (taskSubType, scheduleStart) => {
        let item: BoardCard = { ...card('a'), taskKind: 'operation', taskSubType, scheduleStart };
        mocks.post.mockImplementation(async () => ({ data: board([item]) }));
        mocks.patch.mockImplementation(async (_url, patch) => {
            item = { ...item, scheduleEnd: patch.planned_end_at ?? undefined };
            return { data: { id: item.id, updatedAt: item.updatedAt } };
        });
        const client = mount();
        await screen.findByText('任务a');
        expect(screen.queryByRole('button', { name: '选择测试排期' })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '选择测试截止日期' }));
        await waitFor(() => expect(mocks.patch).toHaveBeenCalledWith('/api/work-items/a', {
            planned_end_at: '2026-09-11T23:59:59+08:00', expected_updated_at: generatedAt,
        }));
        await screen.findByText('09-11 完成');
        const cachedCard = () => client.getQueryData<BoardResponse>(workbenchBoardQueryKey('all'))!.columns[0].groups[0].cards[0];
        expect(cachedCard().scheduleStart).toBe(scheduleStart);
        await waitFor(() => expect(screen.getByRole('button', { name: '未排期' }).hasAttribute('disabled')).toBe(false));
        fireEvent.click(screen.getByRole('button', { name: '未排期' }));
        await waitFor(() => expect(mocks.patch).toHaveBeenLastCalledWith('/api/work-items/a', {
            planned_end_at: null, expected_updated_at: generatedAt,
        }));
        await waitFor(() => expect(cachedCard().scheduleEnd).toBeUndefined());
        expect(cachedCard().scheduleStart).toBe(scheduleStart);
        expect(screen.queryByText('09-11 完成')).toBeNull();
    });
    it.each([false, true])('operation 保存/清空（clear=%s）期间保留开始时间，失败恢复卡片和缓存', async (clear) => {
        const item: BoardCard = { ...card('a'), taskKind: 'operation', scheduleStart: '2026-09-09T16:00:00Z', scheduleEnd: '2026-09-12T15:59:59Z' };
        mocks.post.mockResolvedValue({ data: board([item]) });
        let rejectSave!: (error: Error) => void;
        mocks.patch.mockImplementation(() => new Promise((_resolve, reject) => { rejectSave = reject; }));
        const client = mount();
        await screen.findByText('09-12 完成');
        fireEvent.click(screen.getByRole('button', { name: clear ? '未排期' : '选择测试截止日期' }));
        await waitFor(() => expect(mocks.patch).toHaveBeenCalledWith('/api/work-items/a', {
            planned_end_at: clear ? null : '2026-09-11T23:59:59+08:00', expected_updated_at: generatedAt,
        }));
        const cachedCard = () => client.getQueryData<BoardResponse>(workbenchBoardQueryKey('all'))!.columns[0].groups[0].cards[0];
        expect(cachedCard().scheduleStart).toBe(item.scheduleStart);
        expect(cachedCard().scheduleEnd).toBe(clear ? undefined : '2026-09-11T23:59:59+08:00');
        await act(async () => rejectSave(new Error('save failed')));
        await screen.findByText('09-12 完成');
        expect(cachedCard()).toEqual(item);
        expect(mocks.notify).toHaveBeenCalledWith({ type: 'error', message: '排期保存失败，已恢复原排期' });
    });
    it('keeps the target group collapsed after drop and updates its count', async () => {
        let moved = false;
        mocks.post.mockImplementation(async (url) => {
            if (url.endsWith('/transition')) { moved = true; return { data: { id: 'a', from: 'pending', to: 'in_progress', updatedAt: generatedAt } }; }
            return { data: board([card('a', moved ? 'in_progress' : 'pending'), card('b', 'in_progress')]) };
        });
        mount();
        await screen.findByText('任务a');
        const progress = screen.getByRole('region', { name: '处理中' });
        fireEvent.click(collapseControl(progress));
        expect(within(progress).queryByText('任务b')).toBeNull();
        await act(async () => mocks.dragEnd!({ canceled: false, operation: { source: { data: { card: card('a') } }, target: { data: { status: 'in_progress' } } } }));
        await waitFor(() => expect(last(boardCalls())?.[1].quickFilter).toBe('all'));
        await waitFor(() => expect(within(progress).queryByText('任务a')).toBeNull());
        expect(collapseControl(progress).getAttribute('aria-expanded')).toBe('false');
        expect(within(progress).getByText('2')).toBeTruthy();
        expect(HTMLElement.prototype.scrollTo).not.toHaveBeenCalled();
    });
    it('keeps a newly created target group collapsed when all groups are collapsed', async () => {
        let moved = false;
        mocks.post.mockImplementation(async (url: string) => {
            if (url.endsWith('/transition')) { moved = true; return { data: { id: 'a', from: 'pending', to: 'in_progress', updatedAt: generatedAt } }; }
            return { data: board([card('a', moved ? 'in_progress' : 'pending')]) };
        });
        mount();
        await screen.findByText('任务a');
        fireEvent.click(screen.getByRole('button', { name: '一键收起' }));
        expect(screen.queryByText('任务a')).toBeNull();

        await act(async () => mocks.dragEnd!({ canceled: false, operation: { source: { data: { card: card('a') } }, target: { data: { status: 'in_progress' } } } }));

        const progress = screen.getByRole('region', { name: '处理中' });
        await waitFor(() => expect(collapseControl(progress).getAttribute('aria-expanded')).toBe('false'));
        expect(within(progress).queryByText('任务a')).toBeNull();
        expect(within(progress).getByText('工作台体验优化需求')).toBeTruthy();
        expect(within(progress).getByText('1')).toBeTruthy();
    });
    it('still locates the moved card when its target group is expanded', async () => {
        let moved = false;
        mocks.post.mockImplementation(async (url: string) => {
            if (url.endsWith('/transition')) { moved = true; return { data: { id: 'a', from: 'pending', to: 'in_progress', updatedAt: generatedAt } }; }
            return { data: board([card('a', moved ? 'in_progress' : 'pending'), card('b', 'in_progress')]) };
        });
        mount();
        await screen.findByText('任务a');

        await act(async () => mocks.dragEnd!({ canceled: false, operation: { source: { data: { card: card('a') } }, target: { data: { status: 'in_progress' } } } }));

        const progress = screen.getByRole('region', { name: '处理中' });
        expect(await within(progress).findByText('任务a')).toBeTruthy();
        expect(collapseControl(progress).getAttribute('aria-expanded')).toBe('true');
        expect(HTMLElement.prototype.scrollTo).toHaveBeenCalled();
    });
    it('refreshes filtered server results after a successful status transition', async () => {
        let moved = false;
        mocks.post.mockImplementation(async (url, body) => {
            if (url.endsWith('/transition')) { moved = true; return { data: { id: 'a', from: 'pending', to: 'completed', updatedAt: generatedAt } }; }
            return { data: board(moved && body.quickFilter === 'overdue' ? [] : [card('a')]) };
        });
        mount();
        await screen.findByText('任务a');
        await chooseFilter('overdue');
        await waitFor(() => expect(last(boardCalls())?.[1].quickFilter).toBe('overdue'));
        await waitFor(() => expect(screen.getByText('任务a').closest('[inert]')).toBeNull());
        await act(async () => mocks.dragEnd!({ canceled: false, operation: { source: { data: { card: card('a') } }, target: { data: { status: 'completed' } } } }));
        await waitFor(() => expect(screen.queryByText('任务a')).toBeNull());
        expect(last(boardCalls())?.[1].quickFilter).toBe('overdue');
    });
});

describe('工作台专注工作项视图', () => {
    it.each(['', '?tab=mentions'])('隐藏旧消息入口并停止加载消息：%s', async search => {
        mount(search);
        await screen.findByText('任务a');
        expect(screen.queryByRole('tab', { name: '工作看板' })).toBeNull();
        expect(screen.queryByText('待回复消息')).toBeNull();
        expect(mocks.get.mock.calls.some(([url]) => url === '/api/workbench/mentions')).toBe(false);
        const toolbar = screen.getByRole('navigation', { name: '工作台视图' });
        expect(toolbar.firstElementChild?.contains(within(toolbar).getByRole('tablist'))).toBe(true);
        fireEvent.click(screen.getByRole('tab', { name: '列表' }));
        expect(await screen.findByLabelText('事项列表')).toBeTruthy();
        expect(window.localStorage.getItem('workbench.personal.display-mode')).toBe('list');
        fireEvent.click(screen.getByRole('tab', { name: '看板' }));
        expect(screen.getByRole('region', { name: '待处理' })).toBeTruthy();
    });
});

describe('工作看板已完成栏目', () => {
    it('即使没有工作项也展示近一周标识，其他栏目不展示', async () => {
        mocks.post.mockResolvedValue({ data: board([]) });
        mount();
        await screen.findByText('近一周');
        const completed = await screen.findByRole('region', { name: '已完成' });
        expect(within(completed).getByRole('button', { name: '收起本列任务' }).contains(within(completed).getByText('近一周'))).toBe(true);
        expect(within(completed).getByText('0')).toBeTruthy();
        for (const name of ['待处理', '处理中', '待完成']) {
            expect(within(screen.getByRole('region', { name })).queryByText('近一周')).toBeNull();
        }
    });
});

it('临时任务在需求组下方展示，并可独立折叠和展开', async () => {
    const data = board();
    Object.assign(data.columns[0], { missionCount: 1, missions: [{ id: 'mission', kind: 'mission', title: '我的临时任务', priority: 'P2', status: 'pending', updatedAt: generatedAt, assignee: { id: 'me', name: '我' } }] });
    mocks.post.mockResolvedValue({ data });
    mount();
    await screen.findByText('我的临时任务');
    const column = screen.getByRole('region', { name: '待处理' });
    const titles = within(column).getAllByRole('article').map(card => card.textContent);
    expect(titles[titles.length - 1]).toContain('我的临时任务');
    const toggle = within(column).getByRole('button', { name: '收起临时任务' });
    expect(toggle.getAttribute('aria-expanded')).toBe('true');
    fireEvent.click(toggle);
    expect(within(column).queryByText('我的临时任务')).toBeNull();
    expect(within(column).getByText('任务a')).toBeTruthy();
    const expand = within(column).getByRole('button', { name: '展开临时任务' });
    expect(expand.getAttribute('aria-expanded')).toBe('false');
    fireEvent.click(expand);
    expect(within(column).getByText('我的临时任务')).toBeTruthy();
});


it.each([
    ['2026-09-10T04:00:00.123456Z', true],
    ['2026-09-10T04:00:01.123456Z', false],
])('临时任务拖拽按工作台时间精度校验版本：%s', async (updatedAt, shouldSave) => {
    const mission = { ...card('mission'), source: 'independent' as const, updatedAt: generatedAt };
    let moved = false;
    mocks.get.mockResolvedValue({ data: {
        id: mission.id, spaceId: 'space', title: mission.title, status: 'pending',
        priority: 'P1', updatedAt, createdAt: generatedAt, members: [], businesses: [], estimateDays: null,
    } });
    mocks.patch.mockImplementation(async (_url, input) => {
        moved = true;
        return { data: { ...input, id: mission.id, spaceId: 'space', updatedAt } };
    });
    mocks.post.mockImplementation(async () => ({ data: board([{ ...mission, status: moved ? 'in_progress' : 'pending' }]) }));
    mount();
    await screen.findByText('任务mission');
    await act(async () => mocks.dragEnd!({ canceled: false, operation: {
        source: { data: { card: mission } }, target: { data: { status: 'in_progress' } },
    } }));
    if (shouldSave) {
        await waitFor(() => expect(mocks.patch).toHaveBeenCalledWith('/api/missions/mission', expect.objectContaining({ status: 'in_progress' })));
        await waitFor(() => expect(within(screen.getByRole('region', { name: '处理中' })).getByText('任务mission')).toBeTruthy());
    } else {
        await waitFor(() => expect(mocks.notify).toHaveBeenCalled());
        expect(mocks.patch).not.toHaveBeenCalled();
        expect(within(screen.getByRole('region', { name: '待处理' })).getByText('任务mission')).toBeTruthy();
    }
    expect(mocks.post.mock.calls.some(([url]) => url.endsWith('/transition'))).toBe(false);
});


describe('大数据看板渲染', () => {
    it('renders only the viewport for a full response and still opens the last card', async () => {
        mocks.post.mockResolvedValue({ data: board(Array.from({ length: 10000 }, (_, index) => card(`bulk-${index}`))) });
        mount();
        await screen.findByText('任务bulk-0');
        const lane = screen.getByRole('region', { name: '待处理' });
        expect(lane.querySelectorAll('[data-workbench-card-id]').length).toBeLessThan(30);
        expect(screen.queryByText('任务bulk-9999')).toBeNull();
        fireEvent.scroll(lane.querySelector('.workbench-lane-scroll')!, { target: { scrollTop: 10_000 * 78 } });
        const last = await screen.findByText('任务bulk-9999');
        fireEvent.click(last.closest('article')!);
        expect(new URLSearchParams(screen.getByTestId('location').textContent ?? '').get('workItem')).toBe('bulk-9999');
        expect(lane.querySelectorAll('[data-workbench-card-id]').length).toBeLessThan(30);
    });
});


it('preserves a draft title when its card scrolls outside the window', async () => {
    mocks.post.mockResolvedValue({ data: board(Array.from({ length: 1000 }, (_, index) => card(`edit-${index}`))) });
    mount();
    fireEvent.click(await screen.findByRole('button', { name: '任务edit-0' }));
    const editor = screen.getByRole('textbox', { name: '编辑工作项名称' });
    fireEvent.change(editor, { target: { value: '还未提交的草稿' } });
    const lane = screen.getByRole('region', { name: '待处理' });
    fireEvent.scroll(lane.querySelector('.workbench-lane-scroll')!, { target: { scrollTop: 500 * 78 } });
    await screen.findByText('任务edit-500');
    expect((screen.getByRole('textbox', { name: '编辑工作项名称' }) as HTMLInputElement).value).toBe('还未提交的草稿');
    expect(mocks.patch).not.toHaveBeenCalled();
    expect(lane.querySelectorAll('[data-workbench-card-id]').length).toBeLessThan(30);
});

it.each([null, 'passed'] as const)('验收任务完成受阻时只显示一条中文提示并恢复卡片（详情结果：%s）', async result => {
    const mission = { ...card('review'), source: 'independent' as const };
    mocks.get.mockResolvedValue({ data: {
        id: mission.id, spaceId: 'space', title: mission.title, status: 'pending', taskType: 'acceptance', missionVersion: 1,
        priority: 'P1', updatedAt: generatedAt, createdAt: generatedAt, members: [], businesses: [], estimateDays: null,
        acceptance: { requirementId: 'req', role: 'owner', assignmentState: 'assigned', result },
    } });
    mocks.patch.mockRejectedValue(new Error('acceptance operation invalid in current task state: 请先选择验收结果，再将任务标记为已完成'));
    mocks.post.mockResolvedValue({ data: board([mission]) });
    mount();
    await screen.findByText('任务review');
    await act(async () => mocks.dragEnd!({ canceled: false, operation: {
        source: { data: { card: mission } }, target: { data: { status: 'completed' } },
    } }));
    await waitFor(() => expect(mocks.notify).toHaveBeenCalledTimes(1));
    expect(mocks.notify).toHaveBeenCalledWith({ type: 'warning', message: '请先打开任务详情选择验收结果，再将任务标记为已完成；卡片已恢复至「待处理」' });
    if (result) {
        expect(mocks.patch).toHaveBeenCalledWith('/api/missions/review', expect.objectContaining({ status: 'completed' }), { skipErrorToast: true });
    } else {
        expect(mocks.patch).not.toHaveBeenCalled();
    }
    expect(within(screen.getByRole('region', { name: '待处理' })).getByText('任务review')).toBeTruthy();
    expect(within(screen.getByRole('region', { name: '已完成' })).queryByText('任务review')).toBeNull();
});

it('临时任务排期编辑提交有效日期到 mission 接口', async () => {
    const mission = { ...card('mission'), source: 'independent' as const };
    mocks.get.mockResolvedValue({ data: {
        id: mission.id, spaceId: 'space', title: mission.title, status: 'pending',
        priority: 'P1', updatedAt: generatedAt, createdAt: generatedAt, members: [], businesses: [], estimateDays: null,
    } });
    mocks.patch.mockResolvedValue({ data: { id: mission.id, title: mission.title, status: 'pending', priority: 'P1', updatedAt: generatedAt } });
    mocks.post.mockResolvedValue({ data: board([mission]) });
    mount();
    fireEvent.click(await screen.findByRole('button', { name: '选择测试排期' }));
    await waitFor(() => expect(mocks.patch).toHaveBeenCalledWith('/api/missions/mission', expect.objectContaining({
        plannedStartAt: '2026-09-10T00:00:00.000Z', plannedEndAt: '2026-09-11T00:00:00.000Z',
    })));
});


function bugCard(bugStatus = 'new', status: BoardStatus = 'pending'): BoardCard {
    return { ...card('bug:bug-1', status), kind: 'bug', title: '缺陷标题', bug: { id: 'bug-1', status: bugStatus, severity: 'trivial', discoveryPhase: 'prod' }, priority: 'P4' };
}
async function dropBug(item: BoardCard, targetStatus: BoardStatus) {
    await act(async () => mocks.dragEnd!({ canceled: false, operation: { source: { data: { card: item } }, target: { data: { status: targetStatus } } } }));
}

describe('FEAT-d230 Bug 工作台用户出口', () => {
    it('opens Bug by its aggregate ID with a 70vw closable overlay and no stale comment tab', async () => {
        mocks.post.mockResolvedValue({ data: board([bugCard()]) });
        mount('?comment=old&parentComment=old&workItem=old');
        fireEvent.click((await screen.findByText('缺陷标题')).closest('article')!);
        const drawer = await screen.findByRole('dialog', { name: 'Bug详情' });
        expect(drawer.textContent).toContain('bug-1');
        expect(drawer.dataset).toMatchObject({ width: '70vw', overlay: 'true', outside: 'true' });
        expect(drawer.dataset.comment).toBeUndefined();
        expect(new URLSearchParams(screen.getByTestId('location').textContent!).get('bug')).toBe('bug-1');
        fireEvent.click(within(drawer).getByRole('button', { name: '关闭Bug详情' }));
        await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Bug详情' })).toBeNull());
        expect(screen.getByText('缺陷标题')).toBeTruthy();
    });
    it('saves Bug title through PATCH bugs without opening detail', async () => {
        mocks.post.mockResolvedValue({ data: board([bugCard()]) });
        mocks.patch.mockResolvedValue({ data: { id: 'bug-1', title: '修复后的标题', updatedAt: generatedAt } });
        mount();
        fireEvent.click(await screen.findByRole('button', { name: '缺陷标题' }));
        const editor = screen.getByRole('textbox', { name: '编辑工作项名称' });
        fireEvent.change(editor, { target: { value: '修复后的标题' } });
        fireEvent.blur(editor);
        await waitFor(() => expect(mocks.patch).toHaveBeenCalledWith('/api/bugs/bug-1', { title: '修复后的标题' }));
        expect(screen.queryByRole('dialog', { name: 'Bug详情' })).toBeNull();
        expect(mocks.patch.mock.calls.some(([url]) => url.includes('work-items'))).toBe(false);
    });
    it('rejects blank Bug titles with a toast and no save request', async () => {
        mocks.post.mockResolvedValue({ data: board([bugCard()]) });
        mount();
        fireEvent.click(await screen.findByRole('button', { name: '缺陷标题' }));
        const editor = screen.getByRole('textbox', { name: '编辑工作项名称' });
        fireEvent.change(editor, { target: { value: '   ' } });
        fireEvent.blur(editor);
        expect(mocks.patch).not.toHaveBeenCalled();
        expect(mocks.notify).toHaveBeenCalled();
        expect(screen.getByText('缺陷标题')).toBeTruthy();
    });
    it('rolls back a rejected Bug title update and shows a toast', async () => {
        mocks.post.mockResolvedValue({ data: board([bugCard()]) });
        mocks.patch.mockRejectedValue(new Error('forbidden'));
        mount();
        fireEvent.click(await screen.findByRole('button', { name: '缺陷标题' }));
        const editor = screen.getByRole('textbox', { name: '编辑工作项名称' });
        fireEvent.change(editor, { target: { value: '不能保存' } });
        fireEvent.blur(editor);
        await waitFor(() => expect(mocks.notify).toHaveBeenCalled());
        expect(screen.getByText('缺陷标题')).toBeTruthy();
        expect(screen.queryByText('不能保存')).toBeNull();
    });
    it('adds a Bug assignee without dropping existing assignees and refreshes membership', async () => {
        let changed = false;
        mocks.post.mockImplementation(async () => ({ data: board(changed ? [] : [{ ...bugCard(), assigneeUserIds: ['user-1', 'user-3'] }]) }));
        mocks.patch.mockImplementation(async () => { changed = true; return { data: { id: 'bug-1', updatedAt: generatedAt } }; });
        mount();
        await screen.findByText('缺陷标题');
        fireEvent.click(screen.getByRole('button', { name: '负责人' }));
        const picker = screen.getByRole('listbox') as HTMLSelectElement;
        expect([...picker.selectedOptions].map(option => option.value)).toEqual(['user-1', 'user-3']);
        (screen.getByRole('option', { name: '新负责人' }) as HTMLOptionElement).selected = true;
        fireEvent.change(picker);
        await waitFor(() => expect(mocks.patch).toHaveBeenCalledWith('/api/bugs/bug-1', { assigneeUserIds: ['user-1', 'user-3', 'user-2'] }));
        await waitFor(() => expect(screen.queryByText('缺陷标题')).toBeNull());
        expect(screen.queryByRole('dialog', { name: 'Bug详情' })).toBeNull();
    });
    it.each([false, true])('saves the remaining Bug assignees and restores all selections on failure (failure=%s)', async (fails) => {
        const original = { ...bugCard(), assigneeUserIds: ['user-1', 'user-3'], assignees: [
            { id: 'user-1', name: '原经办人' }, { id: 'user-3', name: '另一经办人' },
        ] };
        let saved = false;
        mocks.post.mockImplementation(async () => ({ data: board([saved
            ? { ...original, assignee: original.assignees[1], assigneeUserIds: ['user-3'], assignees: [original.assignees[1]] }
            : original]) }));
        mocks.patch.mockImplementation(async () => {
            if (fails) throw new Error('save failed');
            saved = true;
            return { data: { id: 'bug-1', updatedAt: generatedAt } };
        });
        mount();
        fireEvent.click(await screen.findByRole('button', { name: '负责人' }));
        const picker = screen.getByRole('listbox') as HTMLSelectElement;
        (screen.getByRole('option', { name: '原经办人' }) as HTMLOptionElement).selected = false;
        fireEvent.change(picker);
        await waitFor(() => expect(mocks.patch).toHaveBeenCalledWith('/api/bugs/bug-1', { assigneeUserIds: ['user-3'] }));
        await waitFor(() => expect((screen.getByRole('button', { name: '负责人' }) as HTMLButtonElement).disabled).toBe(false));
        fireEvent.click(screen.getByRole('button', { name: '负责人' }));
        expect([...(screen.getByRole('listbox') as HTMLSelectElement).selectedOptions].map(option => option.value))
            .toEqual(fails ? ['user-1', 'user-3'] : ['user-3']);
        if (fails) expect(mocks.notify).toHaveBeenCalledWith(expect.objectContaining({ type: 'error' }));
    });
    it.each([
        ['new', 'pending', 'in_progress', 'handling'],
        ['new', 'pending', 'pending_review', 'resolved'],
        ['closed', 'completed', 'pending', 'reopened'],
        ['resolved', 'pending_review', 'completed', 'closed'],
    ] as const)('moves %s to %s → %s using PUT bugs status', async (state, source, target, next) => {
        const base = bugCard(state, source);
        const item = { ...base, bug: { ...base.bug!, discoveryPhase: 'test' } };
        let moved = false;
        mocks.post.mockImplementation(async () => ({ data: board([moved ? bugCard(next, target) : item]) }));
        mocks.put.mockImplementation(async () => { moved = true; return { data: { id: 'bug-1', status: next, updatedAt: generatedAt } }; });
        mount();
        await screen.findByText('缺陷标题');
        await dropBug(item, target);
        await waitFor(() => expect(mocks.put).toHaveBeenCalledWith('/api/bugs/bug-1/status', expect.objectContaining({ status: next })));
        expect(mocks.post.mock.calls.some(([url]) => url.endsWith('/transition'))).toBe(false);
        const labels = { pending: '待处理', in_progress: '处理中', pending_review: '待完成', completed: '已完成' };
        await waitFor(() => expect(within(screen.getByRole('region', { name: labels[target] })).getByText('缺陷标题')).toBeTruthy());
    });
    it.each([
        ['prod', 'handling', 'in_progress', 'pending_review'],
        ['prod', 'handling', 'in_progress', 'completed'],
        ['prod', 'resolved', 'pending_review', 'completed'],
        ['canary', 'handling', 'in_progress', 'pending_review'],
        ['canary', 'handling', 'in_progress', 'completed'],
        ['canary', 'resolved', 'pending_review', 'completed'],
    ] as const)('blocks %s %s → %s → %s without sending requests', async (phase, state, source, target) => {
        const labels = { in_progress: '处理中', pending_review: '待完成' };
        const base = bugCard(state, source);
        const item = { ...base, bug: { ...base.bug!, discoveryPhase: phase } };
        mocks.post.mockResolvedValue({ data: board([item]) });
        mount();
        await screen.findByText('缺陷标题');
        await dropBug(item, target);
        expect(mocks.put).not.toHaveBeenCalled();
        expect(mocks.notify).toHaveBeenCalledWith({ type: 'warning', message: '生产、灰度Bug请在Bug详情页补充复盘字段与更新状态' });
        expect(within(screen.getByRole('region', { name: labels[source] })).getByText('缺陷标题')).toBeTruthy();
    });
    it('rejects new → completed instead of bypassing the Bug FSM', async () => {
        mocks.post.mockResolvedValue({ data: board([bugCard()]) });
        mount();
        await screen.findByText('缺陷标题');
        await dropBug(bugCard(), 'completed');
        expect(mocks.put).not.toHaveBeenCalled();
        expect(mocks.post.mock.calls.some(([url]) => url.endsWith('/transition'))).toBe(false);
        expect(mocks.notify).toHaveBeenCalled();
        expect(within(screen.getByRole('region', { name: '待处理' })).getByText('缺陷标题')).toBeTruthy();
    });
    it('rolls back a failed Bug status update to its original column', async () => {
        mocks.post.mockResolvedValue({ data: board([bugCard()]) });
        mocks.put.mockRejectedValue(new Error('missing business line'));
        mount();
        await screen.findByText('缺陷标题');
        await dropBug(bugCard(), 'in_progress');
        await waitFor(() => expect(mocks.put).toHaveBeenCalledWith('/api/bugs/bug-1/status', expect.objectContaining({ status: 'handling' })));
        await waitFor(() => expect(mocks.notify).toHaveBeenCalled());
        expect(within(screen.getByRole('region', { name: '待处理' })).getByText('缺陷标题')).toBeTruthy();
        expect(within(screen.getByRole('region', { name: '处理中' })).queryByText('缺陷标题')).toBeNull();
    });
    it('keeps fixed production and unlinked Bug groups independently collapsed', async () => {
        const prod = { ...bugCard(), parentRequirementId: undefined, parentRequirementTitle: undefined };
        const unlinked = { ...prod, id: 'bug:bug-2', title: '非生产缺陷', bug: { ...prod.bug!, id: 'bug-2', discoveryPhase: 'test' } };
        const data = board([]);
        data.columns[0] = { status: 'pending', count: 2, groups: [
            { kind: 'production_bug', requirementTitle: '生产Bug', cards: [prod] },
            { kind: 'unlinked_bug', requirementTitle: '未关联需求的Bug', cards: [unlinked] },
        ] };
        mocks.post.mockResolvedValue({ data });
        mount();
        await screen.findByText('缺陷标题');
        fireEvent.click(screen.getByRole('button', { name: '收起生产Bug' }));
        expect(screen.queryByText('缺陷标题')).toBeNull();
        expect(screen.getByText('非生产缺陷')).toBeTruthy();
        cleanup();
        mount();
        await screen.findByText('非生产缺陷');
        expect(screen.queryByText('缺陷标题')).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '展开生产Bug' }));
        expect(screen.getByText('缺陷标题')).toBeTruthy();
    });
    it('collapses all group cards while preserving requirement headers, lanes and counts across mounting', async () => {
        mocks.post.mockResolvedValue({ data: board() });
        mount();
        await screen.findByText('任务a');
        const collapseButton = screen.getByRole('button', { name: '一键收起' });
        expect(collapseButton.getAttribute('aria-expanded')).toBe('true');
        expect(collapseButton.querySelector('.tabler-icon-layout-navbar-collapse')).toBeTruthy();
        fireEvent.click(collapseButton);
        const expandButton = screen.getByRole('button', { name: '一键展开' });
        expect(expandButton.getAttribute('aria-expanded')).toBe('false');
        expect(expandButton.querySelector('.tabler-icon-layout-bottombar-collapse')).toBeTruthy();
        expect(screen.queryByText('任务a')).toBeNull();
        expect(screen.queryByText('任务b')).toBeNull();
        for (const name of ['待处理', '处理中']) {
            const lane = within(screen.getByRole('region', { name }));
            expect(lane.getByText('工作台体验优化需求')).toBeTruthy();
            expect(lane.getByText('1')).toBeTruthy();
            expect(lane.getByRole('button', { name: '展开工作台体验优化需求' }).getAttribute('aria-expanded')).toBe('false');
        }
        cleanup();
        mount();
        await screen.findByRole('button', { name: '一键展开' });
        expect(screen.queryByText('任务a')).toBeNull();
        expect(screen.getAllByText('工作台体验优化需求')).toHaveLength(2);
        fireEvent.click(screen.getByRole('button', { name: '一键展开' }));
        expect(await screen.findByText('任务a')).toBeTruthy();
        expect(screen.getByRole('button', { name: '一键收起' }).querySelector('.tabler-icon-layout-navbar-collapse')).toBeTruthy();
        expect(screen.getByText('任务b')).toBeTruthy();
        fireEvent.click(within(screen.getByRole('region', { name: '待处理' })).getByRole('button', { name: '收起工作台体验优化需求' }));
        expect(screen.queryByText('任务a')).toBeNull();
        expect(screen.getByText('任务b')).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: '一键收起' }));
        expect(screen.queryByText('任务b')).toBeNull();
    });
});


describe('工作台埋点触发边界', () => {
    it('reports a title click separately from the resulting detail and does not count collapse as title click', async () => {
        mount();
        await screen.findByText('任务a');
        vi.mocked(reportWorkbenchEvent).mockClear();
        fireEvent.click(collapseControl(screen.getByRole('region', { name: '待处理' })));
        expect(reportWorkbenchEvent).not.toHaveBeenCalledWith(WORKBENCH_EVENTS.REQUIREMENT_TITLE_CLICK, expect.anything());
        fireEvent.click(within(screen.getByRole('region', { name: '待处理' })).getByRole('button', { name: '工作台体验优化需求' }));
        await screen.findByRole('dialog', { name: '需求详情' });
        expect(reportWorkbenchEvent).toHaveBeenCalledWith(WORKBENCH_EVENTS.REQUIREMENT_TITLE_CLICK, { req_title: '工作台体验优化需求' });
        expect(reportWorkbenchEvent).toHaveBeenCalledWith(WORKBENCH_EVENTS.DETAIL_OPEN, expect.objectContaining({ entity_type: 'requirement', target: 'requirement_drawer', lane: 'pending' }));
    });
    it('reports the effective filter key without removed tab events', async () => {
        mount();
        await screen.findByText('任务a');
        vi.mocked(reportWorkbenchEvent).mockClear();
        expect(reportWorkbenchEvent).not.toHaveBeenCalledWith(WORKBENCH_EVENTS.TAB_SWITCH, expect.anything());
        await chooseFilter('overdue');
        expect(reportWorkbenchEvent).toHaveBeenCalledWith(WORKBENCH_EVENTS.FILTER_SELECT, { filter_key: 'overdue' });
        expect(reportWorkbenchEvent).not.toHaveBeenCalledWith(WORKBENCH_EVENTS.TAB_SWITCH, expect.anything());
    });
    it('does not report a drag result until the cross-lane mutation succeeds', async () => {
        const result = deferred<{ data: { id: string; updatedAt: string } }>();
        mocks.post.mockImplementation((url: string) => url.endsWith('/transition') ? result.promise : Promise.resolve({ data: board() }));
        mount();
        await screen.findByText('任务a');
        vi.mocked(reportWorkbenchEvent).mockClear();
        await act(async () => mocks.dragEnd!({ canceled: false, operation: { source: { data: { card: card('a') } }, target: { data: { status: 'in_progress' } } } }));
        expect(reportWorkbenchEvent).not.toHaveBeenCalledWith(WORKBENCH_EVENTS.CARD_DRAG_DROP_RESULT, expect.anything());
        await act(async () => result.resolve({ data: { id: 'a', updatedAt: generatedAt } }));
        await waitFor(() => expect(reportWorkbenchEvent).toHaveBeenCalledWith(WORKBENCH_EVENTS.CARD_DRAG_DROP_RESULT, expect.objectContaining({ from_lane: 'pending', to_lane: 'in_progress', changed: true, reorder_only: false })));
    });
    it('does not count canceled or invalid drops and preserves booleans for an unchanged drop', async () => {
        mount(); await screen.findByText('任务a'); vi.mocked(reportWorkbenchEvent).mockClear();
        await act(async () => mocks.dragEnd!({ canceled: true, operation: { source: { data: { card: card('a') } }, target: { data: { status: 'in_progress' } } } }));
        expect(reportWorkbenchEvent).not.toHaveBeenCalledWith(WORKBENCH_EVENTS.CARD_DRAG_DROP_RESULT, expect.anything());
        await act(async () => mocks.dragEnd!({ canceled: false, operation: { source: { data: { card: card('a') } }, target: { data: { status: 'pending' } } } }));
        expect(reportWorkbenchEvent).toHaveBeenCalledWith(WORKBENCH_EVENTS.CARD_DRAG_DROP_RESULT, expect.objectContaining({ changed: false, reorder_only: false }));
    });
});


it('records successful schedule saves only after the server has confirmed them', async () => {
    const result = deferred<{ data: { id: string; updatedAt: string } }>();
    mocks.patch.mockReturnValue(result.promise);
    mount(); await screen.findByText('任务a'); vi.mocked(reportWorkbenchEvent).mockClear();
    fireEvent.click(await within(screen.getByRole('region', { name: '待处理' })).findByRole('button', { name: '选择测试排期' }));
    await waitFor(() => expect(mocks.patch).toHaveBeenCalled());
    expect(reportWorkbenchEvent).not.toHaveBeenCalledWith(WORKBENCH_EVENTS.SCHEDULE_UPDATE_RESULT, expect.anything());
    await act(async () => result.resolve({ data: { id: 'a', updatedAt: generatedAt } }));
    await waitFor(() => expect(reportWorkbenchEvent).toHaveBeenCalledWith(WORKBENCH_EVENTS.SCHEDULE_UPDATE_RESULT, { entity_type: 'task', schedule_state: 'scheduled' }));
});
it('does not turn failed schedule or drag mutations into successful analytics results', async () => {
    mocks.patch.mockRejectedValue(new Error('save failed'));
    mount(); await screen.findByText('任务a'); vi.mocked(reportWorkbenchEvent).mockClear();
    fireEvent.click(await within(screen.getByRole('region', { name: '待处理' })).findByRole('button', { name: '选择测试排期' }));
    await waitFor(() => expect(mocks.notify).toHaveBeenCalledWith(expect.objectContaining({ type: 'error' })));
    expect(reportWorkbenchEvent).not.toHaveBeenCalledWith(WORKBENCH_EVENTS.SCHEDULE_UPDATE_RESULT, expect.anything());
    mocks.post.mockImplementation((url: string) => url.endsWith('/transition') ? Promise.reject(new Error('move failed')) : Promise.resolve({ data: board() }));
    await act(async () => mocks.dragEnd!({ canceled: false, operation: { source: { data: { card: card('a') } }, target: { data: { status: 'in_progress' } } } }));
    await waitFor(() => expect(mocks.notify).toHaveBeenCalledWith(expect.objectContaining({ type: 'warning' })));
    expect(reportWorkbenchEvent).not.toHaveBeenCalledWith(WORKBENCH_EVENTS.CARD_DRAG_DROP_RESULT, expect.anything());
});


it.each(['mouse','keyboard'])('验收卡片禁用通用编辑和拖拽，可通过 %s 打开原详情',async(mode)=>{
 const acceptance={id:'review',kind:'mission',taskType:'acceptance',canEdit:false,title:'【产品验收复核】REQ-1',priority:'P2',status:'pending',updatedAt:generatedAt,assignee:{id:'me',name:'我'}};
 const data=board([]);Object.assign(data.columns[0],{missionCount:1,missions:[acceptance]});mocks.post.mockResolvedValue({data});
 mocks.get.mockResolvedValue({data:{id:'review',spaceId:'space-review',title:acceptance.title,taskType:'acceptance',status:'pending',priority:'P2',createdAt:generatedAt,updatedAt:generatedAt,missionVersion:1,members:[],businesses:[],acceptance:{missionVersion:1,resultVersion:0,result:null,assignmentState:'assigned',canSubmitAcceptance:true,canComplete:true,canManage:false}}});
 mount();const title=await screen.findByRole('button',{name:acceptance.title});const article=title.closest('article')!;
 expect(screen.getByRole('group',{name:`${acceptance.title}，不可拖动`})).toBeTruthy();fireEvent.click(title);
 expect(screen.queryByRole('textbox',{name:'编辑工作项名称'})).toBeNull();
 await act(async()=>mocks.dragEnd!({canceled:false,operation:{source:{data:{card:{...acceptance,kind:'task',source:'independent'}}},target:{data:{status:'in_progress'}}}}));
 expect(mocks.patch).not.toHaveBeenCalled();expect(mocks.post.mock.calls.some(([url])=>url.endsWith('/transition'))).toBe(false);
 expect(screen.getByTestId('location').textContent).not.toContain('independentTask=review');
 if(mode==='keyboard'){const entry=screen.getByRole('group',{name:`${acceptance.title}，不可拖动`});expect(entry.getAttribute('tabindex')).toBe('0');fireEvent.keyDown(entry,{key:'Enter'});}else fireEvent.click(article);
 await waitFor(()=>expect(screen.getByTestId('location').textContent).toContain('independentTask=review'));
 expect(screen.getByTestId('location').textContent).toContain('spaceId=space-review');expect(mocks.patch).not.toHaveBeenCalled();
});

describe('个人工作台展示模式', () => {
    it('列表需求标题打开同一需求详情，独立折叠按钮不触发详情', async () => {
        mocks.post.mockResolvedValue({ data: board([{ ...card('a'), workItemNo: 'TASK-20', recommendationRank: 3 }]) });
        mount();
        await screen.findByText('任务a');
        fireEvent.click(screen.getByRole('tab', { name: '列表' }));
        expect(screen.getByRole('button', { name: '复制工作项编号：TASK-20' })).toBeTruthy();
        expect(screen.getByLabelText('推荐处理顺序 3')).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: '收起工作台体验优化需求' }));
        expect(screen.queryByRole('dialog', { name: '需求详情' })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '工作台体验优化需求' }));
        expect(await screen.findByRole('dialog', { name: '需求详情' })).toBeTruthy();
        const params = new URLSearchParams(screen.getByTestId('location').textContent ?? '');
        expect(params.get('requirement')).toBe('req-1');
        expect(params.has('workItem')).toBe(false);
        expect(reportWorkbenchEvent).toHaveBeenCalledWith(WORKBENCH_EVENTS.REQUIREMENT_TITLE_CLICK, { req_title: '工作台体验优化需求' });
    });

    it('日历自动合并后续看板页，未排期数量包含后续页', async () => {
        const first = board([card('a')]);
        Object.assign(first.columns[0], { hasMore: true, nextCursor: 'page2', count: 2 });
        mocks.post.mockImplementation(async (_url, input) => ({ data: input.cursor
            ? { generatedAt, column: board([card('b')]).columns[0] } : first }));
        mount();
        await screen.findByText('任务a');
        fireEvent.click(screen.getByRole('tab', { name: '日历' }));
        fireEvent.click(await screen.findByRole('button', { name: '未排期 · 2' }));
        const popup = within(await screen.findByRole('dialog', { name: '未排期 · 2' }));
        expect(popup.getAllByRole('button', { name: /任务[ab].*待处理/ }).map(node => node.textContent?.match(/任务[ab]/)?.[0])).toEqual(['任务a', '任务b']);
        expect(boardCalls()).toHaveLength(2);
    });

    it('列表内可修正日期并在保存失败后重试，保留版本检查', async () => {
        mocks.patch.mockRejectedValueOnce(new Error('conflict'));
        mount();
        await screen.findByText('任务a');
        fireEvent.click(screen.getByRole('tab', { name: '列表' }));
        fireEvent.click(screen.getByRole('button', { name: '编辑排期：任务a' }));
        const form = within(await screen.findByRole('dialog', { name: '编辑排期' }));
        fireEvent.change(form.getByLabelText('开始日期'), { target: { value: '2026-11-10' } });
        fireEvent.change(form.getByLabelText('结束日期'), { target: { value: '2026-11-09' } });
        expect((form.getByRole('button', { name: '保存' }) as HTMLButtonElement).disabled).toBe(true);
        fireEvent.change(form.getByLabelText('结束日期'), { target: { value: '2026-11-11' } });
        fireEvent.click(form.getByRole('button', { name: '保存' }));
        await form.findByText('排期保存失败，请重试');
        fireEvent.click(form.getByRole('button', { name: '保存' }));
        await waitFor(() => expect(screen.queryByRole('dialog', { name: '编辑排期' })).toBeNull());
        expect(mocks.patch).toHaveBeenCalledTimes(2);
        expect(mocks.patch).toHaveBeenLastCalledWith('/api/work-items/a', {
            planned_start_at: '2026-11-10T00:00:00+08:00', planned_end_at: '2026-11-11T23:59:59+08:00', expected_updated_at: generatedAt,
        });
    });

    it('保留原始组内顺序、编号和推荐位次，筛选复用同一查询且保留详情入口', async () => {
        const first = { ...card('a'), workItemNo: 'TASK-20', recommendationRank: 4 };
        const second = { ...card('b'), workItemNo: 'TASK-10', priority: 'P0' };
        mocks.post.mockResolvedValue({ data: board([first, second]) });
        mount();
        await screen.findByText('任务a');
        fireEvent.click(screen.getByRole('tab', { name: '列表' }));
        expect(screen.getByLabelText('事项列表').textContent).toMatch(/#4.*任务a.*TASK-20.*任务b.*TASK-10/);
        expect(boardCalls()).toHaveLength(1);
        fireEvent.click(screen.getByRole('button', { name: '收起工作台体验优化需求' }));
        expect(screen.getByRole('button', { name: '展开工作台体验优化需求' }).getAttribute('aria-expanded')).toBe('false');
        await chooseFilter('task');
        expect(last(boardCalls())?.[1]).toEqual({ quickFilter: 'task' });
        fireEvent.click(screen.getByRole('tab', { name: '日历' }));
        fireEvent.click(await screen.findByRole('button', { name: '未排期 · 2' }));
        const popup = await screen.findByRole('dialog', { name: '未排期 · 2' });
        fireEvent.click(within(popup).getByRole('button', { name: /任务a.*工作台体验优化需求/ }));
        expect(await screen.findByRole('dialog', { name: '需求详情' })).toBeTruthy();
        expect(screen.getByTestId('location').textContent).toContain('workItem=a');
    });
});

describe('工作台跨模式搜索工具栏', () => {
    it('按编号搜索并在三个模式中保留条件，清除后恢复原始顺序', async () => {
        const data = board([{ ...card('a'), workItemNo: 'WI-108', recommendationRank: 3 }, { ...card('b'), workItemNo: 'WI-200' }]);
        mocks.post.mockResolvedValue({ data });
        mount(); await screen.findByText('任务a');
        fireEvent.change(screen.getByRole('searchbox', { name: '搜索工作项' }), { target: { value: ' wi-108 ' } });
        expect(screen.getByText('任务a')).toBeTruthy();
        expect(screen.queryByText('任务b')).toBeNull();
        expect(screen.getByText('找到 1 项')).toBeTruthy();
        expect(within(screen.getByRole('group', { name: '看板工具栏' })).getByRole('button', { name: '筛选' })).toBeTruthy();
        fireEvent.click(screen.getByRole('tab', { name: '列表' }));
        expect((screen.getByRole('searchbox') as HTMLInputElement).value).toBe(' wi-108 ');
        expect(screen.getByLabelText('事项列表').textContent).toContain('任务a');
        expect(screen.queryByText('任务b')).toBeNull();
        expect(within(screen.getByRole('group', { name: '列表工具栏' })).getByRole('button', { name: '一键收起' })).toBeTruthy();
        fireEvent.click(screen.getByRole('tab', { name: '日历' }));
        expect((screen.getByRole('searchbox') as HTMLInputElement).value).toBe(' wi-108 ');
        fireEvent.click(screen.getByRole('button', { name: '未排期 · 1' }));
        expect(within(screen.getByRole('dialog', { name: '未排期 · 1' })).getByText('任务a')).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: '关闭浮层' }));
        fireEvent.click(screen.getByRole('tab', { name: '列表' }));
        fireEvent.click(screen.getByRole('button', { name: '清空搜索' }));
        expect(screen.getByLabelText('事项列表').textContent).toMatch(/任务a.*WI-108.*任务b.*WI-200/);
        expect(boardCalls()).toHaveLength(1);
    });

    it('搜索所属需求和 BUG 编号，空结果可恢复，并与快捷筛选叠加', async () => {
        const bug = { ...card('bug'), kind: 'bug' as const, title: '登录异常', bug: { id: 'bug', bugNo: 'BUG-88', status: 'pending' }, parentRequirementNo: 'REQ-90' };
        mocks.post.mockImplementation(async (_url, input) => ({ data: board(input.quickFilter === 'bug' ? [bug] : [card('a'), bug]) }));
        mount(); await screen.findByText('任务a');
        const search = screen.getByRole('searchbox');
        fireEvent.change(search, { target: { value: '工作台体验' } });
        expect(screen.getByText('找到 2 项')).toBeTruthy();
        fireEvent.change(search, { target: { value: 'req-90' } });
        expect(screen.getByText('登录异常')).toBeTruthy();
        expect(screen.queryByText('任务a')).toBeNull();
        fireEvent.change(search, { target: { value: '不存在的事项' } });
        expect(screen.getByText('未找到匹配事项')).toBeTruthy();
        fireEvent.change(search, { target: { value: 'bug-88' } });
        await chooseFilter('bug');
        await waitFor(() => expect(last(boardCalls())?.[1]).toEqual({ quickFilter: 'bug' }));
        expect((search as HTMLInputElement).value).toBe('bug-88');
        expect(await screen.findByText('登录异常')).toBeTruthy();
    });

    it('搜索自动加载后续页，不把尚未加载的匹配事项误判为空', async () => {
        const initial = board([card('a')]);
        Object.assign(initial.columns[0], { hasMore: true, nextCursor: 'search-page2', count: 2 });
        const page = deferred<{ data: BoardColumnPageResponse }>();
        mocks.post.mockImplementation(async (_url, input) => input.cursor ? page.promise : { data: initial });
        mount(); await screen.findByText('任务a');
        fireEvent.change(screen.getByRole('searchbox'), { target: { value: '后页' } });
        await waitFor(() => expect(boardCalls().some(([, input]) => input.cursor === 'search-page2')).toBe(true));
        expect(screen.getByText('正在搜索全部事项…')).toBeTruthy();
        expect(screen.queryByText('未找到匹配事项')).toBeNull();
        await act(async () => page.resolve({ data: { generatedAt, column: board([card('后页')]).columns[0] } }));
        expect(await screen.findByText('任务后页')).toBeTruthy();
        expect(screen.getByText('找到 1 项')).toBeTruthy();
    });

    it('搜索分页失败保留输入并支持重试', async () => {
        const initial = board([card('a')]);
        Object.assign(initial.columns[0], { hasMore: true, nextCursor: 'page2', count: 2 });
        let failed = false;
        mocks.post.mockImplementation(async (_url, input) => {
            if (input.cursor && !failed) { failed = true; throw new Error('offline'); }
            return { data: input.cursor ? { generatedAt, column: board([card('后页')]).columns[0] } : initial };
        });
        mount(); await screen.findByText('任务a');
        fireEvent.change(screen.getByRole('searchbox'), { target: { value: '后页' } });
        fireEvent.click(await screen.findByRole('button', { name: '重试搜索' }));
        expect((screen.getByRole('searchbox') as HTMLInputElement).value).toBe('后页');
        expect(await screen.findByText('任务后页')).toBeTruthy();
    });
});

it.each(['列表', '日历'])('%s 筛选加载中保持搜索筛选可操作，旧结果只读', async mode => {
    const pending = deferred<{ data: BoardResponse }>();
    mocks.post.mockImplementation(async (_url, input) => input.quickFilter === 'task' ? pending.promise : { data: board() });
    mount(); await screen.findByText('任务a');
    fireEvent.click(screen.getByRole('tab', { name: mode }));
    await chooseFilter('task');
    await screen.findByText('正在更新筛选，暂时显示上次结果');
    expect(screen.getByRole('searchbox').closest('[inert]')).toBeNull();
    expect(screen.getByRole('button', { name: '筛选' }).closest('[inert]')).toBeNull();
    expect(document.querySelector(mode === '列表' ? '.wbv-list' : '.wbv-calendar-stage')?.hasAttribute('inert')).toBe(true);
    fireEvent.change(screen.getByRole('searchbox'), { target: { value: '任务a' } });
    await act(async () => pending.resolve({ data: board() }));
    expect(await screen.findByText('找到 1 项')).toBeTruthy();
});

describe('工作台更多显示设置', () => {
    async function chooseMore(name: string) {
        fireEvent.click(screen.getByRole('button', { name: '工作台更多选项' }));
        fireEvent.click(await screen.findByRole(name === '隐藏已完成任务' ? 'switch' : 'button', { name }));
    }
    it('shows the requested defaults and restores their switch directions', async () => {
        mount();
        await screen.findByText('任务a');
        const checkDefaults = async () => {
            fireEvent.click(screen.getByRole('button', { name: '工作台更多选项' }));
            expect(screen.queryByRole('switch', { name: '包含测试空间数据' })).toBeNull();
            expect(screen.queryByRole('switch', { name: '仅显示当前阶段任务' })).toBeNull();
            expect((screen.getByRole('switch', { name: '隐藏已完成任务' }) as HTMLInputElement).checked).toBe(false);
            fireEvent.keyDown(screen.getByRole('switch', { name: '隐藏已完成任务' }), { key: 'Escape' });
            await waitFor(() => expect(screen.queryByRole('group', { name: '工作台显示设置' })).toBeNull());
        };
        await checkDefaults();
        await chooseMore('隐藏已完成任务');
        await chooseMore('恢复默认设置');
        await checkDefaults();
    });
    function stageCard(id: string, status: BoardStatus = 'pending') {
        return { ...card(id, status), scheduleStart: new Date().toISOString().slice(0, 10), scheduleEnd: new Date().toISOString().slice(0, 10) };
    }
    it('ignores a previously enabled current-stage preference in board, list and calendar', async () => {
        const previousUser = useCurrentUserStore.getState().user;
        const user = { ...previousUser, userId: 'legacy-stage-user' } as NonNullable<typeof previousUser>;
        useCurrentUserStore.setState({ user });
        localStorage.setItem(workbenchPreferencesKey(user.userId), JSON.stringify({ currentStageOnly: true, showCompleted: true }));
        mocks.post.mockImplementation(async (_url, body) => ({ data: board(body.currentStageOnly ? [stageCard('开发')] : [stageCard('开发'), stageCard('发布')]) }));
        try {
            mount();
            await screen.findByText('任务发布');
            fireEvent.click(screen.getByRole('button', { name: '工作台更多选项' }));
            expect(screen.queryByRole('switch', { name: '仅显示当前阶段任务' })).toBeNull();
            expect(screen.getByRole('button', { name: '恢复默认设置' }).hasAttribute('disabled')).toBe(true);
            fireEvent.keyDown(screen.getByRole('switch', { name: '隐藏已完成任务' }), { key: 'Escape' });
            for (const mode of ['列表', '日历', '看板']) {
                fireEvent.click(screen.getByRole('tab', { name: mode }));
                expect(await screen.findByText('任务开发')).toBeTruthy();
                expect(await screen.findByText('任务发布')).toBeTruthy();
            }
            expect(boardCalls().every(([, body]) => body.currentStageOnly !== true)).toBe(true);
        } finally {
            cleanup();
            useCurrentUserStore.setState({ user: previousUser });
        }
    });
    it('refreshes all stages after completing a task', async () => {
        let completed = false;
        mocks.post.mockImplementation(async (url, body) => {
            if (url.endsWith('/transition')) { completed = true; return { data: { id: '开发', from: 'pending', to: 'completed', updatedAt: generatedAt } }; }
            return { data: board(completed ? [stageCard('开发', 'completed'), stageCard('发布')] : body.currentStageOnly ? [stageCard('开发')] : [stageCard('开发'), stageCard('发布')]) };
        });
        mount();
        await screen.findByText('任务开发');
        expect(await screen.findByText('任务发布')).toBeTruthy();
        await act(async () => mocks.dragEnd!({ canceled: false, operation: { source: { data: { card: stageCard('开发') } }, target: { data: { status: 'completed' } } } }));
        await screen.findByText('任务发布');
        expect(last(boardCalls())?.[1].currentStageOnly).not.toBe(true);
        for (const mode of ['列表', '日历']) {
            fireEvent.click(screen.getByRole('tab', { name: mode }));
            expect(await screen.findByText('任务发布')).toBeTruthy();
        }
    });
    it('hides completed columns in all views without changing the source cache, and restores defaults', async () => {
        mocks.post.mockResolvedValue({ data: board([stageCard('进行'), stageCard('已完成示例', 'completed')]) });
        const client = mount();
        await screen.findByText('任务已完成示例');
        await chooseMore('隐藏已完成任务');
        expect(screen.queryByText('任务已完成示例')).toBeNull();
        expect(client.getQueryData<BoardResponse>(workbenchBoardQueryKey('all'))?.columns.find(c => c.status === 'completed')?.count).toBe(1);
        fireEvent.click(screen.getByRole('tab', { name: '列表' }));
        expect(screen.queryByText('任务已完成示例')).toBeNull();
        fireEvent.click(screen.getByRole('tab', { name: '日历' }));
        expect(screen.queryByText('任务已完成示例')).toBeNull();
        await chooseMore('恢复默认设置');
        fireEvent.click(screen.getByRole('tab', { name: '看板' }));
        await screen.findByText('任务已完成示例');
    });
    it('undoes restoring defaults without changing the current view', async () => {
        mocks.post.mockResolvedValue({ data: board([stageCard('进行'), stageCard('已完成示例', 'completed')]) });
        mount(); await screen.findByText('任务已完成示例');
        await chooseMore('隐藏已完成任务');
        await chooseMore('恢复默认设置');
        await screen.findByText('任务已完成示例');
        const notice = mocks.notify.mock.calls.find(([value]) => value.id === 'workbench-reset-preferences')?.[0];
        expect(notice).toBeTruthy();
        act(() => notice.message.props.children[1].props.onClick());
        expect(screen.queryByText('任务已完成示例')).toBeNull();
    });
    it('refresh retains search, mode and completion preference', async () => {
        mocks.post.mockResolvedValue({ data: board([stageCard('进行'), stageCard('已完成示例', 'completed')]) });
        mount(); await screen.findByText('任务进行');
        await chooseMore('隐藏已完成任务');
        fireEvent.change(screen.getByRole('searchbox', { name: '搜索工作项' }), { target: { value: '进行' } });
        const before = boardCalls().length;
        await chooseMore('刷新数据');
        await waitFor(() => expect(boardCalls().length).toBeGreaterThan(before));
        expect((screen.getByRole('searchbox', { name: '搜索工作项' }) as HTMLInputElement).value).toBe('进行');
        expect(screen.queryByText('任务已完成示例')).toBeNull();
        await waitFor(() => expect(mocks.notify).toHaveBeenCalledWith(expect.objectContaining({message:'工作台已刷新'})));
    });
});
