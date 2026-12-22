/** @description Announcement reading, withdrawal and banner actions with isolated API responses. @owner Codrive */
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { AnnouncementReading, AnnouncementBody } from './AnnouncementReading';
import { AnnouncementBanner } from './AnnouncementBanner';
import { NotificationSenderAvatar } from './NotificationSenderAvatar';
import codriveLogoUrl from '@/assets/logo.png';
import type { AnnouncementNotificationGroup, AnnouncementNotificationDetail } from '@/api/notificationsApi';
const media = vi.hoisted(() => ({open:vi.fn()}));
vi.mock('@/components/GlobalPreviewModal/store',()=>({openPreviewModal:media.open}));
const api = vi.hoisted(() => ({ detail: vi.fn(), banner: vi.fn(), dismiss: vi.fn(), open: vi.fn(), subscribe: vi.fn((_listener: (next: unknown, previous: unknown) => void) => () => {}) }));
vi.mock('@/api/notificationsApi', () => ({ fetchNotificationDetail: api.detail, fetchAnnouncementBanner: api.banner, dismissAnnouncementBanner: api.dismiss }));
vi.mock('@/store/useCurrentUserStore', () => ({ useCurrentUserStore: Object.assign((select: (s: unknown) => unknown) => select({ user: { userId: 'reader' } }), { subscribe: api.subscribe }) }));
vi.mock('./NotificationWindow', () => ({ useNotificationWindow: () => ({ openNotification: api.open }) }));
vi.mock('@/components/activity/activityTimelineShared', () => ({ formatAbsoluteTime: () => '2026-11-17 12:00' }));
const group: AnnouncementNotificationGroup = { kind: 'announcement', id: '11111111-1111-4111-8111-111111111111', announcementId: 'a', announcementType: 'release', announcementStatus: 'published', contentRevision: 1, category: 'system', objectType: 'announcement', objectId: 'a', objectTitle: '版本更新标题', rootId: 'a', rootType: 'announcement', latestId: 'a', latestType: 'announcement', author: 'Codrive 团队', authorId: 'system:codrive', preview: '新版本摘要', at: Date.now(), count: 1, version: 'v1', revision: 0, unread: true, archived: false };
const detail: AnnouncementNotificationDetail = { kind: 'announcement', group, announcement: { id: 'a', type: 'release', title: group.objectTitle, status: 'published', summary: group.preview, body: '完整的发布正文', contentRevision: 1, publishedAt: '2026-11-17T04:00:00Z' }, canReply: false, items: [], replies: [] };
function mount(active = true, onRead = vi.fn().mockResolvedValue(true)) {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const renderReading = (enabled: boolean) => <QueryClientProvider client={client}><AnnouncementReading group={group} active={enabled} onBack={vi.fn()} onRead={onRead} onAction={vi.fn()} busy={false} /></QueryClientProvider>;
    const view = render(renderReading(active)); return { ...view, client, onRead, show: () => view.rerender(renderReading(true)) };
}
beforeEach(() => { vi.clearAllMocks(); api.detail.mockResolvedValue(detail); api.dismiss.mockResolvedValue({ dismissed: true }); Object.defineProperty(document, 'visibilityState', { configurable: true, value: 'visible' }); });
it('loads and acknowledges only the expanded visible article, without discussion controls', async () => {
    const view = mount(false); expect(api.detail).not.toHaveBeenCalled(); expect(view.onRead).not.toHaveBeenCalled();
    view.show(); expect(await screen.findByText('完整的发布正文')).toBeTruthy(); expect(screen.getByText('新版本摘要')).toBeTruthy(); await waitFor(() => expect(view.onRead).toHaveBeenCalledTimes(1));
    expect(screen.queryByRole('textbox')).toBeNull(); expect(screen.queryByText('查看历史汇报')).toBeNull();
});
it('hides stale content on visibility return and replaces it with the live withdrawal tombstone', async () => {
    const view = mount(); await screen.findByText('完整的发布正文');
    Object.defineProperty(document, 'visibilityState', { configurable: true, value: 'hidden' }); fireEvent(document, new Event('visibilitychange'));
    let resolve!: (value: AnnouncementNotificationDetail) => void; api.detail.mockImplementation(() => new Promise((r) => { resolve = r; }));
    Object.defineProperty(document, 'visibilityState', { configurable: true, value: 'visible' }); fireEvent(document, new Event('visibilitychange'));
    expect(screen.queryByText('完整的发布正文')).toBeNull(); await waitFor(() => expect(resolve).toBeTruthy());
    await act(async () => resolve({ ...detail, group: { ...group, announcementStatus: 'withdrawn', contentRevision: 2, unread: false, preview: '公告已撤回' }, announcement: { ...detail.announcement, status: 'withdrawn', contentRevision: 2, body: '', summary: '' } }));
    expect(await screen.findByText('公告已撤回')).toBeTruthy(); expect(screen.queryByText('完整的发布正文')).toBeNull(); expect(screen.queryByRole('button', { name: '标为未读' })).toBeNull(); expect(view.onRead).toHaveBeenCalledTimes(1);
});
it('shows a failed revalidation instead of cached body', async () => {
    mount(); await screen.findByText('完整的发布正文'); api.detail.mockRejectedValue(new Error('offline')); fireEvent(window, new Event('focus'));
    expect(await screen.findByRole('alert')).toBeTruthy(); expect(screen.queryByText('完整的发布正文')).toBeNull();
});
it('rejects script, embedded HTML and data image content', () => {
    const { container } = render(<AnnouncementBody body={'<script>alert(1)</script>\n\n[链接](javascript:alert)\n\n![图片](data:text/html,xxx)'} />);
    expect(container.querySelector('script')).toBeNull(); expect(container.querySelector('a')).toBeNull(); expect(screen.getByText(/图片无法显示/)).toBeTruthy();
});
it('opens the target via the window provider and dismisses only the banner', async () => {
    api.banner.mockResolvedValue({ banner: { id: 'a', notificationId: 'announcement:a', title: '更新', type: 'release', text: '横幅内容', expiresAt: new Date(Date.now() + 600000).toISOString() }, serverNow: new Date().toISOString() });
    const client = new QueryClient(); render(<QueryClientProvider client={client}><AnnouncementBanner /></QueryClientProvider>);
    fireEvent.click(await screen.findByRole('button', { name: '查看公告' })); expect(api.open.mock.calls[0][0]).toBe('announcement:a');
    api.banner.mockResolvedValue({ banner: null, serverNow: new Date().toISOString() }); fireEvent.click(screen.getByRole('button', { name: '关闭公告横幅' }));
    await waitFor(() => expect(screen.queryByText('横幅内容')).toBeNull()); expect(api.dismiss).toHaveBeenCalledWith('a'); expect(api.detail).not.toHaveBeenCalled();
});
it('clears only the previous account notification and banner cache on sign-out', async () => {
    api.banner.mockResolvedValue({ banner: null, serverNow: new Date().toISOString() });
    const client = new QueryClient();
    client.setQueryData(['notifications', 'detail', 'reader', group.id], detail);
    client.setQueryData(['notifications', 'detail', 'another', group.id], detail);
    render(<QueryClientProvider client={client}><AnnouncementBanner /></QueryClientProvider>);
    const onAccountChange = api.subscribe.mock.calls[api.subscribe.mock.calls.length - 1]?.[0] as unknown as (next: unknown, previous: unknown) => void;
    await act(async () => onAccountChange({ user: null }, { user: { userId: 'reader' } }));
    expect(client.getQueryData(['notifications', 'detail', 'reader', group.id])).toBeUndefined();
    expect(client.getQueryData(['announcements', 'banner', 'reader'])).toBeUndefined();
    expect(client.getQueryData(['notifications', 'detail', 'another', group.id])).toEqual(detail);
});

it('copies code and delegates article image zoom to the existing preview', async () => {
    vi.stubGlobal('matchMedia',vi.fn().mockReturnValue({matches:false,addEventListener:vi.fn(),removeEventListener:vi.fn()}));
    const copy=vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator,'clipboard',{configurable:true,value:{writeText:copy}});
    render(<AnnouncementBody body={'```sh\npnpm build\n```\n\n![布局示意](https://example.com/layout.png)'}/>);
    fireEvent.click(screen.getByRole('button',{name:'复制代码'}));
    expect(await screen.findByText('已复制')).toBeTruthy();expect(copy).toHaveBeenCalledWith('pnpm build\n');
    fireEvent.click(screen.getByRole('button',{name:'放大图片：布局示意'}));
    expect(media.open).toHaveBeenCalledWith({url:'https://example.com/layout.png',fileName:'布局示意',kind:'image'});
});

afterEach(()=>vi.unstubAllGlobals());

it('passes the announcement kind when loading a public UUID', async () => {
    mount();
    await screen.findByText('完整的发布正文');
    expect(api.detail).toHaveBeenCalledWith(group.id, undefined, expect.any(AbortSignal), undefined, 'announcement');
});


it('keeps the article and scroll mounted during a delayed periodic refresh without acknowledging it again', async () => {
    vi.useFakeTimers();
    try {
        const view = mount();
        await act(async () => { await vi.advanceTimersByTimeAsync(5); });
        const body = screen.getByText('完整的发布正文');
        const scroll = view.container.querySelector('.notification-reading-scroll') as HTMLElement;
        scroll.scrollTop = 120;
        const previousCalls = api.detail.mock.calls.length;
        let resolve!: (value: AnnouncementNotificationDetail) => void;
        api.detail.mockImplementation(() => new Promise(r => { resolve = r; }));
        await act(async () => { await vi.advanceTimersByTimeAsync(30_000); });
        expect(api.detail.mock.calls.length).toBe(previousCalls + 1);
        expect(screen.queryByLabelText('正在打开消息')).toBeNull();
        expect(screen.getByText('完整的发布正文')).toBe(body);
        expect(view.container.querySelector('.notification-reading-scroll')).toBe(scroll);
        expect(scroll.scrollTop).toBe(120);
        expect(screen.getByRole('button', { name: '归档消息' }).hasAttribute('disabled')).toBe(false);
        await act(async () => { resolve(detail); await vi.advanceTimersByTimeAsync(5); });
        expect(screen.getByText('完整的发布正文')).toBe(body);
        expect(scroll.scrollTop).toBe(120);
        expect(view.onRead).toHaveBeenCalledTimes(1);
        view.unmount(); view.client.clear();
    } finally { vi.useRealTimers(); }
});

it('replaces the body with a withdrawal notice after background revalidation', async () => {
    const view = mount(); await screen.findByText('完整的发布正文');
    const scroll = view.container.querySelector('.notification-reading-scroll');
    api.detail.mockResolvedValue({ ...detail, group: { ...group, announcementStatus: 'withdrawn', contentRevision: 2, unread: false }, announcement: { ...detail.announcement, status: 'withdrawn', contentRevision: 2, body: '', summary: '' } });
    await act(async () => { await view.client.refetchQueries({ queryKey: ['notifications', 'detail'] }); });
    expect(await screen.findByText('公告已撤回')).toBeTruthy();
    expect(screen.queryByText('完整的发布正文')).toBeNull();
    expect(screen.queryByRole('button', { name: '标为未读' })).toBeNull();
    expect(view.container.querySelector('.notification-reading-scroll')).toBe(scroll);
    expect(view.onRead).toHaveBeenCalledTimes(1);
});

it('shows the product logo in both the announcement sender avatar and article header', async () => {
    mount(); await screen.findByText('完整的发布正文');
    render(<NotificationSenderAvatar group={group} />);
    const logos = screen.getAllByRole('img', { name: 'Gate Codrive' });
    expect(logos).toHaveLength(2);
    // The shared test setup renders Gate Avatar as a labelled span.
    expect(logos.find(logo => logo.tagName === 'IMG')?.getAttribute('src')).toBe(codriveLogoUrl);
});
