/** @description The newest eligible announcement banner. Dismissal never marks an announcement read. @owner Codrive */
import { useEffect, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { fetchAnnouncementBanner, dismissAnnouncementBanner } from '@/api/notificationsApi';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { Button, Tooltip } from '@gate/gate-ui';
import { IconArrowUpRight, IconBell, IconX } from '@/ui/icons';
import { useNotificationWindow } from './NotificationWindow';
import './announcements.css';
const FOCUS_REFRESH_INTERVAL_MS = 30_000;

export function AnnouncementBanner() {
    const userId = useCurrentUserStore((s) => s.user?.userId); const notificationWindow = useNotificationWindow();
    const client = useQueryClient();
    useEffect(() => useCurrentUserStore.subscribe((next, previous) => {
        const oldId = previous.user?.userId;
        if (!oldId || oldId === next.user?.userId) return;
        const owned = { predicate: (query: { queryKey: readonly unknown[] }) => ['notifications', 'announcements'].includes(String(query.queryKey[0])) && query.queryKey[2] === oldId };
        void client.cancelQueries(owned);
        client.removeQueries(owned);
    }), [client]);
    const [busy, setBusy] = useState(false); const [error, setError] = useState(''); const [expired, setExpired] = useState('');
    const queryKey = ['announcements', 'banner', userId];
    const query = useQuery({ queryKey, queryFn: ({ signal }) => fetchAnnouncementBanner(signal), enabled: Boolean(userId), refetchInterval: 5 * 60_000, refetchIntervalInBackground: false, refetchOnWindowFocus: false, retry: false, staleTime: 0 });
    const refetch = query.refetch; const banner = query.data?.banner;
    useEffect(() => {
        // Revalidate without unmounting the cached banner. Visibility and focus
        // can arrive together; reuse the pending request instead of restarting it.
        const refresh = () => {
            if (!userId || document.visibilityState === 'hidden') return;
            const cached = client.getQueryState(['announcements', 'banner', userId]);
            if (cached?.status === 'success' && Date.now() - cached.dataUpdatedAt < FOCUS_REFRESH_INTERVAL_MS) return;
            void refetch({ cancelRefetch: false });
        };
        document.addEventListener('visibilitychange', refresh);
        window.addEventListener('focus', refresh);
        return () => {
            document.removeEventListener('visibilitychange', refresh);
            window.removeEventListener('focus', refresh);
        };
    }, [client, userId, refetch]);
    useEffect(() => {
        if (!banner || !query.data) return;
        const remaining = new Date(banner.expiresAt).getTime() - new Date(query.data.serverNow).getTime() - Math.max(0, Date.now() - query.dataUpdatedAt);
        const timer = globalThis.setTimeout(() => { if (remaining <= 2_147_483_647) setExpired(banner.id); void refetch(); }, Math.min(Math.max(remaining, 0), 2_147_483_647));
        return () => globalThis.clearTimeout(timer);
    }, [banner, query.data, query.dataUpdatedAt, refetch]);
    if (!userId || !banner || expired === banner.id) return null;
    const dismiss = async () => {
        setBusy(true); setError('');
        try {
            await dismissAnnouncementBanner(banner.id);
            await client.cancelQueries({ queryKey, exact: true });
            client.setQueryData<Awaited<ReturnType<typeof fetchAnnouncementBanner>>>(queryKey, (old) => old ? { ...old, banner: null } : old);
            await refetch();
        } catch { setError('关闭失败，请重试'); }
        finally { setBusy(false); }
    };
    return <div className="announcement-global-banner" role="region" aria-label="公告横幅"><IconBell size={16} aria-hidden="true" /><p>{banner.text}</p><Button type="text" size="xs" className="announcement-banner-link" onClick={(e) => notificationWindow?.openNotification(banner.notificationId, e.currentTarget)}>查看公告<IconArrowUpRight size={12} aria-hidden="true" /></Button><Tooltip label="关闭公告横幅"><Button type="text" size="xs" className="notification-icon-button announcement-banner-close" aria-label="关闭公告横幅" disabled={busy} onClick={() => void dismiss()}><IconX size={12} aria-hidden="true" /></Button></Tooltip>{error && <span role="alert">{error}</span>}</div>;
}
