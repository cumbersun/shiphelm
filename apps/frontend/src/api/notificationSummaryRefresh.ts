import type { QueryClient } from '@tanstack/react-query';
import type { NotificationSummary } from './notificationsApi';

const quietPeriodMs = 250;
const maxDelayMs = 1_000;
type PendingRefresh = {
    dirty: boolean;
    firstQueuedAt: number;
    running: number;
    timer?: ReturnType<typeof setTimeout>;
    unsubscribe?: () => void;
};
// Shared by page/drawer instances, isolated by QueryClient and logged-in user.
// This coalesces refresh requests only; it never caches permissions or invents counts.
const clients = new WeakMap<QueryClient, Map<string, PendingRefresh>>();

export const notificationUnreadIndicatorKey = (userId?: string) => ['notifications', 'unread-indicator', userId] as const;

function queryStamp(client: QueryClient, key: readonly unknown[]) {
    const state = client.getQueryState(key);
    return `${state?.dataUpdatedAt ?? 0}:${state?.dataUpdateCount ?? 0}`;
}

export function notificationSummaryStamp(client: QueryClient, userId?: string) {
    return queryStamp(client, ['notifications', 'summary', userId]);
}

export function notificationUnreadIndicatorStamp(client: QueryClient, userId?: string) {
    return queryStamp(client, notificationUnreadIndicatorKey(userId));
}

export async function publishNotificationUnreadIndicator(client: QueryClient, userId: string | undefined, hasUnread: boolean | undefined, stamp: string) {
    if (!userId || typeof hasUnread !== 'boolean') return;
    const key = notificationUnreadIndicatorKey(userId);
    if (queryStamp(client, key) !== stamp) return;
    await client.cancelQueries({ queryKey: key, exact: true });
    if (queryStamp(client, key) === stamp) client.setQueryData(key, { hasUnread });
}

// The list includes the same global count/revision as summary, even when filtered.
// Never overwrite a newer poll or a verification queued by a concurrent action.
export async function publishNotificationListSummary(client: QueryClient, userId: string | undefined, data: NotificationSummary, stamp: string, indicatorStamp?: string) {
    if (!userId || !Number.isFinite(data.unreadCount) || typeof data.revision !== 'string') return;
    const canPublish = () => !clients.get(client)?.has(userId) && notificationSummaryStamp(client, userId) === stamp;
    if (!canPublish()) return;
    const key = ['notifications', 'summary', userId];
    await client.cancelQueries({ queryKey: key, exact: true });
    if (!canPublish()) return;
    client.setQueryData<NotificationSummary>(key, { unreadCount: data.unreadCount, revision: data.revision, hasRecentUnread: data.hasRecentUnread });
    if (indicatorStamp !== undefined) {
        await publishNotificationUnreadIndicator(client, userId, data.hasRecentUnread, indicatorStamp);
    }
}

// An undo reload starts after the write and supplies the same server summary.
export async function cancelNotificationSummaryRefreshForList(client: QueryClient, userId?: string) {
    if (!userId) return;
    const users = clients.get(client);
    const pending = users?.get(userId);
    if (pending) {
        pending.dirty = false;
        if (pending.timer) clearTimeout(pending.timer);
        pending.unsubscribe?.();
        users?.delete(userId);
    }
    await client.cancelQueries({ queryKey: ['notifications', 'summary', userId], exact: true });
}

export function scheduleNotificationSummaryRefresh(client: QueryClient, userId?: string) {
    if (!userId) return;
    let users = clients.get(client);
    if (!users) { users = new Map(); clients.set(client, users); }
    let state = users.get(userId);
    if (!state) {
        state = { dirty: false, firstQueuedAt: 0, running: 0 };
        users.set(userId, state);
    }
    const pending = state;
    const key = ['notifications', 'summary', userId] as const;
    const cleanup = () => {
        if (users.get(userId) === pending && !pending.dirty && !pending.timer && !pending.unsubscribe && !pending.running) {
            users.delete(userId);
        }
    };
    const flush = () => {
        if (pending.timer) clearTimeout(pending.timer);
        pending.timer = undefined;
        if (!pending.dirty) { cleanup(); return; }
        const query = client.getQueryCache().find({ queryKey: key, exact: true });
        if (query && query.state.fetchStatus !== 'idle') {
            // An older poll may have started before the mutation. Wait for it,
            // then issue ONE new verification; joining that poll could miss it.
            if (!pending.unsubscribe) {
                pending.unsubscribe = client.getQueryCache().subscribe((event) => {
                    if (event.query !== query || (event.type !== 'removed' && query.state.fetchStatus !== 'idle')) return;
                    pending.unsubscribe?.();
                    pending.unsubscribe = undefined;
                    queueMicrotask(flush);
                });
            }
            return;
        }
        pending.dirty = false;
        pending.running++;
        // Never abort/restart a shared request for every individual action.
        // Inactive user keys are only made stale, and refetch on next mount.
        void client.invalidateQueries({ queryKey: key, exact: true, refetchType: 'active' }, { cancelRefetch: false })
            .catch(() => { /* Query retains its error; normal polling/retry remains available. */ })
            .finally(() => { pending.running--; cleanup(); });
    };
    if (!pending.dirty) pending.firstQueuedAt = Date.now();
    pending.dirty = true;
    if (pending.unsubscribe) return;
    if (pending.timer) clearTimeout(pending.timer);
    const delay = Math.min(quietPeriodMs, Math.max(0, maxDelayMs - (Date.now() - pending.firstQueuedAt)));
    pending.timer = setTimeout(flush, delay);
}
