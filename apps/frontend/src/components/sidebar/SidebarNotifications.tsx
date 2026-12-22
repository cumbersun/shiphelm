import { useRef } from 'react';
import { useUsageExposure, usageId } from '@/lib/analytics/usage';
import { markNoticeEntry } from '@/lib/analytics/noticeUsage';
import { useNotificationWindow } from '@/views/notifications/NotificationWindow';
import { Link } from 'react-router-dom';
import { Tooltip } from '@gate/gate-ui';
import { IconBell } from '@/ui/icons';
import { useNotificationUnreadIndicator } from '@/api/notificationsApi';
export function SidebarNotifications({ collapsed, selected }: { collapsed: boolean; selected: boolean }) {
    const window = useNotificationWindow();
    const active = selected || Boolean(window?.open);
    const hasUnread = useNotificationUnreadIndicator(!active).data?.hasUnread ?? false;
    const badge = useRef('');
    if (hasUnread && !active) { if (!badge.current) badge.current = usageId(); } else badge.current = '';
    useUsageExposure('notice_badge_view', badge.current, { badge_id: badge.current, entry: 'sidebar' });
    const label = hasUnread ? '消息中心，有未读消息' : '消息中心';
    return <Tooltip label={label}><Link to="/notifications" onClick={event => {
        if (!active && !event.metaKey && !event.ctrlKey && !event.shiftKey && !event.altKey)
            markNoticeEntry(badge.current || undefined);
        if (window?.mode === 'floating' && !selected && !event.metaKey && !event.ctrlKey && !event.shiftKey && !event.altKey && event.button === 0) {
            event.preventDefault();
            if (window.open) window.close(); else window.show(event.currentTarget);
        }
    }} aria-label={label} aria-current={active ? 'page' : undefined} className={`sidebar-notifications ${collapsed ? 'sidebar-collapsed-trigger' : ''} ${active ? 'is-selected' : ''}`}>
        <IconBell size={collapsed ? 18 : 16} stroke={1.7} aria-hidden />
        {hasUnread && <span className="sidebar-notifications-dot" />}
    </Link></Tooltip>;
}
