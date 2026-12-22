import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { AnnouncementBanner } from './AnnouncementBanner';
import type { AnnouncementBannerData } from '@/api/notificationsApi';

const api = vi.hoisted(() => ({ banner: vi.fn(), dismiss: vi.fn(), userId: 'reader', subscribe: vi.fn(() => () => {}) }));
vi.mock('@/api/notificationsApi', () => ({ fetchAnnouncementBanner: api.banner, dismissAnnouncementBanner: api.dismiss }));
vi.mock('@/store/useCurrentUserStore', () => ({ useCurrentUserStore: Object.assign((select: (s: unknown) => unknown) => select({ user: api.userId ? { userId: api.userId } : null }), { subscribe: api.subscribe }) }));
vi.mock('./NotificationWindow', () => ({ useNotificationWindow: () => ({ openNotification: vi.fn() }) }));

type Response = { banner: AnnouncementBannerData | null; serverNow: string };
const clients: QueryClient[] = [];
function response(id = 'a', lifetime = 600_000): Response {
    return { banner: { id, notificationId: `announcement:${id}`, title: '版本更新', type: 'release', text: `公告 ${id}`, expiresAt: new Date(Date.now() + lifetime).toISOString() }, serverNow: new Date().toISOString() };
}
function deferred() {
    let resolve!: (value: Response) => void;
    let reject!: (error: Error) => void;
    const promise = new Promise<Response>((ok, fail) => { resolve = ok; reject = fail; });
    return { promise, resolve, reject };
}
function mount() {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    clients.push(client);
    const tree = () => <QueryClientProvider client={client}><AnnouncementBanner /></QueryClientProvider>;
    const view = render(tree());
    return { client, rerender: () => view.rerender(tree()) };
}
function visibility(value: 'visible' | 'hidden') {
    Object.defineProperty(document, 'visibilityState', { configurable: true, value });
    fireEvent(document, new Event('visibilitychange'));
}
beforeEach(() => {
    vi.resetAllMocks(); api.userId = 'reader'; api.subscribe.mockReturnValue(() => {});
    api.banner.mockResolvedValue(response()); api.dismiss.mockResolvedValue({ dismissed: true });
    Object.defineProperty(document, 'visibilityState', { configurable: true, value: 'visible' });
});
afterEach(() => { cleanup(); clients.splice(0).forEach(client => client.clear()); vi.useRealTimers(); vi.restoreAllMocks(); });

it('keeps the same banner mounted during a delayed 5-minute poll and replaces it in place', async () => {
    vi.useFakeTimers();
    mount();
    await act(async () => { await vi.advanceTimersByTimeAsync(1); });
    const banner = screen.getByRole('region', { name: '公告横幅' });
    expect(api.banner).toHaveBeenCalledTimes(1);
    const pending = deferred(); api.banner.mockReturnValue(pending.promise);
    await act(async () => { await vi.advanceTimersByTimeAsync(299_000); });
    expect(api.banner).toHaveBeenCalledTimes(1);
    expect(screen.getByRole('region', { name: '公告横幅' })).toBe(banner);
    await act(async () => { await vi.advanceTimersByTimeAsync(1000); });
    expect(api.banner).toHaveBeenCalledTimes(2);
    expect(screen.getByRole('region', { name: '公告横幅' })).toBe(banner);
    await act(async () => { pending.resolve(response('b')); await vi.advanceTimersByTimeAsync(1); });
    expect(screen.getByText('公告 b')).toBeTruthy();
    expect(screen.getByRole('region', { name: '公告横幅' })).toBe(banner);
});

it('preserves the banner when focus refreshes a stale result, sharing the in-flight request', async () => {
    const { client } = mount(); const banner = await screen.findByRole('region', { name: '公告横幅' });
    expect(api.banner).toHaveBeenCalledTimes(1);
    const pending = deferred(); api.banner.mockReturnValue(pending.promise);
    const checkedAt = client.getQueryState(['announcements', 'banner', 'reader'])!.dataUpdatedAt;
    vi.spyOn(Date, 'now').mockReturnValue(checkedAt + 30_000);
    visibility('hidden');
    expect(screen.getByRole('region', { name: '公告横幅' })).toBe(banner);
    visibility('visible'); fireEvent(window, new Event('focus')); fireEvent(window, new Event('focus'));
    await waitFor(() => expect(api.banner).toHaveBeenCalledTimes(2));
    expect(screen.getByRole('region', { name: '公告横幅' })).toBe(banner);
    await act(async () => pending.resolve(response()));
});

it('keeps an existing banner on refresh failure and removes it only after a confirmed empty result', async () => {
    const { client } = mount(); const banner = await screen.findByRole('region', { name: '公告横幅' });
    api.banner.mockRejectedValue(new Error('offline'));
    await act(async () => { await client.refetchQueries({ queryKey: ['announcements', 'banner'] }); });
    expect(screen.getByRole('region', { name: '公告横幅' })).toBe(banner);
    api.banner.mockResolvedValue({ banner: null, serverNow: new Date().toISOString() });
    await act(async () => { await client.refetchQueries({ queryKey: ['announcements', 'banner'] }); });
    await waitFor(() => expect(screen.queryByRole('region', { name: '公告横幅' })).toBeNull());
});

it('does not display a banner when the first request fails', async () => {
    api.banner.mockRejectedValue(new Error('offline')); const { client } = mount();
    await waitFor(() => expect(client.getQueryState(['announcements', 'banner', 'reader'])?.status).toBe('error'));
    expect(screen.queryByRole('region', { name: '公告横幅' })).toBeNull();
});

it('removes a successfully dismissed banner even if loading the next one fails', async () => {
    mount(); await screen.findByText('公告 a'); api.banner.mockRejectedValue(new Error('offline'));
    fireEvent.click(screen.getByRole('button', { name: '关闭公告横幅' }));
    await waitFor(() => expect(screen.queryByText('公告 a')).toBeNull());
    expect(api.dismiss).toHaveBeenCalledWith('a');
    await waitFor(() => expect(api.banner).toHaveBeenCalledTimes(2));
    expect(screen.queryByRole('region', { name: '公告横幅' })).toBeNull();
});

it('retains the banner and offers retry if dismissing fails', async () => {
    mount(); const banner = await screen.findByRole('region', { name: '公告横幅' });
    api.dismiss.mockRejectedValue(new Error('offline'));
    fireEvent.click(screen.getByRole('button', { name: '关闭公告横幅' }));
    expect((await screen.findByRole('alert')).textContent).toContain('关闭失败，请重试');
    expect(screen.getByRole('region', { name: '公告横幅' })).toBe(banner);
    expect(screen.getByRole('button', { name: '关闭公告横幅' }).hasAttribute('disabled')).toBe(false);
});

it('expires locally even while revalidation is unavailable', async () => {
    vi.useFakeTimers(); api.banner.mockResolvedValueOnce(response('a', 1000)).mockRejectedValue(new Error('offline'));
    mount(); await act(async () => { await vi.advanceTimersByTimeAsync(1); });
    expect(screen.getByText('公告 a')).toBeTruthy();
    await act(async () => { await vi.advanceTimersByTimeAsync(1001); });
    expect(screen.queryByRole('region', { name: '公告横幅' })).toBeNull();
});

it('never shows the previous user banner while the new account loads or after sign-out', async () => {
    const view = mount(); await screen.findByText('公告 a');
    const pending = deferred(); api.banner.mockReturnValue(pending.promise); api.userId = 'another'; view.rerender();
    expect(screen.queryByText('公告 a')).toBeNull();
    await act(async () => pending.resolve(response('b'))); await screen.findByText('公告 b');
    api.userId = ''; view.rerender();
    expect(screen.queryByRole('region', { name: '公告横幅' })).toBeNull();
});
