import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { QueryClient, QueryObserver } from '@tanstack/react-query';
import { cancelNotificationSummaryRefreshForList, notificationSummaryStamp, publishNotificationListSummary, scheduleNotificationSummaryRefresh } from '@/api/notificationSummaryRefresh';

const clients: QueryClient[] = [];
const stops: (() => void)[] = [];
function observer(user = 'me', fetch = vi.fn(async () => ({ unreadCount: 3, revision: 'source' })), client = new QueryClient()) {
    clients.push(client);
    const key = ['notifications', 'summary', user];
    const query = new QueryObserver(client, { queryKey: key, queryFn: fetch, initialData: { unreadCount: 4, revision: 'source' }, staleTime: Infinity, retry: false });
    stops.push(query.subscribe(() => {}));
    return { client, key, fetch, query };
}
beforeEach(() => vi.useFakeTimers());
afterEach(async () => { stops.splice(0).forEach(stop => stop()); clients.splice(0).forEach(client => client.clear()); await vi.runAllTimersAsync(); vi.useRealTimers(); });

describe('summary refresh coalescing', () => {
    it('preserves a newer summary written in the same millisecond', async () => {
        const { client, key } = observer();
        const stamp = notificationSummaryStamp(client, 'me');
        client.setQueryData(key, { unreadCount: 2, revision: 'newer' });
        await publishNotificationListSummary(client, 'me', { unreadCount: 8, revision: 'stale' }, stamp);
        expect(client.getQueryData(key)).toEqual({ unreadCount: 2, revision: 'newer' });
    });
    it('publishes global list counts and cancels an older poll without an extra request', async () => {
        let resolve!: (data: unknown) => void;
        const fetch = vi.fn(() => new Promise(r => { resolve = r; }));
        const { client, key, query } = observer('me', fetch);
        const stamp = notificationSummaryStamp(client, 'me');
        const old = query.refetch();
        await publishNotificationListSummary(client, 'me', { unreadCount: 8, revision: 'new' }, stamp);
        resolve({ unreadCount: 4, revision: 'old' }); await old;
        expect(client.getQueryData(key)).toEqual({ unreadCount: 8, revision: 'new' });
        expect(fetch).toHaveBeenCalledTimes(1);
    });
    it('preserves a concurrent action verification and a newer completed poll', async () => {
        const { client, key, query, fetch } = observer();
        const stamp = notificationSummaryStamp(client, 'me');
        scheduleNotificationSummaryRefresh(client, 'me');
        await publishNotificationListSummary(client, 'me', { unreadCount: 99, revision: 'stale' }, stamp);
        expect(client.getQueryData(key)).toEqual({ unreadCount: 4, revision: 'source' });
        await vi.advanceTimersByTimeAsync(300);
        expect(fetch).toHaveBeenCalledTimes(1);
        await publishNotificationListSummary(client, 'me', { unreadCount: 99, revision: 'stale' }, stamp);
        expect(client.getQueryData(key)).toEqual({ unreadCount: 3, revision: 'source' });
        expect(query.getCurrentResult().isFetching).toBe(false);
    });
    it('lets the list after an undo replace a queued verification', async () => {
        const { client, key, fetch } = observer();
        scheduleNotificationSummaryRefresh(client, 'me');
        await cancelNotificationSummaryRefreshForList(client, 'me');
        const stamp = notificationSummaryStamp(client, 'me');
        await publishNotificationListSummary(client, 'me', { unreadCount: 5, revision: 'after-undo' }, stamp);
        await vi.advanceTimersByTimeAsync(300);
        expect(fetch).not.toHaveBeenCalled();
        expect(client.getQueryData(key)).toEqual({ unreadCount: 5, revision: 'after-undo' });
    });
    it('merges a burst into one real query and updates the unread result', async () => {
        const { client, fetch, key } = observer();
        for (let i = 0; i < 5; i++) { scheduleNotificationSummaryRefresh(client, 'me'); await vi.advanceTimersByTimeAsync(40); }
        expect(fetch).not.toHaveBeenCalled();
        await vi.advanceTimersByTimeAsync(250);
        expect(fetch).toHaveBeenCalledTimes(1);
        expect(client.getQueryData(key)).toEqual({ unreadCount: 3, revision: 'source' });
    });
    it('reduces five completed-action refreshes from five requests to one', async () => {
        const before = observer('before');
        const after = observer('after');
        for (let i = 0; i < 5; i++) {
            await before.client.invalidateQueries({ queryKey: before.key });
            scheduleNotificationSummaryRefresh(after.client, 'after');
            await vi.advanceTimersByTimeAsync(40);
        }
        await vi.advanceTimersByTimeAsync(250);
        expect(before.fetch).toHaveBeenCalledTimes(5);
        expect(after.fetch).toHaveBeenCalledTimes(1);
        expect(after.client.getQueryData(after.key)).toEqual(before.client.getQueryData(before.key));
    });
    it('waits for a running poll and performs one trailing verification without cancelling it', async () => {
        let resolve!: (data: { unreadCount: number; revision: string }) => void;
        let signal: AbortSignal | undefined;
        const fetch = vi.fn().mockImplementationOnce(({ signal: current }) => { signal = current; return new Promise(r => { resolve = r; }); })
            .mockResolvedValue({ unreadCount: 1, revision: 'source' });
        const { client, query, key } = observer('me', fetch);
        const poll = query.refetch();
        scheduleNotificationSummaryRefresh(client, 'me');
        await vi.advanceTimersByTimeAsync(300);
        scheduleNotificationSummaryRefresh(client, 'me');
        scheduleNotificationSummaryRefresh(client, 'me');
        expect(fetch).toHaveBeenCalledTimes(1);
        expect(signal?.aborted).toBe(false);
        resolve({ unreadCount: 4, revision: 'old-source' }); await poll;
        await vi.advanceTimersByTimeAsync(0);
        expect(fetch).toHaveBeenCalledTimes(2);
        expect(client.getQueryData(key)).toEqual({ unreadCount: 1, revision: 'source' });
    });
    it('does not postpone continuously completed operations forever', async () => {
        const { client, fetch } = observer();
        for (let i = 0; i < 6; i++) { scheduleNotificationSummaryRefresh(client, 'me'); await vi.advanceTimersByTimeAsync(200); }
        expect(fetch).toHaveBeenCalledTimes(1);
        await vi.advanceTimersByTimeAsync(250);
        expect(fetch).toHaveBeenCalledTimes(2);
    });
    it('isolates users and marks an inactive old user stale without fetching as the new user', async () => {
        const a = observer('a'); const b = observer('b', vi.fn(async () => ({ unreadCount: 2, revision: 'b' })), a.client);
        scheduleNotificationSummaryRefresh(a.client, 'a');
        await vi.advanceTimersByTimeAsync(300);
        expect(a.fetch).toHaveBeenCalledTimes(1); expect(b.fetch).not.toHaveBeenCalled();
        stops[0]();
        scheduleNotificationSummaryRefresh(a.client, 'a');
        await vi.advanceTimersByTimeAsync(300);
        expect(a.fetch).toHaveBeenCalledTimes(1); expect(b.fetch).not.toHaveBeenCalled();
        expect(a.client.getQueryState(a.key)?.isInvalidated).toBe(true);
    });
    it('allows a later operation to refresh after a failed verification', async () => {
        const fetch = vi.fn().mockRejectedValueOnce(new Error('offline')).mockResolvedValue({ unreadCount: 2, revision: 'source' });
        const { client, key } = observer('me', fetch);
        scheduleNotificationSummaryRefresh(client, 'me'); await vi.advanceTimersByTimeAsync(300);
        expect(client.getQueryState(key)?.status).toBe('error');
        scheduleNotificationSummaryRefresh(client, 'me'); await vi.advanceTimersByTimeAsync(300);
        expect(fetch).toHaveBeenCalledTimes(2);
        expect(client.getQueryData(key)).toEqual({ unreadCount: 2, revision: 'source' });
    });
});
