import { useState } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter, useLocation } from 'react-router-dom';
import { NotificationWindowHost, NotificationWindowProvider, useNotificationWindow } from './NotificationWindow';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ActivityNotificationDetail as NotificationDetail, ActivityNotificationGroup as NotificationGroup, NotificationPage } from '@/api/notificationsApi';
import { NotificationCenter } from './NotificationCenter';
import { clampNotificationWidth, notificationObjectURL, notificationTitle, notificationParentRequirement } from './notificationPresentation';
const api = vi.hoisted(() => ({ list: vi.fn(), page: vi.fn(), detail: vi.fn(), action: vi.fn(), reply: vi.fn(), reports: vi.fn(), get: vi.fn(), summary: { data: { unreadCount: 2, revision: 'source-1' }, refetch: vi.fn() } }));
vi.mock('@/api/notificationsApi', () => ({ fetchNotifications: api.list, fetchNotificationPage: api.page, fetchNotificationDetail: api.detail, actOnNotifications: api.action, replyToNotification: api.reply, fetchNotificationReports: api.reports, useNotificationSummary: () => api.summary }));
vi.mock('@/utils/request', () => ({ request: { get: api.get } }));
vi.mock('@/store/useCurrentUserStore', () => ({ useCurrentUserStore: (selector: (state: unknown) => unknown) => selector({ user: { userId: 'me', username: '我' } }) }));
vi.mock('@/api/requirementApi', () => ({ useAllUsersQuery: () => ({ data: [] }) }));
vi.mock('./NotificationObjectDetail', () => ({ NotificationObjectDetail: ({ group, completeTask, onClose }: { group: NotificationGroup; completeTask?: boolean; onClose: () => void }) => <div role="dialog" aria-label="原事项" data-complete-task={completeTask}><span>{group.objectId}:{group.rootId}:{group.latestId}</span><button onClick={onClose}>关闭原事项</button></div> }));
vi.mock('@/components/activity/ActivityComposer', () => ({ ActivityComposer: ({ onSubmit }: { onSubmit: (payload: unknown) => Promise<void> }) => <><textarea aria-label="回复输入框" /><button onClick={() => void onSubmit({ content: '测试回复', contentFormat: 'markdown', mentionedUserIds: [], attachments: [] })}>提交测试回复</button></> }));
vi.mock('@/components/activity/TaskProgressCommentBody', () => ({ TaskProgressCommentBody: () => <div>进展汇报</div> }));
vi.mock('@/components/activity/activityTimelineShared', () => ({ ActivityContent: ({ content }: { content?: { raw: string } }) => <p>{content?.raw}</p>, toActivityTimestamp: (value: number) => value, formatAbsoluteTime: () => '11 月 12 日', formatRelativeTime: () => '刚刚' }));
function group(id: string): NotificationGroup { return { id, category: 'collaboration', objectType: 'requirement', objectId: `req-${id}`, objectTitle: `需求 ${id}`, rootId: `root-${id}`, rootType: 'comment', latestId: `root-${id}`, latestType: 'comment', author: '产品同学', preview: `消息 ${id}`, at: 1000, count: 1, version: `version-${id}`, revision: 0, unread: true, archived: false }; }
function detail(row: NotificationGroup): NotificationDetail { return { group: row, items: [{ id: row.rootId, objectType: row.objectType, objectId: row.objectId, itemType: 'comment', occurredAt: 1000, createdAt: 1000, author: { id: 'other', type: 'user', name: '产品同学' }, content: { format: 'markdown', raw: `完整内容 ${row.id}` } }], replies: [], hasMore: false, canReply: true, replyTargetId: row.rootId, replyTargetType: 'comment' }; }
function FloatingCenter() {
    const [collapsed, setCollapsed] = useState(false);
    return <NotificationCenter presentation="floating" detailCollapsed={collapsed} onDetailCollapsedChange={setCollapsed} onTogglePresentation={() => {}} />;
}
function mount(client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } }), floating = false) { return render(<QueryClientProvider client={client}><MemoryRouter>{floating ? <FloatingCenter /> : <NotificationCenter />}</MemoryRouter></QueryClientProvider>); }
beforeEach(() => {
    vi.stubGlobal('matchMedia', vi.fn((media: string) => ({ matches: false, media, onchange: null, addListener: vi.fn(), removeListener: vi.fn(), addEventListener: vi.fn(), removeEventListener: vi.fn(), dispatchEvent: vi.fn() })));
    vi.clearAllMocks(); localStorage.clear(); api.summary.data = { unreadCount: 2, revision: 'source-1' };
    const page: NotificationPage = { items: [group('one'), group('two')], counts: { all: 2, collaboration: 2, abee: 0, system: 0 }, total: 2, unreadCount: 2, snapshotToken: 'snapshot-original', revision: 'source-1', projects: {} };
    api.list.mockResolvedValue(page); api.detail.mockImplementation(async (id: string) => detail(group(id)));
    api.action.mockImplementation(async (payload) => ({ operationId: payload.operationId, results: (payload.targets ?? []).map((target: NotificationGroup) => ({ id: target.id, status: 'ok', group: { ...group(target.id), revision: 1, unread: payload.action === 'unread', archived: payload.action === 'archive' } })) }));
});
afterEach(() => { vi.useRealTimers(); vi.unstubAllGlobals(); });
describe('Notification center user journeys', () => {
    it('uses the refreshed list global count without requesting summary again', async () => {
        const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
        mount(client);
        await screen.findByRole('button', { name: /需求 one.*消息 one/ });
        api.list.mockResolvedValue({ items: [], total: 0, counts: {}, unreadCounts: {}, unreadCount: 17, revision: 'fresh-global', snapshotToken: 'fresh', projects: {} });
        fireEvent.click(screen.getByRole('button', { name: '刷新消息' }));
        await waitFor(() => expect(client.getQueryData(['notifications', 'summary', 'me'])).toEqual({ unreadCount: 17, revision: 'fresh-global' }));
        expect(api.summary.refetch).not.toHaveBeenCalled();
    });
    it('labels the latest notification reason without guessing from reply type or preview and preserves card actions', async () => {
        const rows: NotificationGroup[] = [
            { ...group('mention'), reason: 'mention', latestType: 'reply', count: 3 },
            { ...group('reply'), reason: 'reply', latestType: 'reply' },
            { ...group('urge'), kind: 'task_urge' },
            { ...group('report'), category: 'abee', reason: 'mention' },
            { ...group('announcement'), category: 'system' },
            { ...group('legacy'), latestType: 'reply', preview: '@我，请回复', legacy: true },
        ];
        api.list.mockResolvedValue({ items: rows, counts: { all: 6, collaboration: 4, abee: 1, system: 1 }, unreadCounts: { all: 6, collaboration: 4, abee: 1, system: 1 }, total: 6, unreadCount: 6, snapshotToken: 'types', projects: {} });
        mount();
        const list = screen.getByRole('region', { name: '消息列表' });
        await within(list).findByText('提及你');
        const labels = Array.from(list.querySelectorAll('.notification-type-badge')).map((el) => el.textContent);
        expect(labels).toEqual(['提及你', '回复你', '催办', 'AI', '公告', '讨论']);
        for (const meta of list.querySelectorAll('.notification-row-meta')) {
            expect(meta.firstElementChild?.classList.contains('notification-type-badge')).toBe(true);
            expect(meta.textContent).not.toContain('产品同学');
            expect(meta.querySelector('.notification-row-number')).toBeNull();
        }
        expect(list.querySelector('.notification-row-preview .notification-type-badge')).toBeNull();
        expect(within(list).getByText('3 条')).toBeTruthy();
        expect(within(list).getByRole('tab', { name: '全部6' })).toBeTruthy();
        const badge = within(list).getByText('提及你');
        fireEvent.mouseEnter(badge.closest('.notification-type-badge')!);
        await screen.findByText('产品同学在消息中提及了你');
        expect(api.detail).not.toHaveBeenCalled();
        fireEvent.click(badge);
        await screen.findByText('完整内容 mention');
        expect(api.detail).toHaveBeenCalledWith('mention', undefined, expect.anything(), 'version-mention', undefined);
    });

    it('shows the sender avatar and full name on avatar hover without opening or acknowledging the message', async () => {
        mount();
        const avatars = await screen.findAllByLabelText('发送人：产品同学');
        fireEvent.mouseEnter(avatars[0]);
        const identity = await screen.findByRole('group', { name: '消息发送人' });
        expect(within(identity).getByText('产品同学')).toBeTruthy();
        expect(identity.querySelector('.notification-avatar')).toBeTruthy();
        expect(api.detail).not.toHaveBeenCalled();
        expect(api.action).not.toHaveBeenCalled();
        fireEvent.mouseLeave(avatars[0]);
        await waitFor(() => expect(screen.queryByRole('group', { name: '消息发送人' })).toBeNull());
    });

    it('collapses floating details without losing the reader, list position or draft, and reopens on card click', async () => {
        mount(undefined, true);
        const card = await screen.findByRole('button', { name: /需求 one.*消息 one/ });
        fireEvent.click(card);
        await screen.findByText('完整内容 one');
        const pane = screen.getByRole('region', { name: '消息详情' });
        const list = screen.getByRole('region', { name: '消息列表' });
        const draft = screen.getByRole('textbox', { name: '回复输入框' });
        fireEvent.change(draft, { target: { value: '保留回复草稿' } });
        const scroll = list.querySelector('.notification-rows')!;
        scroll.scrollTop = 120;
        fireEvent.click(within(list).getByRole('button', { name: '收起消息详情' }));
        expect(pane.hidden).toBe(true);
        expect(screen.queryByRole('textbox', { name: '回复输入框' })).toBeNull();
        expect(within(list).getByRole('button', { name: '展开消息详情' }).getAttribute('aria-expanded')).toBe('false');
        expect(scroll.scrollTop).toBe(120);
        fireEvent.click(within(list).getByRole('button', { name: '更多消息操作' }));
        fireEvent.click(within(await screen.findByRole('dialog', { name: '消息操作' })).getByRole('button', { name: '批量选择' }));
        await screen.findByRole('checkbox', { name: '选择 需求 one' });
        fireEvent.click(within(list).getByRole('button', { name: /需求 one.*消息 one/ }));
        expect(pane.hidden).toBe(true);
        expect(screen.getByText('已选 1 条')).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: '取消选择' }));
        fireEvent.click(card);
        expect(pane.hidden).toBe(false);
        expect(screen.getByRole('textbox', { name: '回复输入框' })).toBe(draft);
        expect((draft as HTMLTextAreaElement).value).toBe('保留回复草稿');
        expect(api.detail).toHaveBeenCalledTimes(1);
        fireEvent.click(within(pane).getByRole('button', { name: '返回消息列表' }));
        expect(pane.hidden).toBe(true);
        fireEvent.click(within(list).getByRole('button', { name: '展开消息详情' }));
        expect(pane.hidden).toBe(false);
        expect(screen.getByRole('textbox', { name: '回复输入框' })).toBe(draft);
    });

    it('does not acknowledge a detail that finishes loading while collapsed', async () => {
        let resolveDetail!: (value: NotificationDetail) => void;
        api.detail.mockImplementation(() => new Promise(resolve => { resolveDetail = resolve; }));
        mount(undefined, true);
        fireEvent.click(await screen.findByRole('button', { name: /需求 one.*消息 one/ }));
        await waitFor(() => expect(api.detail).toHaveBeenCalledTimes(1));
        const list = screen.getByRole('region', { name: '消息列表' });
        fireEvent.click(within(list).getByRole('button', { name: '收起消息详情' }));
        await act(async () => resolveDetail(detail(group('one'))));
        expect(api.action).not.toHaveBeenCalled();
        fireEvent.click(within(list).getByRole('button', { name: '展开消息详情' }));
        await waitFor(() => expect(api.action).toHaveBeenCalledTimes(1));
        expect(api.action.mock.calls[0][0].action).toBe('read');
    });

    it('loads only the next snapshot page and retains counts/options while deduplicating repeated requests', async () => {
        const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
        const first = { items: [group('one')], counts: { all: 100, collaboration: 100, abee: 0, system: 0 }, total: 100, unreadCount: 90, snapshotToken: 'snapshot', nextCursor: '50', revision: 'r', projects: { p: '项目' }, authors: { a: '用户' } };
        api.list.mockResolvedValue(first);
        let complete!: (value: unknown) => void;
        api.page.mockImplementation(() => new Promise((resolve) => { complete = resolve; }));
        mount(client);
        const more = await screen.findByRole('button', { name: '加载更多消息' });
        fireEvent.click(more); fireEvent.click(more);
        expect(api.page).toHaveBeenCalledTimes(1);
        expect(api.page).toHaveBeenCalledWith('snapshot', '50');
        await act(async () => complete({ items: [group('one'), group('two')], nextCursor: '' }));
        await screen.findByRole('button', { name: /需求 two.*消息 two/ });
        const cached = client.getQueriesData<NotificationPage>({ queryKey: ['notifications', 'list'] })[0][1]!;
        expect(cached).toMatchObject({ ...first, items: [group('one'), group('two')], nextCursor: '' });
        expect(api.list).toHaveBeenCalledTimes(1);
        expect(screen.queryByRole('button', { name: '加载更多消息' })).toBeNull();
    });
    it('does not append an in-flight page after a full refresh replaced its snapshot', async () => {
        const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
        const first = { items: [group('one')], counts: { all: 100, collaboration: 100, abee: 0, system: 0 }, total: 100, unreadCount: 90, snapshotToken: 'old-snapshot', nextCursor: '50', revision: 'r', projects: {} };
        api.list.mockResolvedValue(first);
        let complete!: (value: unknown) => void;
        api.page.mockImplementation(() => new Promise((resolve) => { complete = resolve; }));
        mount(client); fireEvent.click(await screen.findByRole('button', { name: '加载更多消息' }));
        api.list.mockResolvedValue({ ...first, snapshotToken: 'new-snapshot', items: [group('new')] });
        fireEvent.click(screen.getByRole('button', { name: '刷新消息' }));
        await screen.findByRole('button', { name: /需求 new.*消息 new/ });
        await act(async () => complete({ items: [group('stale')], nextCursor: '' }));
        expect(screen.queryByRole('button', { name: /需求 stale.*消息 stale/ })).toBeNull();
        const cached = client.getQueriesData<NotificationPage>({ queryKey: ['notifications', 'list'] })[0][1]!;
        expect(cached.snapshotToken).toBe('new-snapshot');
        expect(cached.nextCursor).toBe('50');
    });

    it('passes the conversation locator through reports, attachments and reply without changing the reply idempotency body', async () => {
        const row = { ...group('one'), category: 'abee' as const, unread: false };
        const reading = detail(row);
        reading.items[0].attachments = [{ id: 'file', fileName: 'test.txt', fileSize: 42, contentType: 'text/plain', createdAt: 1000 }];
        api.list.mockResolvedValue({ items: [row], counts: { all: 1, collaboration: 0, abee: 1, system: 0 }, total: 1, unreadCount: 0, snapshotToken: 's', revision: 'r', projects: {} });
        api.detail.mockResolvedValue(reading);
        api.reports.mockResolvedValue({ items: [], hasMore: false });
        api.get.mockResolvedValue({ data: { url: 'https://example.test/file' } });
        api.reply.mockResolvedValue({ id: 'reply', author: { id: 'me', name: '我', type: 'user' }, content: { raw: '测试回复', format: 'markdown' }, createdAt: 2000 });
        mount(); fireEvent.click(await screen.findByRole('button', { name: /需求 one.*消息 one/ }));
        await screen.findByText('完整内容 one');
        fireEvent.click(screen.getByRole('button', { name: /查看历史汇报/ }));
        await waitFor(() => expect(api.reports).toHaveBeenCalledWith(row.id, undefined, row.version, row.kind));
        fireEvent.click(screen.getByRole('button', { name: /test.txt/ }));
        await waitFor(() => expect(api.get).toHaveBeenCalledWith('/api/notifications/one/attachments/file', { params: { sourceVersion: row.version, kind: row.kind }, skipErrorToast: true }));
        fireEvent.click(screen.getByRole('button', { name: '提交测试回复' }));
        await waitFor(() => expect(api.reply).toHaveBeenCalledWith(row.id, row.rootId, 'comment', expect.objectContaining({ content: '测试回复' }), expect.any(String), row.version, row.kind));
    });

    it.each([
        ['requirement', '需求', 'REQ-42'], ['bug', 'Bug', 'BUG-35'], ['task', '任务', 'WI-23'], ['task', '任务', ''], ['mission', '任务', 'TASK-7'],
    ] as const)('shows the %s identity and correct context in both list and detail', async (objectType, label, objectNo) => {
        const row: NotificationGroup = { ...group('one'), objectType, objectNo, objectTitle: '登录体验改版', unread: false, projectName: '官网项目', requirementId: 'parent', requirementTitle: '登录能力升级', requirementNo: 'REQ-10' };
        api.list.mockResolvedValue({ items: [row], counts: { all: 1, collaboration: 1, abee: 0, system: 0 }, total: 1, snapshotToken: 'snapshot', revision: 'source-1', projects: {} });
        api.detail.mockResolvedValue(detail(row));
        mount();
        const open = await screen.findByRole('button', { name: /登录体验改版.*消息 one/ });
        expect(within(open).getByLabelText(label)).toBeTruthy();
        const listNumber = objectType === 'bug' || objectType === 'requirement' ? objectNo : 'REQ-10';
        expect(open.querySelector('.notification-row-number')?.textContent).toBe(listNumber);
        if (objectType === 'task' || objectType === 'mission') {
            if (objectNo) expect(open.textContent).not.toContain(objectNo);
        }
        expect(open.querySelector('.notification-row-title-text')?.textContent).toBe(`登录体验改版${objectType === 'requirement' ? '官网项目' : '登录能力升级'}`);
        expect(open.querySelector('.notification-row-meta')?.textContent).not.toContain('官网项目');
        expect(open.querySelector('.notification-row-meta')?.textContent).not.toContain('登录能力升级');
        if (objectType === 'bug' || objectType === 'requirement') expect(open.textContent).not.toContain('REQ-10');
        fireEvent.click(open);
        const reading = screen.getByRole('region', { name: '消息详情' });
        await within(reading).findByRole('heading', { name: '登录体验改版' });
        expect(api.detail).toHaveBeenCalledWith(row.id, undefined, expect.anything(), row.version, row.kind);
        expect(reading.querySelector('.notification-object-identity')?.textContent).toBe(`${label}${objectNo}`);
        const breadcrumb = within(reading).getByRole('navigation', { name: '关联对象归属' });
        expect(breadcrumb.textContent).toContain('官网项目');
        expect(within(breadcrumb).getByLabelText('项目')).toBeTruthy();
        if (objectType !== 'requirement') expect(within(breadcrumb).getByLabelText('需求')).toBeTruthy();
        fireEvent.click(within(reading).getByRole('button', { name: `查看${objectType === 'bug' ? 'BUG' : label}` }));
        expect((await screen.findByRole('dialog', { name: '原事项' })).textContent).toContain('req-one:root-one:root-one');
    });
    it('opens the parent requirement without a task comment anchor and restores the reading context', async () => {
        const row: NotificationGroup = { ...group('one'), objectType: 'task', objectId: 'work-item', unread: false, requirementId: 'parent', requirementTitle: '登录能力升级', requirementNo: 'REQ-10', projectName: '官网项目' };
        api.list.mockResolvedValue({ items: [row], counts: { all: 1, collaboration: 1, abee: 0, system: 0 }, total: 1, snapshotToken: 'snapshot', revision: 'source-1', projects: {} });
        api.detail.mockResolvedValue(detail(row));
        mount(); fireEvent.click(await screen.findByRole('button', { name: /需求 one.*消息 one/ }));
        await screen.findByText('完整内容 one');
        await waitFor(() => expect(document.querySelector('.notification-message.is-highlighted')).not.toBeNull());
        const reading = document.querySelector('.notification-reading-scroll')!;
        reading.scrollTop = 160;
        fireEvent.change(screen.getByRole('textbox', { name: '回复输入框' }), { target: { value: '继续处理任务' } });
        const parent = screen.getByRole('button', { name: '打开所属需求：REQ-10 登录能力升级' });
        fireEvent.click(parent);
        expect((await screen.findByRole('dialog', { name: '原事项' })).textContent).toContain('parent::');
        fireEvent.click(screen.getByRole('button', { name: '关闭原事项' }));
        expect(document.querySelector('.notification-reading-scroll')).toBe(reading);
        expect(reading.scrollTop).toBe(160);
        expect((screen.getByRole('textbox', { name: '回复输入框' }) as HTMLTextAreaElement).value).toBe('继续处理任务');
        expect(screen.getByRole('tab', { name: /全部/ }).getAttribute('aria-selected')).toBe('true');
    });
    it('falls back for old snapshots and missing parents without inventing IDs or announcement links', () => {
        const row = { ...group('one'), objectType: 'task' as const, contextLabel: '旧项目', requirementId: 'parent' };
        expect(notificationTitle(row)).toBe('需求 one，旧项目');
        expect(notificationParentRequirement(row)).toBeNull();
        expect(notificationTitle({ ...row, contextLabel: '' })).toBe('需求 one');
        expect(notificationTitle({ ...row, projectName: '需求 one' })).toBe('需求 one');
        expect(notificationParentRequirement({ ...row, objectType: 'requirement', requirementTitle: '自身' })).toBeNull();
        expect(notificationParentRequirement({ ...row, category: 'system', requirementTitle: '不显示' })).toBeNull();
        expect(notificationTitle({ ...row, category: 'system' })).toBe('需求 one');
    });
    it('keeps filter labels and options readable while the next filtered request is pending', async () => {
        const page = { items: [group('one')], counts: { all: 1, collaboration: 1, abee: 0, system: 0 }, total: 1, unreadCount: 1, snapshotToken: 'snapshot', revision: 'source-1', projects: { project: '项目名称' } };
        let resolve!: (value: typeof page) => void;
        api.list.mockResolvedValueOnce(page).mockImplementationOnce(() => new Promise(done => { resolve = done; }));
        mount(); await screen.findByRole('button', { name: /需求 one.*消息 one/ });
        fireEvent.click(screen.getByRole('button', { name: '筛选消息' }));
        fireEvent.click(screen.getByRole('button', { name: '项目' }));
        fireEvent.click(await screen.findByRole('checkbox', { name: '项目名称' }));
        await waitFor(() => expect(api.list).toHaveBeenCalledTimes(2));
        expect(screen.getByRole('group', { name: '已应用筛选条件' }).textContent).toContain('项目名称');
        expect(screen.getByRole('checkbox', { name: '项目名称' })).toBeTruthy();
        expect(api.list.mock.calls[1][0].projectIds).toEqual(['project']);
        await act(async () => resolve(page));
    });
    it('confirms archive beside the row, cancels safely, then archives without opening details and can undo', async () => {
        mount();
        const row = (await screen.findByRole('button', { name: /需求 one.*消息 one/ })).closest('article')!;
        expect(row.querySelector('.notification-row-title time')).toBeNull();
        expect(row.querySelector('.notification-row-meta time')?.textContent).toBe('刚刚');
        fireEvent.click(within(row).getByRole('button', { name: '归档消息' }));
        const confirm = await screen.findByRole('dialog', { name: '归档这条消息？' });
        expect(api.action).not.toHaveBeenCalled();
        expect(api.detail).not.toHaveBeenCalled();
        fireEvent.click(within(confirm).getByRole('button', { name: '取消' }));
        expect(screen.queryByRole('dialog', { name: '归档这条消息？' })).toBeNull();
        expect(api.action).not.toHaveBeenCalled();
        fireEvent.click(within(row).getByRole('button', { name: '归档消息' }));
        fireEvent.click(await screen.findByRole('button', { name: '确认归档' }));
        await screen.findByText('1 条消息已归档');
        expect(api.action.mock.calls[0][0]).toMatchObject({ action: 'archive', targets: [{ id: 'one', version: 'version-one' }] });
        expect(screen.queryByRole('button', { name: /需求 one.*消息 one/ })).toBeNull();
        expect(api.detail).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { name: '撤销' }));
        await screen.findByRole('button', { name: /需求 one.*消息 one/ });
        expect(api.action.mock.calls[1][0]).toMatchObject({ action: 'undo', undoOperationId: api.action.mock.calls[0][0].operationId });
    });
    it('keeps the row and confirmation available when archiving fails', async () => {
        api.action.mockRejectedValueOnce(new Error('归档失败，请重试'));
        mount();
        const row = (await screen.findByRole('button', { name: /需求 one.*消息 one/ })).closest('article')!;
        fireEvent.click(within(row).getByRole('button', { name: '归档消息' }));
        fireEvent.click(await screen.findByRole('button', { name: '确认归档' }));
        await screen.findByText('归档失败，请重试');
        expect(screen.getByRole('dialog', { name: '归档这条消息？' })).toBeTruthy();
        expect(screen.getByRole('button', { name: /需求 one.*消息 one/ })).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: '确认归档' }));
        await screen.findByText('1 条消息已归档');
    });
    it('dismisses the undo toast after eight seconds, pausing while hovered or focused', async () => {
        mount();
        const row = (await screen.findByRole('button', { name: /需求 one.*消息 one/ })).closest('article')!;
        vi.useFakeTimers();
        await act(async () => {
            fireEvent.click(within(row).getByRole('button', { name: '标为已读' }));
            await vi.advanceTimersByTimeAsync(0);
        });
        const toast = screen.getByRole('status');
        await act(async () => { await vi.advanceTimersByTimeAsync(7000); });
        expect(toast.isConnected).toBe(true);
        fireEvent.mouseEnter(toast);
        await act(async () => { await vi.advanceTimersByTimeAsync(9000); });
        expect(toast.isConnected).toBe(true);
        fireEvent.focus(within(toast).getByRole('button', { name: '撤销' }));
        fireEvent.mouseLeave(toast);
        await act(async () => { await vi.advanceTimersByTimeAsync(9000); });
        expect(toast.isConnected).toBe(true);
        fireEvent.blur(within(toast).getByRole('button', { name: '撤销' }), { relatedTarget: document.body });
        await act(async () => { await vi.advanceTimersByTimeAsync(8000); });
        expect(screen.queryByRole('status')).toBeNull();
    });
    it('resumes auto-dismiss when undo removes the focused undo button', async () => {
        mount();
        const row = (await screen.findByRole('button', { name: /需求 one.*消息 one/ })).closest('article')!;
        vi.useFakeTimers();
        await act(async () => {
            fireEvent.click(within(row).getByRole('button', { name: '标为已读' }));
            await vi.advanceTimersByTimeAsync(0);
        });
        await act(async () => {
            const undo = screen.getByRole('button', { name: '撤销' });
            undo.focus();
            fireEvent.click(undo);
            await vi.advanceTimersByTimeAsync(0);
        });
        expect(screen.getByText('1 条消息已撤销')).toBeTruthy();
        await act(async () => { await vi.advanceTimersByTimeAsync(8000); });
        expect(screen.queryByRole('status')).toBeNull();
    });
    it('opens the exact reply in a drawer and preserves filters, scroll positions and draft on close', async () => {
        const row = { ...group('one'), latestId: 'reply-one', count: 2 };
        const data = detail(row);
        data.replies = [{ id: 'reply-one', createdAt: 2000, author: { id: 'other', type: 'user', name: '产品同学' }, content: { format: 'markdown', raw: '需要定位的回复' } } as NotificationDetail['replies'][number]];
        api.detail.mockResolvedValue(data);
        mount();
        fireEvent.click(await screen.findByRole('button', { name: /需求 one.*消息 one/ }));
        await screen.findByText('需要定位的回复');
        await waitFor(() => expect(document.querySelector('.notification-message.is-highlighted')).not.toBeNull());
        const list = document.querySelector('.notification-rows')!;
        const reading = document.querySelector('.notification-reading-scroll')!;
        list.scrollTop = 120; reading.scrollTop = 180;
        fireEvent.change(screen.getByRole('textbox', { name: '回复输入框' }), { target: { value: '保留草稿' } });
        const target = screen.getByText('需要定位的回复').closest('article')!;
        fireEvent.click(within(target).getByRole('button', { name: '查看原位置' }));
        expect((await screen.findByRole('dialog', { name: '原事项' })).textContent).toContain('req-one:root-one:reply-one');
        fireEvent.click(screen.getByRole('button', { name: '关闭原事项' }));
        expect(screen.queryByRole('dialog')).toBeNull();
        expect(document.querySelector('.notification-rows')).toBe(list);
        expect(list.scrollTop).toBe(120);
        expect(document.querySelector('.notification-reading-scroll')).toBe(reading);
        expect(reading.scrollTop).toBe(180);
        expect((screen.getByRole('textbox', { name: '回复输入框' }) as HTMLTextAreaElement).value).toBe('保留草稿');
        expect(screen.getByRole('tab', { name: /全部/ }).getAttribute('aria-selected')).toBe('true');
    });

    it('loads reply pages until the latest notification can be located', async () => {
        const row = { ...group('one'), latestId: 'target-reply' };
        api.action.mockResolvedValue({ results: [{ id: row.id, status: 'ok', group: { ...row, unread: false, revision: 1 } }] });
        api.list.mockResolvedValue({ items: [row], counts: { all: 1, collaboration: 1, abee: 0, system: 0 }, total: 1, snapshotToken: 'snapshot', revision: 'source-1', projects: {} });
        api.detail.mockImplementation(async (_id: string, cursor?: string) => cursor ? { ...detail(row), replies: [{ id: 'target-reply', createdAt: 2000, author: { id: 'other', type: 'user', name: '产品同学' }, content: { format: 'markdown', raw: '分页里的目标回复' } }], hasMore: false } : { ...detail(row), hasMore: true, nextCursor: 'next' });
        mount(); fireEvent.click(await screen.findByRole('button', { name: /需求 one.*消息 one/ }));
        const target = await screen.findByText('分页里的目标回复');
        await waitFor(() => expect(target.closest('article')?.classList.contains('is-highlighted')).toBe(true));
        expect(api.detail.mock.calls.some(call => call[1] === 'next')).toBe(true);
    });
    it('toggles batch selection from the whole card without opening details or changing read state', async () => {
        mount(); const card = await screen.findByRole('button', { name: /需求 one.*消息 one/ });
        const row = card.closest('article')!;
        fireEvent.click(screen.getByRole('button', { name: '更多消息操作' }));
        fireEvent.click(within(await screen.findByRole('dialog', { name: '消息操作' })).getByRole('button', { name: '批量选择' }));
        const checkbox = screen.getByRole('checkbox', { name: '选择 需求 one' }) as HTMLInputElement;
        for (const target of [within(card).getByText('需求 one'), within(card).getByText('消息 one'), card.querySelector('.notification-avatar')!, card]) {
            fireEvent.click(target);
            expect(screen.getByText('已选 1 条')).toBeTruthy();
            expect(checkbox.checked).toBe(true);
            expect(card.getAttribute('aria-pressed')).toBe('true');
            fireEvent.click(card);
            expect(screen.getByText('已选 0 条')).toBeTruthy();
            expect(checkbox.checked).toBe(false);
        }
        fireEvent.click(checkbox);
        expect(screen.getByText('已选 1 条')).toBeTruthy();
        fireEvent.click(card);
        expect(screen.getByText('已选 0 条')).toBeTruthy();
        fireEvent.click(within(row).getByRole('button', { name: '归档消息' }));
        const confirm = await screen.findByRole('dialog', { name: '归档这条消息？' });
        expect(screen.getByText('已选 0 条')).toBeTruthy();
        fireEvent.click(within(confirm).getByRole('button', { name: '取消' }));
        expect(api.detail).not.toHaveBeenCalled();
        expect(api.action).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { name: '取消选择' }));
        expect(card.hasAttribute('aria-pressed')).toBe(false);
        fireEvent.click(card);
        await screen.findByText('完整内容 one');
        expect(api.detail).toHaveBeenCalled();
    });

    it('keeps avatars on hover and enables checkboxes only in explicit batch mode', async () => {
        mount(); const row = await screen.findByRole('button', { name: /需求 one.*消息 one/ });
        expect(screen.getByRole('region', { name: '消息列表' }).querySelector('footer')).toBeNull();
        expect(screen.queryByRole('button', { name: '批量选择' })).toBeNull();
        fireEvent.mouseOver(row);
        expect(screen.queryByRole('checkbox', { name: '选择 需求 one' })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '更多消息操作' }));
        fireEvent.click(within(await screen.findByRole('dialog', { name: '消息操作' })).getByRole('button', { name: '批量选择' }));
        fireEvent.click(screen.getByRole('checkbox', { name: '选择 需求 one' }));
        expect(screen.getByText('已选 1 条')).toBeTruthy();
        expect(api.detail).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { name: '取消选择' }));
        expect(screen.queryByRole('checkbox', { name: '选择 需求 one' })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '更多消息操作' }));
        fireEvent.click(within(await screen.findByRole('dialog', { name: '消息操作' })).getByRole('button', { name: '批量选择' }));
        expect(screen.getByText('已选 0 条')).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: '更多消息操作' }));
        fireEvent.click(within(await screen.findByRole('dialog', { name: '消息操作' })).getByRole('button', { name: '退出批量选择' }));
        expect(screen.queryByRole('checkbox', { name: '选择 需求 one' })).toBeNull();
    });
    it('applies filter menu changes immediately and removes them from the summary', async () => {
        mount(); await screen.findByRole('button', { name: /需求 one.*消息 one/ });
        fireEvent.click(screen.getByRole('button', { name: '筛选消息' }));
        fireEvent.click(await screen.findByRole('button', { name: '包含已归档消息' }));
        await waitFor(() => expect(api.list.mock.calls[api.list.mock.calls.length - 1]?.[0].includeArchived).toBe(true));
        expect(screen.getByRole('button', { name: '筛选消息' }).getAttribute('data-filter-active')).toBe('true');
        fireEvent.click(screen.getByRole('button', { name: '筛选消息' }));
        fireEvent.click(screen.getByRole('button', { name: '移除包含已归档消息筛选' }));
        expect(screen.queryByRole('group', { name: '已应用筛选条件' })).toBeNull();
        expect(screen.getByRole('button', { name: '筛选消息' }).getAttribute('data-filter-active')).toBeNull();
    });
    it('keeps unread filtering only in the filter menu and removes it from the summary', async () => {
        mount(); await screen.findByRole('button', { name: /需求 one.*消息 one/ });
        expect(screen.queryByRole('button', { name: '仅看未读' })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '筛选消息' }));
        fireEvent.click(screen.getByRole('button', { name: '仅看未读' }));
        await waitFor(() => expect(api.list.mock.calls[api.list.mock.calls.length - 1]?.[0].unread).toBe(true));
        fireEvent.click(screen.getByRole('button', { name: '筛选消息' }));
        fireEvent.click(screen.getByRole('button', { name: '移除仅看未读筛选' }));
        expect(screen.queryByRole('group', { name: '已应用筛选条件' })).toBeNull();
        expect(await screen.findByRole('button', { name: /需求 one.*消息 one/ })).toBeTruthy();
    });
    it('opens archived messages from more and returns to the inbox without invoking an archive mutation', async () => {
        mount(); await screen.findByRole('button', { name: /需求 one.*消息 one/ });
        expect(screen.queryByRole('button', { name: '查看已归档' })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '更多消息操作' }));
        fireEvent.click(await screen.findByRole('button', { name: '查看已归档' }));
        await waitFor(() => expect(api.list.mock.calls[api.list.mock.calls.length - 1]?.[0].scope).toBe('archived'));
        expect(screen.queryByRole('dialog', { name: '消息操作' })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '更多消息操作' }));
        fireEvent.click(within(await screen.findByRole('dialog', { name: '消息操作' })).getByRole('button', { name: '返回收件箱' }));
        expect(screen.queryByText('已归档的消息')).toBeNull();
        expect(api.action).not.toHaveBeenCalled();
    });
    it('shows list skeleton until the first response, then the real empty state', async () => {
        let resolve!: (data: NotificationPage) => void;
        api.list.mockReturnValue(new Promise((done) => { resolve = done; }));
        mount();
        expect(screen.getByRole('status', { name: '正在加载消息' })).toBeTruthy();
        expect(screen.queryByText('暂无消息')).toBeNull();
        resolve({ items: [], total: 0, counts: { all: 0, collaboration: 0, abee: 0, system: 0 }, unreadCount: 0, snapshotToken: 'empty', revision: 'empty', projects: {} });
        await screen.findByText('暂无消息');
        expect(screen.queryByRole('status', { name: '正在加载消息' })).toBeNull();
    });
    it('marks read only after successful detail display, once per opening', async () => {
        let resolve!: (data: NotificationDetail) => void;
        api.detail.mockReturnValue(new Promise((done) => { resolve = done; }));
        mount(); fireEvent.click(await screen.findByRole('button', { name: /需求 one.*消息 one/ }));
        expect(screen.getByRole('status', { name: '正在打开消息' })).toBeTruthy();
        expect(screen.getByRole('button', { name: '返回消息列表' })).toBeTruthy();
        expect(screen.queryByRole('textbox', { name: '回复输入框' })).toBeNull();
        expect(api.action).not.toHaveBeenCalled();
        resolve(detail(group('one')));
        expect(await screen.findByText('完整内容 one')).toBeTruthy();
        await waitFor(() => expect(api.action).toHaveBeenCalledTimes(1));
        expect(api.action.mock.calls[0][0]).toMatchObject({ action: 'read', targets: [{ id: 'one', version: 'version-one', revision: 0 }] });
        const panel = screen.getByRole('region', { name: '消息详情' });
        fireEvent.click(within(panel).getByRole('button', { name: '标为未读' }));
        await waitFor(() => expect(api.action).toHaveBeenCalledTimes(2));
        expect(api.action.mock.calls[1][0].action).toBe('unread');
    });
    it('waits for a fresh successful detail before acknowledging a reopened cached conversation', async () => {
        mount(); fireEvent.click(await screen.findByRole('button', { name: /需求 one.*消息 one/ }));
        await screen.findByText('完整内容 one'); await waitFor(() => expect(api.action).toHaveBeenCalledTimes(1));
        fireEvent.click(screen.getByRole('button', { name: /需求 two.*消息 two/ }));
        await screen.findByText('完整内容 two'); await waitFor(() => expect(api.action).toHaveBeenCalledTimes(2));
        let resolve!: (value: NotificationDetail) => void;
        api.detail.mockReturnValue(new Promise((done) => { resolve = done; }));
        fireEvent.click(screen.getByRole('button', { name: /需求 one.*消息 one/ }));
        await screen.findByText('完整内容 one');
        expect(api.action).toHaveBeenCalledTimes(2);
        resolve(detail({ ...group('one'), revision: 2 }));
        await waitFor(() => expect(api.action).toHaveBeenCalledTimes(3));
        expect(api.action.mock.calls[2][0].targets[0].revision).toBe(2);
    });
    it('keeps unread when details fail and provides retry', async () => {
        api.detail.mockRejectedValue(new Error('unavailable'));
        mount(); fireEvent.click(await screen.findByRole('button', { name: /需求 one.*消息 one/ }));
        await screen.findByText('内容暂不可用，可能已删除或权限发生变化');
        expect(api.action).not.toHaveBeenCalled();
        api.detail.mockResolvedValue(detail(group('one'))); fireEvent.click(screen.getByRole('button', { name: '重试' }));
        await screen.findByText('完整内容 one'); await waitFor(() => expect(api.action).toHaveBeenCalledTimes(1));
    });
    it('all-read uses the published server snapshot while new messages are pending', async () => {
        api.summary.data = { unreadCount: 3, revision: 'source-2' };
        mount(); await screen.findByText('消息有更新，点击刷新');
        fireEvent.click(screen.getByRole('button', { name: '更多消息操作' }));
        fireEvent.click(await screen.findByRole('button', { name: '全部标记已读' }));
        await waitFor(() => expect(api.action).toHaveBeenCalledTimes(1));
        expect(api.action.mock.calls[0][0]).toMatchObject({ action: 'read', snapshotToken: 'snapshot-original' });
        expect(api.action.mock.calls[0][0].targets).toBeUndefined();
        expect(api.list).toHaveBeenCalledTimes(1);
    });
    it('archives only checked conversations and offers undo', async () => {
        mount(); await screen.findByRole('button', { name: /需求 one.*消息 one/ });
        fireEvent.click(screen.getByRole('button', { name: '更多消息操作' }));
        fireEvent.click(within(await screen.findByRole('dialog', { name: '消息操作' })).getByRole('button', { name: '批量选择' }));
        fireEvent.click(screen.getByRole('checkbox', { name: '选择 需求 one' }));
        fireEvent.click(screen.getByRole('button', { name: '批量归档' }));
        await screen.findByText('1 条消息已归档');
        expect(api.action.mock.calls[0][0]).toMatchObject({ action: 'archive', targets: [{ id: 'one', version: 'version-one' }] });
        expect(screen.queryByRole('button', { name: /需求 one.*消息 one/ })).toBeNull();
        expect(screen.getByRole('button', { name: '撤销' })).toBeTruthy();
    });
    it('keeps system category empty rather than injecting demo announcements', async () => {
        mount(); await screen.findByText('消息 one', { exact: false });
        api.list.mockResolvedValue({ items: [], total: 0, counts: { all: 2, collaboration: 2, abee: 0, system: 0 }, snapshotToken: 'system', revision: 'source-1', projects: {} });
        fireEvent.click(screen.getByRole('tab', { name: '公告' }));
        await screen.findByText('暂无消息');
        expect(api.list.mock.calls[api.list.mock.calls.length - 1]?.[0].category).toBe('system');
    });
});
it('links each existing object to its original detail and bounds the split width', () => {
    expect(notificationObjectURL({ ...group('one'), objectType: 'task', requirementId: 'req' })).toContain('workItem=req-one');
    expect(notificationObjectURL({ ...group('one'), objectType: 'mission', spaceId: 'space' })).toContain('independentTask=req-one');
    expect(notificationObjectURL({ ...group('one'), objectType: 'feedback', spaceId: 'space' })).toContain('/project-space/feedbacks/');
    expect(clampNotificationWidth(900, 1000)).toBe(580);
    expect(clampNotificationWidth(100, 1400)).toBe(340);
});

describe('Unread tab badges and error recovery', () => {
    it('shows unread counts across all pages without hiding read messages, and hides zero badges', async () => {
        api.list.mockResolvedValue({ items: [{ ...group('one'), unread: false }, group('two')], counts: { all: 90, collaboration: 80, abee: 10, system: 0 }, unreadCounts: { all: 12, collaboration: 10, abee: 2, system: 0 }, total: 90, snapshotToken: 's', projects: {} });
        mount();
        await screen.findByRole('button', { name: /需求 one.*消息 one/ });
        const tabs = screen.getByRole('tablist');
        expect(within(tabs).getByRole('tab', { name: '全部12' })).toBeTruthy();
        expect(within(tabs).getByRole('tab', { name: '协作10' })).toBeTruthy();
        expect(within(tabs).getByRole('tab', { name: 'Abee2' })).toBeTruthy();
        expect(within(tabs).getByRole('tab', { name: '公告' })).toBeTruthy();
        expect(api.list.mock.calls[0][0].unread).toBe(false);
    });

    it('disables refresh while fetching and only clears the conflict notice after a successful refresh', async () => {
        api.action.mockResolvedValue({ results: [{ id: 'one', status: 'conflict' }] });
        mount();
        fireEvent.click(await screen.findByRole('button', { name: /需求 one.*消息 one/ }));
        const conflictAlert = await screen.findByRole('alert');
        let rejectRefresh!: (error: Error) => void;
        api.list.mockImplementationOnce(() => new Promise((_, reject) => { rejectRefresh = reject; }));
        fireEvent.click(within(conflictAlert).getByRole('button', { name: '刷新' }));
        const refreshing = await screen.findByRole('button', { name: /刷新中…/ });
        expect((refreshing as HTMLButtonElement).disabled).toBe(true);
        fireEvent.click(refreshing);
        expect(api.list).toHaveBeenCalledTimes(2);
        await act(async () => rejectRefresh(new Error('offline')));
        expect(conflictAlert.textContent).toContain('1 条消息已变化');
        api.list.mockResolvedValue({ items: [], total: 0, counts: {}, unreadCounts: {}, snapshotToken: 'new', projects: {} });
        fireEvent.click(await within(conflictAlert).findByRole('button', { name: '刷新' }));
        await waitFor(() => expect(screen.queryByRole('alert')).toBeNull());
    });

    it('updates unread badges for successful bulk results beyond the loaded page and retains conflicts', async () => {
        api.list.mockResolvedValue({ items: [group('one')], total: 3, counts: { all: 3, collaboration: 3, abee: 0, system: 0 }, unreadCounts: { all: 3, collaboration: 3, abee: 0, system: 0 }, snapshotToken: 's', projects: {} });
        api.action.mockResolvedValue({ results: [
            ...['one', 'off-page'].map(id => ({ id, status: 'ok', previousUnread: true, previousArchived: false, group: { ...group(id), unread: false } })),
            { id: 'conflict', status: 'conflict' },
        ] });
        mount();
        await screen.findByRole('button', { name: /需求 one.*消息 one/ });
        fireEvent.click(screen.getByRole('button', { name: '更多消息操作' }));
        fireEvent.click(within(await screen.findByRole('dialog', { name: '消息操作' })).getByRole('button', { name: '全部标记已读' }));
        await screen.findByRole('tab', { name: '全部1' });
        expect(screen.getByRole('tab', { name: '协作1' })).toBeTruthy();
        expect(api.action.mock.calls[0][0].snapshotToken).toBe('s');
        expect(screen.getByRole('alert').textContent).toContain('1 条消息已变化');
    });
});

describe('Unread badge state transitions', () => {
    it.each(['read', 'unread', 'archive'] as const)('updates %s badges without changing list filtering', async (action) => {
        const row = { ...group('one'), unread: action !== 'unread' };
        const count = row.unread ? 1 : 0;
        api.list.mockResolvedValue({ items: [row], total: 1, counts: { all: 1, collaboration: 1, abee: 0, system: 0 }, unreadCounts: { all: count, collaboration: count, abee: 0, system: 0 }, snapshotToken: 's', projects: {} });
        api.action.mockResolvedValue({ results: [{ id: row.id, status: 'ok', previousUnread: row.unread, previousArchived: false, group: { ...row, unread: action !== 'read', archived: action === 'archive' } }] });
        mount();
        const card = await screen.findByRole('button', { name: /需求 one.*消息 one/ });
        const controls = within(card.closest('article')!);
        if (action === 'archive') {
            fireEvent.click(controls.getByRole('button', { name: '归档消息' }));
            fireEvent.click(within(await screen.findByRole('dialog', { name: '归档这条消息？' })).getByRole('button', { name: '确认归档' }));
        } else {
            fireEvent.click(controls.getByRole('button', { name: action === 'read' ? '标为已读' : '标为未读' }));
        }
        await screen.findByRole('tab', { name: action === 'unread' ? '全部1' : '全部' });
        expect(screen.getByRole('tab', { name: action === 'unread' ? '协作1' : '协作' })).toBeTruthy();
        expect(api.list).toHaveBeenCalledTimes(1);
        expect(Boolean(screen.queryByRole('button', { name: /需求 one.*消息 one/ }))).toBe(action !== 'archive');
    });
});

it('revalidates cached category badges after an action without refreshing the active list', async () => {
    let unread = 1;
    const row = { ...group('one'), category: 'abee' as const };
    api.list.mockImplementation(async () => ({ items: [{ ...row, unread: unread > 0 }], total: 1, counts: { all: 1, collaboration: 0, abee: 1, system: 0 }, unreadCounts: { all: unread, collaboration: 0, abee: unread, system: 0 }, snapshotToken: 's', projects: {} }));
    api.action.mockImplementation(async () => {
        unread = 0;
        return { results: [{ id: row.id, status: 'ok', previousUnread: true, previousArchived: false, group: { ...row, unread: false } }] };
    });
    mount();
    fireEvent.click(await screen.findByRole('tab', { name: 'Abee1' }));
    await waitFor(() => expect(api.list).toHaveBeenCalledTimes(2));
    fireEvent.click(await screen.findByRole('tab', { name: '全部1' }));
    fireEvent.click(await screen.findByRole('button', { name: '标为已读' }));
    await screen.findByRole('tab', { name: '全部' });
    expect(api.list).toHaveBeenCalledTimes(2);
    fireEvent.click(screen.getByRole('tab', { name: 'Abee' }));
    await waitFor(() => expect(api.list).toHaveBeenCalledTimes(3));
    await screen.findByRole('tab', { name: 'Abee' });
});

it.each([false, true])('renders a task urge, marks read after loading, and respects completed=%s', async completed => {
    const urge: NotificationGroup = { ...group('urge'), kind: 'task_urge', objectType: 'task', objectId: 'task-urge', requirementId: 'req-parent', objectTitle: '开发任务', preview: '产品同学 催了你一下，请尽快完成任务 开发任务', taskCompleted: false };
    api.list.mockResolvedValue({ items: [urge], counts: { all: 1, collaboration: 1, abee: 0, system: 0 }, unreadCounts: { all: 1, collaboration: 1, abee: 0, system: 0 }, total: 1, unreadCount: 1, snapshotToken: 's', revision: 'r', projects: {} });
    api.detail.mockResolvedValue({ ...detail(urge), group: { ...urge, taskCompleted: completed }, items: [], replies: [], canReply: false });
    api.action.mockImplementation(async payload => ({ operationId: payload.operationId, results: payload.targets.map(() => ({ id: urge.id, status: 'ok', group: { ...urge, unread: false, revision: 1 } })) }));
    mount();
    fireEvent.click(await screen.findByRole('button', { name: /开发任务.*催了你一下/ }));
    await screen.findByText('催办提醒');
    expect(api.detail).toHaveBeenCalledWith(urge.id, undefined, expect.anything(), urge.version, 'task_urge');
    expect(screen.queryByRole('textbox', { name: '回复输入框' })).toBeNull();
    expect(screen.queryByText('此讨论为只读，可前往原事项查看详情。')).toBeNull();
    await waitFor(() => expect(api.action).toHaveBeenCalled());
    expect(api.action.mock.calls[0][0]).toMatchObject({ action: 'read', targets: [{ id: urge.id, kind: 'task_urge' }] });
    const button = screen.getByRole('button', { name: completed ? '已完成' : '完成任务' });
    expect((button as HTMLButtonElement).disabled).toBe(completed);
    if (!completed) {
        // Viewing remains separate from the completion intent.
        fireEvent.click(screen.getByRole('button', { name: '查看任务' }));
        expect(await screen.findByRole('dialog', { name: '原事项' })).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: '关闭原事项' }));
        await screen.findByText('催办提醒');
        expect(screen.queryByRole('dialog', { name: '原事项' })).toBeNull();
    }
    expect(notificationObjectURL(urge)).not.toContain('comment');
});

function CompletionNavigationShell() {
    const location = useLocation();
    const window = useNotificationWindow()!;
    return <>
        <output aria-label="路由地址">{location.pathname}{location.search}</output>
        <button onClick={() => window.show()}>打开悬浮消息</button>
        <NotificationWindowHost />
    </>;
}

it.each(['page', 'floating'] as const)('preserves %s inbox filters, selection and scroll after closing the requirement completion drawer', async mode => {
    const urge: NotificationGroup = { ...group('task_urge:urge-id'), kind: 'task_urge', objectType: 'task', objectId: 'work-id', requirementId: 'req-parent', spaceId: 'space', nodeCode: 'development', objectTitle: '开发任务', taskCompleted: false, unread: false };
    api.list.mockResolvedValue({ items: [urge], total: 1, counts: { all: 1, collaboration: 1, abee: 0, system: 0 }, unreadCounts: {}, snapshotToken: 'keep-snapshot', revision: 'r', projects: {} });
    api.detail.mockResolvedValue({ ...detail(urge), items: [], canReply: false });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const origin = mode === 'page' ? '/notifications' : '/project-space/requirements?view=mine';
    render(<QueryClientProvider client={client}><MemoryRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }} initialEntries={[origin]}><NotificationWindowProvider><CompletionNavigationShell /></NotificationWindowProvider></MemoryRouter></QueryClientProvider>);
    if (mode === 'floating') fireEvent.click(screen.getByRole('button', { name: '打开悬浮消息' }));
    await screen.findByRole('textbox', { name: '搜索消息' });
    fireEvent.change(screen.getByRole('textbox', { name: '搜索消息' }), { target: { value: '开发' } });
    await waitFor(() => expect(api.list.mock.calls[api.list.mock.calls.length - 1]?.[0].q).toBe('开发'));
    fireEvent.click(await screen.findByRole('button', { name: /开发任务/ }));
    await screen.findByRole('button', { name: '完成任务' });
    const listScroll = screen.getByRole('region', { name: '消息列表' }).querySelector('.notification-rows')!;
    const readingScroll = screen.getByRole('region', { name: '消息详情' }).querySelector('.notification-reading-scroll')!;
    listScroll.scrollTop = 123; readingScroll.scrollTop = 45;
    const listCalls = api.list.mock.calls.length;
    fireEvent.click(screen.getByRole('button', { name: '完成任务' }));
    const drawer = await screen.findByRole('dialog', { name: '原事项' });
    expect(drawer.getAttribute('data-complete-task')).toBe('true');
    expect(screen.getByLabelText('路由地址').textContent).toBe(origin);
    expect(screen.getByRole('region', { name: '消息列表' })).toBeTruthy();
    expect(api.action).not.toHaveBeenCalled();
    api.detail.mockResolvedValue({ ...detail(urge), group: { ...urge, taskCompleted: true }, items: [], canReply: false });
    fireEvent.click(screen.getByRole('button', { name: '关闭原事项' }));
    await screen.findByRole('button', { name: '已完成' });
    expect((screen.getByRole('textbox', { name: '搜索消息' }) as HTMLInputElement).value).toBe('开发');
    expect(screen.getByRole('button', { name: /开发任务/ }).getAttribute('aria-current')).toBe('true');
    expect(screen.getByRole('region', { name: '消息列表' }).querySelector('.notification-rows')).toBe(listScroll);
    expect(listScroll.scrollTop).toBe(123);
    expect(readingScroll.scrollTop).toBe(45);
    expect(api.list).toHaveBeenCalledTimes(listCalls);
    expect(screen.queryByRole('dialog', { name: '消息中心悬浮窗' }) !== null).toBe(mode === 'floating');
});

it.each(['legacy-link', 'public-link', 'floating'] as const)('opens a %s announcement outside the current filter without changing membership', async (entry) => {
 const announcement = {kind:'announcement',id:'11111111-1111-4111-8111-111111111111',announcementId:'outside',announcementType:'release',announcementStatus:'published',contentRevision:1,category:'system',objectType:'announcement',objectId:'outside',objectTitle:'独立公告',rootId:'outside',rootType:'announcement',latestId:'outside',latestType:'announcement',author:'Codrive 团队',preview:'摘要',at:1000,count:1,version:'v1',revision:0,unread:false,archived:true};
 api.detail.mockResolvedValue({kind:'announcement',group:announcement,announcement:{id:'outside',title:'独立公告',type:'release',status:'published',body:'范围外完整正文',summary:'摘要',contentRevision:1,publishedAt:'2026-11-17T00:00:00Z'},canReply:false,items:[],replies:[]});
 const client = new QueryClient({defaultOptions:{queries:{retry:false}}});
 render(<QueryClientProvider client={client}><MemoryRouter initialEntries={[entry === 'legacy-link' ? `/notifications?notificationId=announcement%3A${announcement.id}` : `/notifications?notificationId=${announcement.id}&kind=announcement`]}><NotificationCenter presentation={entry === 'floating' ? 'floating' : 'page'} openRequest={entry === 'floating' ? {id:announcement.id,kind:'announcement',sequence:1} : undefined} /></MemoryRouter></QueryClientProvider>);
 expect(await screen.findByText('范围外完整正文')).toBeTruthy();
 expect(api.detail).toHaveBeenCalledWith(announcement.id, undefined, expect.any(AbortSignal), undefined, 'announcement');
 fireEvent.change(screen.getByRole('textbox',{name:'搜索消息'}),{target:{value:'讨论'}});
 await waitFor(()=>expect(api.list.mock.calls.some(([filter])=>filter.q==='讨论')).toBe(true));
 expect(screen.getByText('范围外完整正文')).toBeTruthy();
 const list=screen.getByRole('region',{name:'消息列表'});expect(within(list).queryByText('独立公告')).toBeNull();expect(api.action).not.toHaveBeenCalled();
});
