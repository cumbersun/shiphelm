import { useAnnouncementVisibility } from './useAnnouncementVisibility';
import { AnnouncementReading } from './AnnouncementReading';
import { announcementTypeLabel, announcementTypeIcon } from './announcementPresentation';
import { trackUsage, useUsageExposure } from '@/lib/analytics/usage';
import { consumeNoticeEntry } from '@/lib/analytics/noticeUsage';
import { NoticeDestination, type NoticeTarget } from '@/lib/analytics/navigationUsage';
import { cancelNotificationSummaryRefreshForList, notificationSummaryStamp, notificationUnreadIndicatorKey, notificationUnreadIndicatorStamp, publishNotificationListSummary, scheduleNotificationSummaryRefresh } from '@/api/notificationSummaryRefresh';
import { forwardRef, useCallback, useEffect, useLayoutEffect, useId, useMemo, useRef, useState, type CSSProperties, type ReactNode } from 'react';
import * as Popover from '@radix-ui/react-popover';
import { MantineProvider, ScrollArea } from '@mantine/core';
import '@mantine/core/styles/ScrollArea.css';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useSearchParams } from 'react-router-dom';
import { NotificationObjectDetail } from './NotificationObjectDetail';
import { NotificationSenderAvatar } from './NotificationSenderAvatar';
import { NotificationTypeBadge } from './NotificationTypeBadge';
import { Avatar, Button, Checkbox, Tooltip } from '@gate/gate-ui';
import { InlineLoading, SearchInput } from '@/ui';
import { OverflowTooltipText } from '@/ui/OverflowTooltipText';
import { PopupMenu } from '@/ui/PopupMenu';
import { EmptyState } from '@/ui/EmptyState';
import { PageHeader } from '@/ui/PageHeader';
import { ManagementTabs } from '@/components/advanced-entity/ManagementTabs';
import { IconLayoutSidebarRightCollapse, IconLayoutSidebarRightExpand, IconChevronRight, IconDotsVertical, IconMaximize, IconMinimize, IconHistory, IconFileDescription, IconClipboardCheck, IconBug, IconLayoutDashboard, IconCalendar, IconUser, IconArchive, IconArchiveOff, IconArrowLeft, IconArrowBackUp, IconChecks, IconExternalLink, IconListCheck, IconInbox, IconMail, IconMailOpened, IconMessageReply, IconPaperclip, IconRefresh, IconX } from '@/ui/icons';
import { actOnNotifications, fetchNotificationReports, fetchNotificationDetail, fetchNotifications, fetchNotificationPage, replyToNotification, useNotificationSummary, type NotificationAction, type NotificationActionResponse, type ActivityNotificationDetail, type ActivityNotificationGroup, type NotificationDetail, type NotificationFilters, type NotificationGroup, type NotificationPage, type NotificationTarget } from '@/api/notificationsApi';
import { useAllUsersQuery } from '@/api/requirementApi';
import type { ActivityAttachment, ActivityReply, ActivityTimelineItem } from '@/api/activityApi';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { ActivityComposer, type ActivityComposerSubmission } from '@/components/activity/ActivityComposer';
import { ActivityContent, toActivityTimestamp, formatAbsoluteTime, formatRelativeTime } from '@/components/activity/activityTimelineShared';
import { TaskProgressCommentBody } from '@/components/activity/TaskProgressCommentBody';
import { resolveAbeeAwareAvatarUrl } from '@/components/activity/abeeAvatar';
import { buildFormDraftKey, readFormDraft, saveOrClearFormDraft } from '@/utils/formDraft';
import { createRuntimeUuid } from '@/utils/runtimeUuid';
import { request } from '@/utils/request';
import { notificationIdentity } from '@/api/notificationIdentity';
import { clampNotificationWidth, notificationWidthKey as widthKey, readNotificationWidth, notificationExcerpt, notificationObjectURL, notificationTitle, notificationTitleContext, notificationParentRequirement, notificationListNumber } from './notificationPresentation';
import '@/components/activity/activityTimeline.css';
import '@/ui/drawerResize.css';
import './notifications.css';
import frameStyles from '@/ui/ManagementPageFrame.module.css';
import { SidebarMenuItemIcon } from '@/components/sidebar/SidebarMenuItemIcon';
import { NotificationFilter, NotificationFilterSummary, type NotificationFilterEditing } from './NotificationFilter';
import { NotificationListSkeleton, NotificationDetailSkeleton } from './NotificationSkeleton';

const categories = [{ id: 'all', label: '全部' }, { id: 'collaboration', label: '协作' }, { id: 'abee', label: 'Abee' }, { id: 'system', label: '公告' }] as const;
// Same Tabler type icons as management views; task and mission share the task icon.
const objectTypes = {
    requirement: { icon: IconFileDescription, label: '需求' },
    task: { icon: IconClipboardCheck, label: '任务' },
    mission: { icon: IconClipboardCheck, label: '任务' },
    bug: { icon: IconBug, label: 'Bug' },
    project: { icon: IconLayoutDashboard, label: '项目' },
    feedback: { icon: IconMessageReply, label: '反馈' },
} satisfies Record<ActivityNotificationGroup['objectType'], { icon: typeof IconFileDescription; label: string }>;
function NotificationObjectIcon({ group }: { group: NotificationGroup }) {
    if (group.category === 'system') { const Icon = announcementTypeIcon(group.announcementType); return <span className="notification-object-icon" aria-label={announcementTypeLabel(group.announcementType)}><Icon size={14} stroke={1.5} aria-hidden="true" /></span>; }
    const { icon: Icon, label } = objectTypes[group.objectType];
    return <Tooltip label={label}><span className="notification-object-icon" aria-label={label}><Icon size={14} stroke={1.5} aria-hidden="true" /></span></Tooltip>;
}
function NotificationObjectIdentity({ group }: { group: NotificationGroup }) {
    const label = group.category === 'system' ? announcementTypeLabel(group.announcementType) : objectTypes[group.objectType].label;
    return <div className="notification-object-identity"><NotificationObjectIcon group={group} /><span>{label}</span>{group.category !== 'system' && group.objectNo && <><i /><span>{group.objectNo}</span></>}</div>;
}
const initialFilters: NotificationFilters = { category: 'all', scope: 'inbox', unread: false, q: '', projectId: '', includeArchived: false };

const actionLabels: Record<NotificationAction, string> = { read: '已标为已读', unread: '已标为未读', archive: '已归档', restore: '已移回收件箱', undo: '已撤销' };
const IconAction = forwardRef<HTMLButtonElement, { label: string; children: ReactNode; active?: boolean } & React.ButtonHTMLAttributes<HTMLButtonElement>>(function IconAction({ label, children, active, ...props }, ref) {
    return <Tooltip label={label}><button ref={ref} type="button" {...props} className={`notification-icon-button ${active ? 'is-active' : ''} ${props.className ?? ''}`} aria-label={label}>{children}</button></Tooltip>;
});
function Failure({ message, retry }: { message: string; retry: () => void }) {
    return <div className="notification-failure" role="alert"><span>{message}</span><Button radius={99} type="text" size="xs" onClick={retry}>重试</Button></div>;
}
function NotificationRowArchive({ group, busy, onArchive, onRestore }: { group: NotificationGroup; busy: boolean; onArchive: () => Promise<boolean>; onRestore: () => void }) {
    const [open, setOpen] = useState(false);
    const titleId = useId();
    const descriptionId = useId();
    const trigger = useRef<HTMLButtonElement>(null);
    if (group.archived) return <IconAction label="移回收件箱" disabled={busy} onClick={onRestore}><IconArchiveOff size={15} /></IconAction>;
    return <Popover.Root open={open} onOpenChange={setOpen}>
        <Tooltip label="归档消息" disabled={open} opened={open ? false : undefined}><Popover.Trigger asChild>
            <button ref={trigger} type="button" className="notification-icon-button" aria-label="归档消息" disabled={busy}><IconArchive size={15} /></button>
        </Popover.Trigger></Tooltip>
        <Popover.Portal><Popover.Content className="advanced-filter-panel notification-archive-confirm" side="bottom" align="end" sideOffset={6} collisionPadding={12} aria-labelledby={titleId} aria-describedby={descriptionId}>
            <div className="advanced-filter-heading" id={titleId}>归档这条消息？</div>
            <div className="advanced-filter-body" id={descriptionId}>归档后可在“已归档”中查看，也可以撤销。</div>
            <div className="advanced-filter-footer">
                <Button type="secondary" size="xs" radius={99} disabled={busy} onClick={() => setOpen(false)}>取消</Button>
                <Button type="primary" size="xs" radius={99} loading={busy} onClick={async () => {
                    const row = trigger.current?.closest('article');
                    const next = (row?.nextElementSibling ?? row?.previousElementSibling)?.querySelector<HTMLButtonElement>('.notification-open');
                    if (await onArchive()) {
                        setOpen(false);
                        requestAnimationFrame(() => { if (!trigger.current?.isConnected) next?.focus({ preventScroll: true }); });
                    }
                }}>确认归档</Button>
            </div>
        </Popover.Content></Popover.Portal>
    </Popover.Root>;
}
export function NotificationCenter({ openRequest, presentation = 'page', onTogglePresentation, onClose, onDetailOpenChange, detailCollapsed = false, onDetailCollapsedChange }: { openRequest?: { id: string; kind?: NotificationGroup['kind']; sequence: number }; detailCollapsed?: boolean; onDetailCollapsedChange?: (collapsed: boolean) => void; presentation?: 'page' | 'floating'; onTogglePresentation?: () => void; onClose?: () => void; onDetailOpenChange?: (open: boolean) => void } = {}) {
    const [centerId] = useState(createRuntimeUuid);
    const [manualView, setManualView] = useState<{ group: string; id: string }>();
    const [destination, setDestination] = useState<NoticeTarget | null>(null);
    const reportedCenter = useRef(false);
    useEffect(() => {
        if (reportedCenter.current) return;
        reportedCenter.current = true;
        trackUsage('notice_center_open', { center_id: centerId, presentation, ...consumeNoticeEntry() });
        trackUsage('notice_category_view', { center_id: centerId, category: initialFilters.category, entry: 'default' });
    }, [centerId, presentation]);
    const detailsHidden = presentation === 'floating' && detailCollapsed;
    const detailPaneId = useId();
    const client = useQueryClient();
    const [params, setParams] = useSearchParams();
    const [openedDetail, setOpenedDetail] = useState<NotificationGroup | null>(null);
    useEffect(() => { onDetailOpenChange?.(Boolean(openedDetail)); }, [openedDetail, onDetailOpenChange]);
    const [completeInDetail, setCompleteInDetail] = useState(false);
    const originParams = useRef('');
    const detailTrigger = useRef<HTMLElement | null>(null);
    const openDetail = (group: NotificationGroup, complete = false) => {
        const sameTarget = selectedRow?.objectType === group.objectType && selectedRow.objectId === group.objectId;
        setDestination(sameTarget && manualView?.group === group.id ? { type: group.objectType, id: group.objectId, kind: group.kind ?? group.reason ?? group.category,
            view_id: manualView.id, arrival_id: createRuntimeUuid() } : null);
        setCompleteInDetail(complete); originParams.current = params.toString(); detailTrigger.current = document.activeElement as HTMLElement; setOpenedDetail(group); };
    const closeDetail = () => { if (openedDetail?.kind === 'task_urge') void client.invalidateQueries({ queryKey: ['notifications', 'detail', user?.userId, openedDetail.id] }); setOpenedDetail(null); if (params.toString() !== originParams.current) setParams(new URLSearchParams(originParams.current), { replace: true }); requestAnimationFrame(() => detailTrigger.current?.focus({ preventScroll: true })); };
    const user = useCurrentUserStore((state) => state.user);
    const [filters, setFilters] = useState(initialFilters);
    const [search, setSearch] = useState('');
    const [filterEditing, setFilterEditing] = useState<NotificationFilterEditing>();
    const [selected, setSelected] = useState<string | null>(null);
    const [selectedKind, setSelectedKind] = useState<NotificationGroup['kind']>();
    const directedSelection = useRef(false);
    const [batchMode, setBatchMode] = useState(false);
    const [checked, setChecked] = useState(new Set<string>());
    const [busy, setBusy] = useState(false);
    const [notice, setNotice] = useState<{ text: string; undo?: string; targets?: NotificationTarget[] } | null>(null);
    const [noticeHovered, setNoticeHovered] = useState(false);
    const [noticeFocused, setNoticeFocused] = useState(false);
    const noticeRef = useRef<HTMLDivElement>(null);
    useEffect(() => {
        if (!notice || noticeHovered || noticeFocused || busy) return;
        const timer = window.setTimeout(() => setNotice(null), 8000);
        return () => window.clearTimeout(timer);
    }, [notice, noticeHovered, noticeFocused, busy]);
    useEffect(() => {
        setNoticeFocused(Boolean(noticeRef.current?.contains(document.activeElement)));
        if (!notice) setNoticeHovered(false);
    }, [notice]);
    const [actionError, setActionError] = useState('');
    const [loadingMore, setLoadingMore] = useState(false);
    const loadingPageRef = useRef(false);
    const container = useRef<HTMLDivElement>(null);
    const [width, setWidth] = useState(readNotificationWidth);
    const [dragging, setDragging] = useState(false);
    const visibility = useAnnouncementVisibility();
    const key = useMemo(() => ['notifications', 'list', user?.userId, filters] as const, [user?.userId, filters]);
    const scrollOffset = useRef(0);
    const list = useQuery({
        queryKey: key,
        queryFn: async ({ signal }) => {
            const summaryStamp = notificationSummaryStamp(client, user?.userId);
            const indicatorStamp = notificationUnreadIndicatorStamp(client, user?.userId);
            const count = client.getQueryData<NotificationPage>(key)?.items.length ?? 0;
            const next = await fetchNotifications(filters, undefined, undefined, signal);
            const items = [...next.items]; let cursor = next.nextCursor;
            while (cursor && items.length < count && !signal.aborted) {
                const page = await fetchNotificationPage(next.snapshotToken, cursor, signal);
                const seen = new Set(items.map((item) => item.id));
                items.push(...page.items.filter((item) => !seen.has(item.id)));
                if (page.nextCursor === cursor) break;
                cursor = page.nextCursor;
            }
            if (!signal.aborted) await publishNotificationListSummary(client, user?.userId, next, summaryStamp, indicatorStamp);
            return { ...next, items, nextCursor: cursor };
        },
        staleTime: Infinity,
        retry: false,
        refetchOnWindowFocus: false,
    });
    // Poll the lightweight summary; revalidate cached announcements on returning
    // to the page so withdrawn content is not displayed without a fresh check.
    const summary = useNotificationSummary(!list.isPending);
    const needsAnnouncementRevalidation = Boolean(list.data?.items.some((row) => row.kind === 'announcement')) && list.dataUpdatedAt < visibility.freshAfter;
    const listRefetch = list.refetch;
    useEffect(() => {
        if (visibility.visible && needsAnnouncementRevalidation) void listRefetch({ cancelRefetch: false });
    }, [visibility.freshAfter, visibility.visible, needsAnnouncementRevalidation, listRefetch]);
    const [filterOptions, setFilterOptions] = useState<{ projects: Record<string, string>; authors: Record<string, string> }>({ projects: {}, authors: {} });
    useEffect(() => { if (list.data) setFilterOptions({ projects: list.data.projects, authors: list.data.authors ?? {} }); }, [list.data?.projects, list.data?.authors]);
    const rows = list.data?.items ?? [];
    useEffect(() => { const timer = window.setTimeout(() => setFilters((old) => old.q === search.trim() ? old : { ...old, q: search.trim() }), 250); return () => window.clearTimeout(timer); }, [search]);
    useLayoutEffect(() => {
        if (needsAnnouncementRevalidation) return;
        const viewport = container.current?.querySelector('.notification-rows');
        if (viewport) viewport.scrollTop = scrollOffset.current;
    }, [list.dataUpdatedAt, needsAnnouncementRevalidation]);
    useEffect(() => { scrollOffset.current = 0; setBatchMode(false); setChecked(new Set()); if (!directedSelection.current) setSelected(null); setActionError(''); }, [filters]);
    const select = (id: string, directed = false, kind?: NotificationGroup['kind']) => {
        if (!directed && (selected !== id || detailsHidden || manualView?.group !== id)) setManualView({ group: id, id: createRuntimeUuid() });
        if (directed) setManualView(undefined);
        directedSelection.current = directed; setSelected(id); setSelectedKind(kind ?? rows.find(row => row.id === id)?.kind); setActionError(''); if (presentation === 'floating') onDetailCollapsedChange?.(false); };
    const toggleChecked = (id: string) => setChecked((old) => { const next = new Set(old); next.has(id) ? next.delete(id) : next.add(id); return next; });
    const refresh = async (afterUndo = false) => {
        if (client.isFetching({ queryKey: key, exact: true })) return false;
        const previousError = actionError;
        setChecked(new Set());
        if (afterUndo) await cancelNotificationSummaryRefreshForList(client, user?.userId);
        const result = await list.refetch({ cancelRefetch: false });
        if (result.isSuccess) {
            setActionError((current) => current === previousError ? '' : current);
        } else {
            void summary.refetch({ cancelRefetch: false });
        }
        return true;
    };
    const patchResults = useCallback((response: NotificationActionResponse) => {
        const changed = new Map(response.results.filter((item) => item.group).map((item) => [item.id, item.group!]));
        client.setQueryData<NotificationPage>(key, (old) => {
            if (!old) return old;
            const unreadCounts = old.unreadCounts ? { ...old.unreadCounts } : undefined;
            const contributes = (unread: boolean, archived: boolean) => unread && (filters.scope === 'archived' ? archived : !archived || filters.includeArchived);
            if (unreadCounts) for (const item of response.results) {
                if (item.status !== 'ok' || !item.group) continue;
                const previous = old.items.find((row) => row.id === item.id);
                const wasUnread = item.previousUnread ?? previous?.unread;
                const wasArchived = item.previousArchived ?? previous?.archived;
                if (wasUnread === undefined || wasArchived === undefined) continue;
                const delta = Number(contributes(item.group.unread, item.group.archived)) - Number(contributes(wasUnread, wasArchived));
                unreadCounts.all = Math.max(0, unreadCounts.all + delta);
                unreadCounts[item.group.category] = Math.max(0, unreadCounts[item.group.category] + delta);
            }
            return { ...old, unreadCounts, items: old.items.map((row) => changed.get(row.id) ?? row) };
        });
        // Other categories/filters may have cached badges. Revalidate when revisited,
        // without replacing the active list or resetting its loaded pages.
        void client.invalidateQueries({ queryKey: ['notifications', 'list', user?.userId], refetchType: 'none' });
        for (const group of changed.values()) {
            client.setQueriesData<NotificationDetail>({ queryKey: ['notifications', 'resolve', user?.userId, group.id] }, (old) => old ? { ...old, group: { ...old.group, unread: group.unread, archived: group.archived, revision: group.revision } } as NotificationDetail : old);
            client.setQueriesData<NotificationDetail>({ queryKey: ['notifications', 'detail', user?.userId, group.id] }, (old) => old ? { ...old, group: { ...old.group, unread: group.unread, archived: group.archived, revision: group.revision } } as NotificationDetail : old);
        }
    }, [client, key, user?.userId, filters.scope, filters.includeArchived]);
    const perform = useCallback(async (action: NotificationAction, targets: NotificationTarget[], options?: { all?: boolean; automatic?: boolean; undo?: string }) => {
        setBusy(true); setActionError('');
        const operationId = createRuntimeUuid();
        try {
            const result = await actOnNotifications({ action, operationId, ...(options?.all ? { snapshotToken: list.data?.snapshotToken } : { targets }), undoOperationId: options?.undo });
            patchResults(result);
            if (action !== 'undo') scheduleNotificationSummaryRefresh(client, user?.userId);
            const completed = result.results.filter((item) => item.status === 'ok' && item.group);
            // If the center closes before it can publish fresh counts, the sidebar refreshes once.
            if (completed.length && user?.userId) {
                void client.invalidateQueries({ queryKey: notificationUnreadIndicatorKey(user.userId), exact: true }, { cancelRefetch: false });
            }
            const conflicts = result.results.length - completed.length;
            if (conflicts) setActionError(`${conflicts} 条消息已变化或不可访问，请刷新后重试。`);
            if (!options?.automatic) {
                setChecked(new Set());
                setNotice({ text: `${completed.length} 条消息${actionLabels[action]}`, undo: completed.length && action !== 'undo' ? operationId : undefined, targets: completed.map((item) => item.group!) });
            }
            if (action === 'archive' || action === 'restore') {
                const removed = new Set(completed.filter((item) => filters.scope === 'archived' ? !item.group!.archived : item.group!.archived && !filters.includeArchived).map((item) => item.id));
                const index = rows.findIndex((item) => item.id === selected);
                if (selected && removed.has(selected)) {
                    const candidates = rows.filter((item) => !removed.has(item.id));
                    const next = candidates[Math.min(Math.max(0, index), candidates.length - 1)];
                    setSelected(next?.id ?? null);
                    setSelectedKind(next?.kind);
                }
                client.setQueryData<NotificationPage>(key, (old) => old ? { ...old, items: old.items.filter((item) => !removed.has(item.id)), total: Math.max(0, old.total - old.items.filter((item) => removed.has(item.id)).length), counts: { ...old.counts, all: Math.max(0, old.counts.all - old.items.filter((item) => removed.has(item.id)).length), ...Object.fromEntries(categories.filter((category) => category.id !== 'all').map((category) => [category.id, Math.max(0, old.counts[category.id] - old.items.filter((item) => removed.has(item.id) && item.category === category.id).length)])) } } : old);
            }
            return completed;
        } catch (error) {
            setActionError(error instanceof Error ? error.message : '操作失败，请重试');
            return [];
        } finally { setBusy(false); }
    }, [client, filters.includeArchived, filters.scope, key, list.data?.snapshotToken, patchResults, rows, selected]);
    // Stable callback prevents a successful read receipt from retriggering on list state changes.
    const performRef = useRef(perform); performRef.current = perform;
    const onRead = useCallback(async (group: NotificationGroup) => { if (group.unread) return (await performRef.current('read', [group], { automatic: true })).length > 0; return true; }, []);
    const listedRow = rows.find((row) => row.id === selected);
    const resolved = useQuery({ queryKey: ['notifications', 'resolve', user?.userId, selected, selectedKind], queryFn: ({ signal }) => fetchNotificationDetail(selected!, undefined, signal, undefined, selectedKind), enabled: Boolean(selected && !listedRow), retry: false, staleTime: 0 });
    const selectedRow = listedRow ?? resolved.data?.group;
    const requestedID = presentation === 'page' ? params.get('notificationId') : null;
    const requestedKind = presentation === 'page' ? params.get('kind') : null;
    useEffect(() => {
        const id = requestedID || openRequest?.id;
        if (!id) return;
        const kind = requestedID ? (requestedKind === 'announcement' || requestedKind === 'task_urge' || requestedKind === 'activity' ? requestedKind : undefined) : openRequest?.kind;
        const identity = notificationIdentity(id, kind);
        select(identity.id, true, identity.kind);
    }, [requestedID, requestedKind, openRequest?.id, openRequest?.kind, openRequest?.sequence]);

    const undoNotice = async () => {
        const completed = await perform('undo', notice?.targets ?? [], { undo: notice?.undo });
        const refreshed = await refresh(completed.length > 0);
        if (!refreshed && completed.length) scheduleNotificationSummaryRefresh(client, user?.userId);
    };
    const setFilter = (change: Partial<NotificationFilters>) => {
        if (change.category && change.category !== filters.category)
            trackUsage('notice_category_view', { center_id: centerId, category: change.category, entry: 'manual' });
        setFilters((old) => ({ ...old, ...change }));
    };
    const pending = list.data && summary.data && list.data.revision !== summary.data.revision;
    const persistWidth = (value: number) => { setWidth(value); try { localStorage.setItem(widthKey, String(value)); } catch { /* Layout preference is optional. */ } };
    const more = async () => {
        if (!list.data?.nextCursor || loadingPageRef.current) return;
        loadingPageRef.current = true;
        setLoadingMore(true);
        try {
            const snapshotToken = list.data.snapshotToken;
            const page = await fetchNotificationPage(snapshotToken, list.data.nextCursor);
            client.setQueryData<NotificationPage>(key, (old) => old?.snapshotToken === snapshotToken ? { ...old, items: [...old.items, ...page.items.filter((item) => !old.items.some((existing) => existing.id === item.id))], nextCursor: page.nextCursor } : old);
        } catch (error) { setActionError(error instanceof Error ? error.message : '加载失败'); }
        finally { loadingPageRef.current = false; setLoadingMore(false); }
    };
    const collapseDetails = () => {
        const restoreFocus = container.current?.querySelector('.notification-detail-pane')?.contains(document.activeElement);
        onDetailCollapsedChange?.(true);
        if (restoreFocus) requestAnimationFrame(() => container.current?.querySelector<HTMLButtonElement>('.notification-list-pane [data-detail-toggle]')?.focus({ preventScroll: true }));
    };
    const windowActions = onTogglePresentation && <div className="notification-detail-actions notification-window-actions">
        {presentation === 'floating' && onDetailCollapsedChange && <IconAction data-detail-toggle label={detailsHidden ? '展开消息详情' : '收起消息详情'} aria-expanded={!detailsHidden} aria-controls={detailPaneId} onClick={() => detailsHidden ? onDetailCollapsedChange(false) : collapseDetails()}>{detailsHidden ? <IconLayoutSidebarRightExpand size={14} /> : <IconLayoutSidebarRightCollapse size={14} />}</IconAction>}
        <IconAction label={presentation === 'page' ? '切换为悬浮模式' : '切换为全屏模式'} onClick={onTogglePresentation}>{presentation === 'page' ? <IconMinimize size={14} /> : <IconMaximize size={14} />}</IconAction>
        {onClose && <IconAction label="关闭消息中心" onClick={onClose}><IconX size={14} /></IconAction>}
    </div>;
    return <div className={`notification-page ${frameStyles.page}`}><div ref={container} className={`notification-center ${selected ? 'has-selection' : ''} ${detailsHidden ? 'is-detail-collapsed' : ''} ${dragging ? 'is-resizing' : ''}`} style={{ '--notification-list-width': `${width}px` } as CSSProperties}>
        <section className="notification-list-pane" aria-label="消息列表">
            <PageHeader title={<h1>消息中心</h1>} variant="management" showIcon={false} className="notification-heading" actions={windowActions} />
            <ManagementTabs className="notification-tabs" ariaLabel="消息分类" items={categories.map((category) => ({ value: category.id, label: category.label, count: list.data?.unreadCounts?.[category.id] }))} value={filters.category} onChange={(value) => setFilter({ category: value as NotificationFilters['category'] })} />
            <div className="notification-search-row"><SearchInput aria-label="搜索消息" placeholder="搜索消息、标题或编号" value={search} onChange={(event) => setSearch(event.currentTarget.value)} onClear={() => setSearch('')} loading={list.isFetching} />
                <NotificationFilter value={filters} projects={filterOptions.projects} authors={filterOptions.authors} editing={filterEditing} onEdit={setFilterEditing} onApply={setFilter} />
                <IconAction label="刷新消息" disabled={list.isFetching} onClick={() => void refresh()}>{list.isFetching ? <InlineLoading size={16} /> : <IconRefresh size={16} />}</IconAction>
                <PopupMenu>
                    <PopupMenu.Trigger asChild><IconAction label="更多消息操作"><IconDotsVertical size={16} /></IconAction></PopupMenu.Trigger>
                    <PopupMenu.Content aria-label="消息操作" align="end" size="sm" styles={{ item: { fontSize: 13, fontWeight: 400, padding: 8 }, content: { borderRadius: 12 } }} menu={[
                        { key: 'batch', label: batchMode ? '退出批量选择' : '批量选择', icon: <IconListCheck size={16} />, onClick: () => { setChecked(new Set()); setBatchMode(!batchMode); } },
                        { key: 'read', label: '全部标记已读', icon: <IconChecks size={16} />, disabled: busy || !list.data?.total, onClick: () => void perform('read', [], { all: true }) },
                        { key: 'archive', label: filters.scope === 'archived' ? '返回收件箱' : '查看已归档', icon: filters.scope === 'archived' ? <IconInbox size={16} /> : <IconArchive size={16} />, onClick: () => setFilter({ scope: filters.scope === 'archived' ? 'inbox' : 'archived' }) },
                    ]} />
                </PopupMenu>
            </div>
            {filters.scope === 'archived' && <div className="notification-scope"><IconArchive size={13} />已归档的消息<button type="button" onClick={() => setFilter({ scope: 'inbox' })}>返回收件箱</button></div>}
            <NotificationFilterSummary value={filters} projects={filterOptions.projects} authors={filterOptions.authors} onEdit={setFilterEditing} onApply={setFilter} />
            {pending && <button type="button" className="notification-updates" onClick={() => void refresh()}><IconRefresh size={14} />消息有更新，点击刷新</button>}
            {batchMode && <div className="notification-batch"><Checkbox aria-label="选择当前已加载消息" checked={checked.size === rows.length} indeterminate={checked.size < rows.length} onChange={(event) => setChecked(event.currentTarget.checked ? new Set(rows.map((row) => row.id)) : new Set())} /><span>已选 {checked.size} 条</span>
                <IconAction label="批量标为已读" disabled={busy || !checked.size} onClick={() => void perform('read', rows.filter((row) => checked.has(row.id) && row.announcementStatus !== 'withdrawn'))}><IconMailOpened size={16} /></IconAction>
                <IconAction label="批量标为未读" disabled={busy || !checked.size} onClick={() => void perform('unread', rows.filter((row) => checked.has(row.id) && row.announcementStatus !== 'withdrawn'))}><IconMail size={16} /></IconAction>
                <IconAction label={filters.scope === 'archived' ? '批量移回收件箱' : '批量归档'} disabled={busy || !checked.size} onClick={() => void perform(filters.scope === 'archived' ? 'restore' : 'archive', rows.filter((row) => checked.has(row.id)))}><IconArchive size={16} /></IconAction>
                <IconAction label="取消选择" onClick={() => { setChecked(new Set()); setBatchMode(false); }}><IconX size={15} /></IconAction>
            </div>}
            <MantineProvider withCssVariables={false} withGlobalClasses={false} getRootElement={() => undefined}><ScrollArea className="notification-list-scroll" type="hover" scrollbars="y" styles={{ root: { '--scrollarea-scrollbar-size': '6px' } }} offsetScrollbars={false} overscrollBehavior="contain" classNames={{ viewport: 'notification-rows', content: 'notification-scroll-content', scrollbar: 'notification-scrollbar', thumb: 'notification-scroll-thumb' }} viewportProps={{ 'aria-busy': list.isFetching, onScroll: (event) => { if (!list.isFetching && !needsAnnouncementRevalidation) scrollOffset.current = event.currentTarget.scrollTop; }, onKeyDown: (event) => {
                if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return;
                const buttons = [...event.currentTarget.querySelectorAll<HTMLButtonElement>('.notification-open')];
                const current = buttons.indexOf(document.activeElement as HTMLButtonElement); if (current < 0) return;
                event.preventDefault(); buttons[Math.max(0, Math.min(buttons.length - 1, current + (event.key === 'ArrowDown' ? 1 : -1)))]?.focus();
            } }}>
                {list.isPending || (!list.isError && needsAnnouncementRevalidation) ? <NotificationListSkeleton /> : list.isError ? <Failure message="消息加载失败，稍后重试" retry={() => void refresh()} /> : rows.length === 0 ? <div className="notification-empty"><EmptyState label={filters.q || filters.projectId || filters.projectIds?.length || filters.authorId || filters.authorIds?.length || filters.objectType || filters.objectTypes?.length || filters.announcementTypes?.length || filters.startAt || filters.endAt ? '没有找到符合条件的消息' : filters.scope === 'archived' ? '暂无归档消息' : filters.unread ? '没有未读消息' : '暂无消息'} action={filters.q || filters.projectId || filters.projectIds?.length || filters.authorId || filters.authorIds?.length || filters.objectType || filters.objectTypes?.length || filters.announcementTypes?.length || filters.startAt || filters.endAt ? <Button radius={99} type="text" size="xs" onClick={() => { setSearch(''); setFilters(initialFilters); }}>清除筛选</Button> : undefined} /></div> : rows.map((row) => <article key={row.id} className={`notification-row ${batchMode ? 'is-selectable' : ''} ${row.unread ? 'is-unread' : ''} ${selected === row.id ? 'is-selected' : ''} ${checked.has(row.id) ? 'is-checked' : ''}`}>
                    {batchMode && <div className="notification-row-check"><Checkbox size={14} aria-label={`选择 ${row.objectTitle}`} checked={checked.has(row.id)} onChange={(event) => { const checkedNow = event.currentTarget.checked; setChecked((old) => { const next = new Set(old); checkedNow ? next.add(row.id) : next.delete(row.id); return next; }); }} /></div>}
                    <button type="button" className="notification-open" aria-current={selected === row.id ? 'true' : undefined} aria-pressed={batchMode ? checked.has(row.id) : undefined} onClick={() => batchMode ? toggleChecked(row.id) : select(row.id)}>
                        <NotificationSenderAvatar group={row} />
                        <div className="notification-row-content"><div className="notification-row-title"><NotificationObjectIcon group={row} /><OverflowTooltipText className="notification-row-title-text" tooltipClassName="notification-title-tooltip" position="top" enterDelay={500} tooltipContent={notificationTitle(row)}><span>{row.objectTitle || '未命名事项'}</span>{notificationTitleContext(row) && <><span className="notification-title-divider" aria-hidden="true" /><span>{notificationTitleContext(row)}</span></>}</OverflowTooltipText></div>
                            <div className="notification-row-preview"><span className="notification-row-excerpt">{notificationExcerpt(row.preview)}</span></div>
                            <div className="notification-row-meta"><NotificationTypeBadge group={row} />{row.kind === 'announcement' && <span className="notification-row-object">{announcementTypeLabel(row.announcementType)}</span>}{notificationListNumber(row) && <span className="notification-row-number" title={notificationListNumber(row)}>{notificationListNumber(row)}</span>}{row.count > 1 && <span className="notification-count">{row.count} 条</span>}{row.archived && <IconArchive size={12} />}<time title={formatAbsoluteTime(row.at)} dateTime={new Date(toActivityTimestamp(row.at)).toISOString()}>{formatRelativeTime(row.at)}</time></div>
                        </div>{row.unread && <span className="notification-unread-dot" aria-label="未读" />}
                    </button>
                    <div className="notification-row-action">
                        <IconAction label={row.unread ? '标为已读' : '标为未读'} disabled={busy || row.announcementStatus === 'withdrawn'} onClick={() => void perform(row.unread ? 'read' : 'unread', [row])}>{row.unread ? <IconMailOpened size={15} /> : <IconMail size={15} />}</IconAction>
                        <NotificationRowArchive group={row} busy={busy} onArchive={async () => (await perform('archive', [row])).length > 0} onRestore={() => void perform('restore', [row])} />
                    </div>
                </article>)}
                {list.data?.nextCursor && <Button radius={99} type="text" size="xs" className="notification-load-more" disabled={loadingMore} onClick={() => void more()}>{loadingMore ? '正在加载…' : '加载更多消息'}</Button>}
                {!list.isPending && !list.isError && <p className="notification-retention-hint">仅展示最近 60 天的消息，催办保留 7 天。更早记录可在事项动态中查看。</p>}
            </ScrollArea></MantineProvider>
        </section>
        <div className="notification-divider" hidden={detailsHidden}><div className="drawer-resize-handle notification-resize-handle" data-resizing={dragging || undefined} role="separator" tabIndex={0} aria-label="调整消息列表宽度" aria-orientation="vertical" aria-valuemin={340} aria-valuemax={640} aria-valuenow={width}
            onPointerDown={(event) => { event.currentTarget.setPointerCapture(event.pointerId); setDragging(true); }}
            onPointerMove={(event) => { if (dragging && container.current) persistWidth(clampNotificationWidth(event.clientX - container.current.getBoundingClientRect().left, container.current.clientWidth)); }}
            onPointerUp={() => setDragging(false)} onPointerCancel={() => setDragging(false)} onDoubleClick={() => persistWidth(408)}
            onKeyDown={(event) => { if (!['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(event.key)) return; event.preventDefault(); persistWidth(clampNotificationWidth(event.key === 'Home' ? 340 : event.key === 'End' ? 640 : width + (event.key === 'ArrowRight' ? 16 : -16), container.current?.clientWidth ?? 1200)); }} /></div>
        <section id={detailPaneId} className="notification-detail-pane" aria-label="消息详情" hidden={detailsHidden}>
            {selectedRow ? selectedRow.kind === 'announcement' ? <AnnouncementReading active={!detailsHidden} windowActions={windowActions} key={`${user?.userId}:${selectedRow.id}`} group={selectedRow} onBack={() => { setSelected(null); if (presentation === 'floating') onDetailCollapsedChange?.(true); }} onRead={onRead} busy={busy} onAction={(action, group) => void perform(action, [group])} /> : <NotificationReading centerId={centerId} viewId={manualView?.group === selectedRow.id ? manualView.id : undefined} tab={filters.category} active={!detailsHidden} windowActions={windowActions} key={`${user?.userId}:${selectedRow.id}`} group={selectedRow} onOpenDetail={openDetail} onCompleteTask={group => { if (!group.taskCompleted && group.requirementId && group.objectId) openDetail(group, true); }} onBack={() => presentation === 'floating' && onDetailCollapsedChange ? collapseDetails() : setSelected(null)} onRead={onRead} busy={busy} onAction={(action, group) => void perform(action, [group])} /> : selected && resolved.isPending ? <NotificationDetailSkeleton /> : selected && resolved.isError ? <Failure message="消息不存在或无权访问" retry={() => void resolved.refetch()} /> : <div className="notification-welcome"><span className="notification-welcome-icon"><IconInbox size={30} stroke={1.3} /></span><p>选择一条消息查看详情</p></div>}
        </section>
        {actionError && <div className="notification-action-error" role="alert">{actionError}<button type="button" disabled={list.isFetching} aria-busy={list.isFetching} onClick={() => void refresh()}>{list.isFetching && <InlineLoading size={12} />}{list.isFetching ? '刷新中…' : '刷新'}</button><IconAction label="关闭提示" onClick={() => setActionError('')}><IconX size={14} /></IconAction></div>}
        {notice && <div ref={noticeRef} className="notification-toast" role="status" onMouseEnter={() => setNoticeHovered(true)} onMouseLeave={() => setNoticeHovered(false)} onFocusCapture={() => setNoticeFocused(true)} onBlurCapture={(event) => { if (!event.currentTarget.contains(event.relatedTarget as Node | null)) setNoticeFocused(false); }}><span>{notice.text}</span>{notice.undo && <button type="button" disabled={busy} onClick={() => void undoNotice()}><IconArrowBackUp size={14} />撤销</button>}<IconAction label="关闭操作提示" onClick={() => setNotice(null)}><IconX size={14} /></IconAction></div>}
    </div>{openedDetail && <NoticeDestination.Provider value={destination}><NotificationObjectDetail key={`${openedDetail.objectId}:${openedDetail.latestId}`} group={openedDetail} completeTask={completeInDetail} onClose={closeDetail} /></NoticeDestination.Provider>}</div>;
}

async function activityDetail(...args: Parameters<typeof fetchNotificationDetail>): Promise<ActivityNotificationDetail> {
    const data = await fetchNotificationDetail(...args);
    if (data.kind === 'announcement') throw new Error('消息类型已变化，请刷新');
    return data;
}
function NotificationReading({ centerId, viewId, tab, active = true, windowActions, group, onBack, onRead, busy, onAction, onOpenDetail, onCompleteTask }: { centerId: string; viewId?: string; tab: string; active?: boolean; windowActions?: ReactNode; onOpenDetail: (group: NotificationGroup) => void; onCompleteTask: (group: NotificationGroup) => void; group: ActivityNotificationGroup; onBack: () => void; onRead: (group: NotificationGroup) => Promise<unknown>; busy: boolean; onAction: (action: NotificationAction, group: NotificationGroup) => void }) {
    const user = useCurrentUserStore((state) => state.user);
    const client = useQueryClient();
    const users = useAllUsersQuery({ status: 'ACTIVE', pageSize: 100 });
    const detailKey = ['notifications', 'detail', user?.userId, group.id, group.kind];
    const detail = useQuery({ queryKey: detailKey, queryFn: ({ signal }) => activityDetail(group.id, undefined, signal, group.version, group.kind), refetchOnWindowFocus: false, staleTime: 0, retry: false });
    type ReplyTarget = { id: string; type: 'comment' | 'topic' | 'reply'; name: string };
    const targetDraftKey = buildFormDraftKey('activity-comment', ['notifications-target', user?.userId, group.id]);
    const requestDraftKey = buildFormDraftKey('activity-comment', ['notifications-request', user?.userId, group.id]);
    const [replyTarget, setReplyTargetState] = useState<ReplyTarget | undefined>(() => readFormDraft<ReplyTarget>(targetDraftKey) ?? undefined);
    const setReplyTarget = (target: ReplyTarget | undefined) => { setReplyTargetState(target); saveOrClearFormDraft(targetDraftKey, target ?? null); };
    const [submitting, setSubmitting] = useState(false);
    const [replyError, setReplyError] = useState('');
    const [loadingEarlier, setLoadingEarlier] = useState(false);
    const acknowledged = useRef(false);
    const readingScroll = useRef<HTMLDivElement>(null);
    const located = useRef(false);
    const [highlighted, setHighlighted] = useState<string>();
    useEffect(() => {
        if (!active || !detail.data || detail.isFetching || located.current) return;
        const target = readingScroll.current?.querySelector<HTMLElement>(`[id="notification-message-${group.latestId}"]`);
        if (!target) {
            if (detail.data.nextCursor && !loadingEarlier && !replyError) void loadEarlier();
            return;
        }
        const frame = requestAnimationFrame(() => {
            located.current = true;
            const scroll = readingScroll.current;
            if (scroll) scroll.scrollTop += target.getBoundingClientRect().top - scroll.getBoundingClientRect().top - 24;
            setHighlighted(group.latestId);
        });
        return () => cancelAnimationFrame(frame);
    }, [active, detail.data, detail.isFetching, group.latestId, loadingEarlier, replyError]);
    const retryKey = useRef<{ signature: string; id: string } | undefined>(readFormDraft<{ signature: string; id: string }>(requestDraftKey) ?? undefined);
    useEffect(() => {
        if (!active || !detail.data || detail.isFetching || detail.isError || acknowledged.current) return;
        acknowledged.current = true;
        void onRead(detail.data.group);
    }, [active, detail.data, detail.isFetching, detail.isError, onRead]);
    useEffect(() => {
        if (!highlighted) return;
        const timer = window.setTimeout(() => setHighlighted(undefined), 2400);
        return () => clearTimeout(timer);
    }, [highlighted]);
    const fetchMentions = useCallback(async (query: string) => (users.data ?? []).filter((item) => `${item.username} ${item.userKey}`.toLocaleLowerCase().includes(query.toLocaleLowerCase())).map((item) => ({ id: item.id, username: item.username, avatarUrl: item.avatarUrl })), [users.data]);
    const href = notificationObjectURL(group);
    const noticeDims = { center_id: centerId, view_id: viewId, category: tab, kind: group.kind ?? group.reason ?? group.category, target_module: group.objectType };
    useUsageExposure('notice_view', active && detail.isSuccess ? viewId : undefined, { ...noticeDims, can_navigate: Boolean(href), can_reply: detail.data?.canReply === true });
    const items = detail.data?.items ?? [];
    const replies = [...(detail.data?.replies ?? [])].sort((a, b) => a.createdAt - b.createdAt);
    const currentGroup = { ...detail.data?.group, ...group, ...(group.kind === 'task_urge' && detail.data ? { taskCompleted: Boolean(detail.data.group.taskCompleted) } : {}) };
    const parentRequirement = notificationParentRequirement(currentGroup);
    const projectName = currentGroup.projectName || currentGroup.contextLabel;
    const objectLabel = group.category === 'system' ? '公告' : objectTypes[group.objectType].label;
    const submit = async (payload: ActivityComposerSubmission) => {
        if (!detail.data || submitting) return;
        const target = replyTarget ?? { id: detail.data.replyTargetId, type: detail.data.replyTargetType };
        const input = { content: payload.content, contentFormat: payload.contentFormat, mentionedUserIds: payload.mentionedUserIds, attachments: payload.attachments.map(({ storageObjectId, fileName, fileSize, contentType }) => ({ storageObjectId, fileName, fileSize, contentType })) };
        const signature = JSON.stringify([target, input]);
        if (retryKey.current?.signature !== signature) { retryKey.current = { signature, id: createRuntimeUuid() }; saveOrClearFormDraft(requestDraftKey, retryKey.current); }
        const attempt = { ...noticeDims, attempt_id: createRuntimeUuid() };
        trackUsage('notice_reply_submit', attempt);
        setSubmitting(true); setReplyError('');
        try {
            const reply = await replyToNotification(group.id, target.id, target.type, input, retryKey.current.id, group.version, group.kind);
            trackUsage('notice_reply_result', { ...attempt, result: 'success' });
            client.setQueryData<ActivityNotificationDetail>(detailKey, (old) => old ? { ...old, replies: [...old.replies.filter((item) => item.id !== reply.id), reply] } : old);
            retryKey.current = undefined; saveOrClearFormDraft(requestDraftKey, null); setReplyTarget(undefined);
            void client.invalidateQueries({ queryKey: ['activity'] });
        } catch (error) { trackUsage('notice_reply_result', { ...attempt, result: 'fail' }); setReplyError(error instanceof Error ? error.message : '发送失败，草稿已保留，请重试'); throw error; }
        finally { setSubmitting(false); }
    };
    const loadEarlier = async () => {
        if (!detail.data?.nextCursor) return;
        setLoadingEarlier(true);
        try { const next = await activityDetail(group.id, detail.data.nextCursor, undefined, group.version, group.kind); client.setQueryData<ActivityNotificationDetail>(detailKey, (old) => old ? { ...old, replies: [...old.replies, ...next.replies.filter((item) => !old.replies.some((existing) => existing.id === item.id))], nextCursor: next.nextCursor, hasMore: next.hasMore } : next); }
        catch (error) { setReplyError(error instanceof Error ? error.message : '加载失败'); } finally { setLoadingEarlier(false); }
    };
    return <>
        <header className="notification-detail-header"><IconAction label="返回消息列表" onClick={onBack}><IconArrowLeft size={17} /></IconAction><nav className="notification-breadcrumb" aria-label="关联对象归属">
            {projectName && <span className="notification-project-context" title={projectName}><span className="notification-project-icon" role="img" aria-label="项目"><SidebarMenuItemIcon itemKey="/project-space/projects" fallback={null} /></span><span>{projectName}</span></span>}
            {parentRequirement && <>{projectName && <IconChevronRight size={12} aria-hidden="true" />}<Tooltip label={parentRequirement.label}><Button type="text" size="xs" radius={99} className="notification-parent-link" aria-label={`打开所属需求：${parentRequirement.label}`} onClick={() => onOpenDetail(parentRequirement.target)}><IconFileDescription size={14} stroke={1.5} aria-label="需求" /><span className="notification-parent-label">{parentRequirement.label}</span></Button></Tooltip></>}
            {!projectName && !parentRequirement && <span className="notification-project-context"><NotificationObjectIcon group={currentGroup} /><span>{objectLabel}</span></span>}
        </nav><div className="notification-detail-actions">
            {href && <button type="button" className="notification-soft-button" onClick={() => onOpenDetail(group)}><IconExternalLink size={14} /><span>查看{group.objectType === 'bug' ? 'BUG' : objectLabel}</span></button>}
            <IconAction label={group.unread ? '标为已读' : '标为未读'} disabled={busy || !detail.data} onClick={() => onAction(group.unread ? 'read' : 'unread', currentGroup)}>{group.unread ? <IconMailOpened size={16} /> : <IconMail size={16} />}</IconAction>
            <IconAction label={group.archived ? '移回收件箱' : '归档消息'} disabled={busy || !detail.data} onClick={() => onAction(group.archived ? 'restore' : 'archive', currentGroup)}>{group.archived ? <IconArchiveOff size={16} /> : <IconArchive size={16} />}</IconAction>
        </div><div className="notification-reading-window-actions">{windowActions}</div></header>
        {detail.isPending ? <NotificationDetailSkeleton /> : detail.isError ? <Failure message="内容暂不可用，可能已删除或权限发生变化" retry={() => void detail.refetch()} /> : <>
            <div className="notification-reading-scroll" ref={readingScroll}><div className="notification-reading-content"><NotificationObjectIdentity group={currentGroup} /><h2>{currentGroup.objectTitle}</h2><div className="notification-detail-meta"><time className="notification-detail-time" title={`最新消息 · ${formatAbsoluteTime(group.at)}`} dateTime={new Date(toActivityTimestamp(group.at)).toISOString()}><IconCalendar size={14} /><span>{formatAbsoluteTime(group.at).slice(0, 16)}</span></time><i /><span>{group.kind === 'task_urge' ? '任务催办' : group.category === 'abee' ? 'Abee 汇报' : '协作讨论'}</span><i /><span>{group.count} 条相关提醒</span>{group.archived && <><i /><span>已归档</span></>}</div><div className="notification-conversation-label">{group.kind === 'task_urge' ? '催办提醒' : '讨论'}</div>
                {group.kind === 'task_urge' && <article className="notification-message"><Avatar className="notification-avatar" customDefaultImage={<IconUser size={16} />} customBrokenImage={<IconUser size={16} />} objectFit="cover" size={28} autoContrast rounded name={group.author || '成员'} src={group.avatarUrl} /><div className="notification-message-main"><div className="notification-message-heading"><strong>{group.author || '成员'}</strong><time title={formatAbsoluteTime(group.at)}>{formatRelativeTime(group.at)}</time></div><p className="notification-message-body">催了你一下，请尽快完成任务。</p><Button radius={99} size="sm" type="secondary" className="notification-soft-button" disabled={currentGroup.taskCompleted || !currentGroup.requirementId || !currentGroup.objectId} onClick={() => onCompleteTask(currentGroup)}>{currentGroup.taskCompleted ? <IconClipboardCheck size={14} /> : <IconExternalLink size={14} />}{currentGroup.taskCompleted ? '已完成' : '完成任务'}</Button></div></article>}
                {items.map((item) => <NotificationMessage key={item.id} groupId={group.id} kind={group.kind} sourceVersion={group.version} item={item} highlighted={highlighted === item.id} onOpenDetail={href ? () => onOpenDetail({ ...group, latestId: item.id, rootId: item.id }) : undefined} onReply={detail.data.canReply ? () => setReplyTarget({ id: item.id, type: item.itemType as 'comment' | 'topic', name: item.author?.name || '此消息' }) : undefined} />)}
                {group.category === 'abee' && <NotificationReportHistory group={group} onOpenDetail={onOpenDetail} />}
                {detail.data.hasMore && <Button radius={99} type="text" size="xs" disabled={loadingEarlier} onClick={() => void loadEarlier()}>{loadingEarlier ? '正在加载…' : '加载更多回复'}</Button>}
                {replies.map((reply) => <NotificationMessage key={reply.id} groupId={group.id} kind={group.kind} sourceVersion={group.version} item={reply} highlighted={highlighted === reply.id} onOpenDetail={href ? () => onOpenDetail({ ...group, latestId: reply.id }) : undefined} onReply={detail.data.canReply ? () => setReplyTarget({ id: reply.id, type: 'reply', name: reply.author.name }) : undefined} />)}
            </div></div>
            {group.kind !== 'task_urge' && <div className="notification-composer-dock" data-activity-composer-dock>
                {replyError && <div className="notification-reply-error" role="alert">{replyError}</div>}
                {detail.data.canReply ? <>
                    {replyTarget && <div className="notification-reply-target"><IconMessageReply size={14} /><span>回复 {replyTarget.name}</span><IconAction label="取消指定回复" onClick={() => setReplyTarget(undefined)}><IconX size={14} /></IconAction></div>}
                    <ActivityComposer abeeMentionEnabled={false} objectType={group.objectType} objectId={group.objectId} currentUser={{ name: user?.username, avatarUrl: user?.avatarUrl }} flush submitting={submitting} placeholder="回复消息，输入 @ 提及成员" fetchMentions={fetchMentions} onSubmit={submit} draftKey={buildFormDraftKey('activity-comment', ['notifications', user?.userId, group.id])} />
                </> : <p className="notification-readonly">此讨论为只读，可前往原事项查看详情。</p>}
            </div>}
        </>}
    </>;
}
function NotificationMessage({ groupId, kind, sourceVersion, item, onReply, onOpenDetail, highlighted }: { onOpenDetail?: () => void; highlighted?: boolean; groupId: string; kind?: NotificationGroup['kind']; sourceVersion: string; item: ActivityTimelineItem | ActivityReply; onReply?: () => void }) {
    const [error, setError] = useState('');
    const actor = item.author;
    const timeline = item as ActivityTimelineItem;
    const download = async (attachment: ActivityAttachment) => {
        try {
            const identity = notificationIdentity(groupId, kind);
            const { data } = await request.get<{ url: string }>(`/api/notifications/${encodeURIComponent(identity.id)}/attachments/${encodeURIComponent(attachment.id)}`, { params: { sourceVersion, kind: identity.kind }, skipErrorToast: true });
            const url = new URL(data.url, window.location.origin);
            if (!['https:', 'http:'].includes(url.protocol)) throw new Error('附件地址不可用');
            window.open(url.href, '_blank', 'noopener,noreferrer');
        } catch (cause) { setError(cause instanceof Error ? cause.message : '附件暂不可用'); }
    };
    return <article className={`notification-message ${highlighted ? 'is-highlighted' : ''}`} id={`notification-message-${item.id}`}><Avatar className="notification-avatar" customDefaultImage={<IconUser size={16} />} customBrokenImage={<IconUser size={16} />} objectFit="cover" size={28} autoContrast rounded name={actor?.name || '系统'} src={resolveAbeeAwareAvatarUrl(actor)} /><div className="notification-message-main"><div className="notification-message-heading"><strong>{actor?.name || '系统'}</strong><time title={formatAbsoluteTime(item.createdAt)}>{formatRelativeTime(item.createdAt)}</time>{item.edited && <span>已编辑</span>}{onOpenDetail && <IconAction label="查看原位置" className="notification-message-location" onClick={onOpenDetail}><IconExternalLink size={14} /></IconAction>}</div>
        {'replyTo' in item && item.replyTo && <div className="notification-reply-to">回复 {item.replyTo.author.name}</div>}
        {item.deletedAt ? <span className="notification-readonly">此消息已删除</span> : <>{timeline.title && <h3>{timeline.title}</h3>}{timeline.taskProgress || timeline.bugProgress ? <TaskProgressCommentBody item={timeline} /> : <ActivityContent content={item.content} mentionedUsers={item.mentionedUsers} className="activity-timeline__content notification-message-body" />}
            {item.attachments?.map((file) => <button type="button" className="notification-attachment" key={file.id} onClick={() => void download(file)}><IconPaperclip size={14} /><span>{file.fileName}</span><small>{Math.max(1, Math.round(file.fileSize / 1024))} KB</small></button>)}
            {onReply && <button type="button" className="notification-inline-reply" onClick={onReply}>回复</button>}
        </>}{error && <p role="alert" className="notification-reply-error">{error}</p>}
    </div></article>;
}

function NotificationReportHistory({ group, onOpenDetail }: { group: NotificationGroup; onOpenDetail: (group: NotificationGroup) => void }) {
    const [reports, setReports] = useState<ActivityTimelineItem[]>([]);
    const [cursor, setCursor] = useState<string>();
    const [hasMore, setHasMore] = useState(true);
    const [loading, setLoading] = useState(false);
    const [error, setError] = useState('');
    const load = async () => {
        setLoading(true); setError('');
        try { const next = await fetchNotificationReports(group.id, cursor, group.version, group.kind); setReports((old) => [...old, ...next.items]); setCursor(next.nextCursor); setHasMore(next.hasMore); }
        catch (cause) { setError(cause instanceof Error ? cause.message : '历史汇报加载失败'); }
        finally { setLoading(false); }
    };
    return <div className="notification-report-history">
        {reports.map((item) => <details key={item.id}><summary>{formatAbsoluteTime(item.createdAt)} · {notificationExcerpt(item.content?.raw ?? 'Abee 汇报').slice(0, 50)}</summary><NotificationMessage groupId={group.id} kind={group.kind} sourceVersion={group.version} item={item} />{notificationObjectURL({ ...group, rootId: item.id, latestId: item.id }) && <button type="button" onClick={() => onOpenDetail({ ...group, rootId: item.id, latestId: item.id })} className="notification-soft-button">查看原讨论 <IconExternalLink size={13} /></button>}</details>)}
        {hasMore && <Button radius={99} type="secondary" size="xs" h={28} fz={12} fw={400} leftSection={<IconHistory size={14} stroke={1.5} aria-hidden="true" />} loading={loading} onClick={() => void load()}>{loading ? '正在加载…' : reports.length ? '加载更早汇报' : '查看历史汇报'}</Button>}
        {!hasMore && !reports.length && <p className="notification-readonly">暂无更早汇报</p>}
        {error && <p className="notification-reply-error" role="alert">{error}</p>}
    </div>;
}
