import { useQuery, useQueryClient } from '@tanstack/react-query';
import { request } from '@/utils/request';
import { notificationIdentity } from './notificationIdentity';
import { notificationUnreadIndicatorKey, notificationUnreadIndicatorStamp, publishNotificationUnreadIndicator } from './notificationSummaryRefresh';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import type { ActivityObjectType, ActivityReply, ActivityTimelineItem, CreateActivityReplyInput } from './activityApi';

export type NotificationCategory = 'all' | 'collaboration' | 'abee' | 'system';
export type NotificationGroupBase = {
    nodeCode?: string; taskCompleted?: boolean;
    reason?: 'mention' | 'reply' | 'task_urge' | 'report' | 'announcement' | 'discussion';
    id: string; category: Exclude<NotificationCategory, 'all'>;
    objectId: string; objectTitle: string; objectNo?: string;
    projectId?: string; projectName?: string; contextLabel?: string; requirementId?: string; requirementTitle?: string; requirementNo?: string; spaceId?: string;
    rootId: string; latestId: string; latestType: string;
    author: string; authorId?: string; avatarUrl?: string; preview: string; at: number; count: number;
    version: string; revision: number; unread: boolean; archived: boolean; legacy?: boolean;
};
export type AnnouncementType = 'maintenance' | 'incident' | 'product' | 'release' | 'other';
export type ActivityNotificationGroup = NotificationGroupBase & { kind?: 'activity' | 'task_urge'; objectType: ActivityObjectType; rootType: 'comment' | 'topic' | 'task_urge'; announcementStatus?: never; contentRevision?: never; announcementType?: never };
export type AnnouncementNotificationGroup = NotificationGroupBase & { kind: 'announcement'; category: 'system'; objectType: 'announcement'; rootType: 'announcement'; announcementId: string; announcementType: AnnouncementType; announcementStatus: 'published' | 'withdrawn'; contentRevision: number };
export type NotificationGroup = ActivityNotificationGroup | AnnouncementNotificationGroup;
export interface AnnouncementArticle { id: string; title: string; type: AnnouncementType; status: 'published' | 'withdrawn'; summary: string; body: string; contentRevision: number; publishedAt: string }
export interface AnnouncementBannerData { id: string; notificationId: string; title: string; type: AnnouncementType; text: string; expiresAt: string }
export type NotificationTarget = Pick<NotificationGroup, 'id' | 'kind' | 'version' | 'revision'>;
export type NotificationFilters = { category: NotificationCategory; scope: 'inbox' | 'archived'; unread: boolean; q: string; projectId: string; includeArchived: boolean; projectIds?: string[]; authorIds?: string[]; objectTypes?: ActivityObjectType[]; announcementTypes?: AnnouncementType[]; authorId?: string; objectType?: ActivityObjectType | ''; startAt?: number; endAt?: number };
export type NotificationSummary = { unreadCount: number; revision: string; hasRecentUnread?: boolean };
export type NotificationPage = NotificationSummary & {
    items: NotificationGroup[]; total: number; counts: Record<NotificationCategory, number>;
    unreadCounts?: Record<NotificationCategory, number>; snapshotToken: string; nextCursor?: string; projects: Record<string, string>; authors?: Record<string, string>;
};
export type ActivityNotificationDetail = {
    kind?: 'activity'; group: ActivityNotificationGroup; items: ActivityTimelineItem[]; replies: ActivityReply[];
    hasMore: boolean; nextCursor?: string; canReply: boolean; replyTargetId: string; replyTargetType: 'comment' | 'topic' | 'reply';
};
export type AnnouncementNotificationDetail = { kind: 'announcement'; group: AnnouncementNotificationGroup; announcement: AnnouncementArticle; canReply: false; items: never[]; replies: never[] };
export type NotificationDetail = ActivityNotificationDetail | AnnouncementNotificationDetail;
export type NotificationAction = 'read' | 'unread' | 'archive' | 'restore' | 'undo';
export type NotificationActionResponse = { operationId: string; results: Array<{ id: string; kind?: NotificationGroup['kind']; status: 'ok' | 'conflict' | 'unavailable'; previousUnread?: boolean; previousArchived?: boolean; group?: NotificationGroup }> };
export async function fetchNotifications(filters: NotificationFilters, snapshotToken?: string, cursor?: string, signal?: AbortSignal) {
    return (await request.get<NotificationPage>('/api/notifications', { params: { ...filters, includeAnnouncements: true, announcementTypes: filters.announcementTypes?.join(','), projectIds: filters.projectIds?.join(','), authorIds: filters.authorIds?.join(','), objectTypes: filters.objectTypes?.join(','), snapshotToken, cursor }, signal, skipErrorToast: true })).data;
}
// Incremental loading never consumes global counters. Keep their refresh on the
// existing full-list request; the server rechecks only this snapshot page here.
export async function fetchNotificationPage(snapshotToken: string, cursor: string, signal?: AbortSignal) {
    return (await request.get<Pick<NotificationPage, 'items' | 'nextCursor'>>('/api/notifications', { params: { pageOnly: true, snapshotToken, cursor }, signal, skipErrorToast: true })).data;
}
export async function fetchNotificationDetail(id: string, cursor?: string, signal?: AbortSignal, sourceVersion?: string, kind?: NotificationGroup['kind']) {
    const identity = notificationIdentity(id, kind);
    return (await request.get<NotificationDetail>(`/api/notifications/${encodeURIComponent(identity.id)}`, { params: { cursor, sourceVersion, kind: identity.kind }, signal, skipErrorToast: true })).data;
}
export async function actOnNotifications(payload: { action: NotificationAction; operationId: string; targets?: NotificationTarget[]; snapshotToken?: string; undoOperationId?: string }) {
    return (await request.post<NotificationActionResponse>('/api/notifications/actions', { ...payload, targets: payload.targets?.map(({ id, kind, version, revision }) => ({ ...notificationIdentity(id, kind), version, revision })) }, { skipErrorToast: true })).data;
}
export async function replyToNotification(id: string, targetId: string, targetType: string, payload: Pick<CreateActivityReplyInput, 'content' | 'contentFormat' | 'mentionedUserIds' | 'attachments'>, clientRequestId: string, sourceVersion?: string, kind?: NotificationGroup['kind']) {
    const identity = notificationIdentity(id, kind);
    return (await request.post<{ reply: ActivityReply }>(`/api/notifications/${encodeURIComponent(identity.id)}/replies`, { ...payload, targetId, targetType, clientRequestId }, { params: { sourceVersion, kind: identity.kind }, skipErrorToast: true })).data.reply;
}
export function useNotificationSummary(enabled: boolean) {
    const user = useCurrentUserStore((state) => state.user?.userId);
    const client = useQueryClient();
    return useQuery({
        queryKey: ['notifications', 'summary', user],
        enabled: Boolean(user) && enabled,
        queryFn: async ({ signal }) => {
            const stamp = notificationUnreadIndicatorStamp(client, user);
            const { data } = await request.get<NotificationSummary>('/api/notifications/summary', { params: { includeAnnouncements: true }, signal, skipErrorToast: true });
            if (!signal.aborted) await publishNotificationUnreadIndicator(client, user, data.hasRecentUnread, stamp);
            return data;
        },
        refetchInterval: 60_000,
        staleTime: 60_000,
        retry: false,
    });
}

export function useNotificationUnreadIndicator(enabled: boolean) {
    const user = useCurrentUserStore((state) => state.user?.userId);
    return useQuery({
        queryKey: notificationUnreadIndicatorKey(user),
        enabled: Boolean(user) && enabled,
        queryFn: async ({ signal }) => (await request.get<{ hasUnread: boolean }>('/api/notifications/unread-indicator', { params: { includeAnnouncements: true }, signal, skipErrorToast: true })).data,
        refetchInterval: 180_000,
        staleTime: 180_000,
        refetchOnWindowFocus: true,
        retry: false,
    });
}
export async function fetchNotificationReports(id: string, cursor?: string, sourceVersion?: string, kind?: NotificationGroup['kind']) {
    const identity = notificationIdentity(id, kind);
    return (await request.get<{ items: ActivityTimelineItem[]; nextCursor?: string; hasMore: boolean }>(`/api/notifications/${encodeURIComponent(identity.id)}/reports`, { params: { cursor, sourceVersion, kind: identity.kind }, skipErrorToast: true })).data;
}

export async function fetchActivityNotificationDetail(id: string, cursor?: string, signal?: AbortSignal, sourceVersion?: string): Promise<ActivityNotificationDetail> {
    const detail = await fetchNotificationDetail(id, cursor, signal, sourceVersion);
    if (detail.kind === 'announcement') throw new Error('消息类型已变化，请刷新');
    return detail;
}
export async function fetchAnnouncementBanner(signal?: AbortSignal) {
    return (await request.get<{ banner: AnnouncementBannerData | null; serverNow: string }>('/api/announcements/banner', { signal, skipErrorToast: true })).data;
}
export async function dismissAnnouncementBanner(id: string) {
    return (await request.post(`/api/announcements/${encodeURIComponent(id)}/banner-dismiss`, {}, { skipErrorToast: true })).data;
}
