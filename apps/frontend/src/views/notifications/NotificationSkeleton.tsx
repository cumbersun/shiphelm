import type { CSSProperties } from 'react';
import { Skeleton } from '@gate/gate-ui';
import { ActivitySkeleton } from '@/ui/ContentSkeletons';
import frameStyles from '@/ui/ManagementPageFrame.module.css';
import { readNotificationWidth } from './notificationPresentation';
import './notifications.css';

export function NotificationListSkeleton() {
    return <div className="notification-list-skeleton content-skeleton" role="status" aria-label="正在加载消息" aria-busy="true">
        <div aria-hidden="true">{[68, 82, 58, 74, 64, 78].map((width, index) => <div className="notification-row" key={index}>
            <div className="notification-open">
                <Skeleton w={24} h={24} radius={99} />
                <div className="notification-row-content notification-skeleton-lines">
                    <div className="notification-skeleton-line"><Skeleton w={`${width}%`} h={13} /><Skeleton w={34} h={10} /></div>
                    <Skeleton w={`${92 - index * 4}%`} h={12} />
                    <Skeleton w={`${44 + index * 3}%`} h={10} />
                </div>
            </div>
        </div>)}</div>
    </div>;
}

/** Keep the real header available while only its reading body is pending. */
export function NotificationDetailSkeleton() {
    return <div className="notification-detail-skeleton content-skeleton" role="status" aria-label="正在打开消息" aria-busy="true">
        <div className="notification-reading-scroll" aria-hidden="true">
            <div className="notification-reading-content">
                <div className="notification-skeleton-lines"><Skeleton w={96} h={12} /><Skeleton w="58%" h={22} /><Skeleton w={138} h={12} /></div>
                <div className="notification-conversation-label"><Skeleton w={36} h={12} /></div>
                <ActivitySkeleton />
            </div>
        </div>
        <div className="notification-composer-dock" aria-hidden="true"><Skeleton w="100%" h={44} radius={24} /></div>
    </div>;
}

/** Auth and lazy route loading share the actual page frame, split and theme tokens. */
export function NotificationPageSkeleton() {
    return <div className={`notification-page ${frameStyles.page}`} role="status" aria-label="正在加载消息中心" aria-busy="true">
        <div className="notification-center content-skeleton" aria-hidden="true" style={{ '--notification-list-width': `${readNotificationWidth()}px` } as CSSProperties}>
            <div className="notification-list-pane">
                <div className="notification-heading"><Skeleton w={80} h={16} /></div>
                <div className="notification-tabs notification-skeleton-tabs">{[28, 28, 32, 28].map((width, i) => <Skeleton key={i} w={width} h={13} />)}</div>
                <div className="notification-search-row"><div className="notification-search-skeleton"><Skeleton w="100%" h={32} radius={20} /></div>{[0, 1, 2].map((i) => <Skeleton key={i} w={28} h={28} radius={6} />)}</div>
                <div className="notification-rows"><NotificationListSkeleton /></div>
            </div>
            <div className="notification-divider" />
            <div className="notification-detail-pane">
                <div className="notification-detail-header"><Skeleton w={156} h={12} /></div>
                <NotificationDetailSkeleton />
            </div>
        </div>
    </div>;
}
