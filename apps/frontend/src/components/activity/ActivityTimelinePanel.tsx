import { WORKBENCH_EVENTS } from '@/lib/analytics';
import { reportWorkbenchContextEvent } from '@/lib/analytics/workbench';
import './activityTimeline.css';
import { showActivityCollabPublishFeedback } from './activityCollabFeedback';
import { ActivityTimelineMarker } from './ActivityTimelineMarker';
import { ActivitySkeleton } from '@/ui/ContentSkeletons';
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type CSSProperties, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { useLocation, useParams, useSearchParams } from 'react-router-dom';
import { Avatar, showNotification } from '@gate/gate-ui';
import {
    useActivityTimelineInfiniteQuery,
    useCreateActivityCommentMutation,
    useCreateActivityReplyMutation,
    fetchAllActivityReplies,
    fetchAllActivityTimeline,
    type ActivityMentionUser,
    type ActivityCollabTargets,
    type ActivityObjectType,
    type ActivityItemType,
    type ActivityReply,
    type ActivityReplyParentItemType,
    type ActivityTimelineItem,
} from '@/api/activityApi';
import { ArtifactPreviewModal, ARTIFACT_PREVIEW_MODAL_ABOVE_DRAWER_Z_INDEX } from '@/components/ArtifactPreviewModal';
import { useAllUsersQuery, useRequirementQuery } from '@/api/requirementApi';
import { useBugDetailQuery } from '@/api/bugApi';
import { useSpacesQuery } from '@/api/spaceApi';
import { useRequirementArtifactContent } from '@/hooks/useRequirementArtifactContent';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { readSelectedProjectSpaceId } from '@/store/selectedProjectSpaceId';
import {
    LIMEN_ENTRY_ACTIVITY,
    LimenThreadStreamProvider,
    useOptionalSharedLimenThreadStreamApi,
} from '@/views/codrive-agent/LimenThreadStreamContext';
import { useCodriveAgentVisibility } from '@/views/codrive-agent/hooks/useCodriveAgentVisibility';
import { useAgentEntryEnabledForCurrentClient } from '@/views/codrive-agent/agentEntryPreference';
import { trackAgentEvent } from '@/views/codrive-agent/telemetry/agentTelemetry';
import { ACTIVITY_ABEE_CONTEXT_RULES_BLOCK } from './activityAbeeContextRules';
import { buildLimenAgentSubmitText } from '@/utils/limenSubmitText';
import { AvatarStack, InlineLoading, SectionHeaderTitle, type AvatarStackItem } from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import { showErrorToast } from '@/utils/errorToast';
import { resolveAbeeAwareAvatarUrl } from './abeeAvatar';
import {
    buildActivityAbeePersistContent,
    isAbeeMentioned,
    textForAbeeAgent,
    withoutAbeeMentionIds,
} from './activityAbeeMentionShared';
import { isActivityAbeeBusy } from './activityAbeeMentionShared';
import {
    ACTIVITY_ABEE_RUNNING_TIMEOUT_MESSAGE,
    armAbeeAwaitingIdleTimer,
    armAbeeRunningTimeout,
    canAutoDismissAbeeAwaiting,
    canTimeoutAbeeRunning,
    clearAbeeAwaitingIdleTimer,
} from './activityAbeeAwaitingIdle';
import { findLastHumanMessageIndex } from './activityAbeeLimenStream';
import { USER_DISMISS_CARD_MESSAGE } from '@/utils/limenInterrupt';
import {
    mergeActivityAttachmentsForLimen,
    stripAttachmentClientFields,
    uploadActivityAttachmentsToLimen,
    uploadRetainedActivityAttachmentsToLimen,
} from './activityAttachmentsForLimen';
import { ensureActivityAttachmentsAreDraft } from './activityAttachmentDraft';
import { ActivityAbeeLimenReply, type ActivityAbeeStreamReply } from './ActivityAbeeLimenReply';
import {
    ActivityAbeeLimenFinalizeHost,
    type ActivityAbeePendingLimen,
} from './ActivityAbeeLimenFinalizeHost';
import { ActivityCommentThread } from './ActivityCommentThread';
import { ActivityComposer, type ActivityComposerSubmission } from './ActivityComposer';
import { buildActivityComposerDraftKey } from './activityComposerDraft';
import { ActivityContent, formatAbsoluteTime } from './activityTimelineShared';
import { isFinalizedArtifactLink, openFinalizedArtifactLink, resolveFinalizedArtifactFromActivityItem } from './activityArtifactPreview';
import { ActivitySystemEventLine } from './ActivitySystemEventLine';
import {
    buildLimenFilesFromActivityAttachments,
    extractMarkdownImageUrls,
} from './activityAbeeLimenFiles';
import {
    buildActivityPageContextAnchor,
    buildActivityPageContextBlock,
} from './activityPageContext';
import { buildActivityThreadContextBlock } from './activityThreadContext';
import {
    clearActivityDeepLinkSearchParams,
    readActivityDeepLinkTarget,
    scheduleScrollToActivityItem,
    scrollToActivityItem,
    type ActivityDeepLinkTarget,
} from './activityDeepLink';
import {
    clearActivityAbeeResume,
    readActivityAbeeResume,
    writeActivityAbeeResume,
} from './activityAbeeResume';

type AbeeLocalReply = ActivityAbeeStreamReply;

type AbeeThreadContextInput = {
    root: ActivityTimelineItem;
    anchorReplyId?: string;
};

type AbeePersistTarget =
    | { kind: 'comment' }
    | {
        kind: 'reply';
        parentItemType: ActivityReplyParentItemType;
        itemId: string;
        threadItemId: string;
        /** 用户消息已通过 create/update API 落库，跳过 sendAbeeViaLimen 内的 create 步骤 */
        skipCreate?: boolean;
    };

type PendingLimenAbeeReply = ActivityAbeePendingLimen;

export type ActivityTimelinePanelProps = {
    objectType: ActivityObjectType;
    /** Live task assignee; historical nextHandlerUserId must not grant feedback access. */
    taskAssigneeUserId?: string | null;
    bugAssigneeUserIds?: string[];
    objectId: string;
    className?: string;
    height?: number | string;
    pageSize?: number;
    headerExtra?: ReactNode;
    onCountChange?: (count: number) => void;
    /** Requirement / task / bug detail sections: no tab padding, Figma 24px stack, no participant chip. */
    embedded?: boolean;
    /** Render the top-level composer into composerContainer instead of the scrolling timeline. */
    dockComposer?: boolean;
    composerContainer?: HTMLElement | null;
    /** Controls the default outer timeline padding classes for non-embedded usage. */
    wrapperPadding?: boolean;
    /** Detail sections can opt into a single-line empty state. */
    emptyVariant?: 'illustrated' | 'compact';
    /** Comment deep-link target. Pages are loaded until found, then the item is highlighted and scrolled into view. */
    initialCommentId?: string;
    /** Parent comment for a reply deep link. The thread is located first, then the exact reply is revealed. */
    initialParentCommentId?: string;
    /** 项目动态：仅 PMO / 超管可编辑、删除项目进展 topic。 */
    canManageProjectProgress?: boolean;
};

function formatTime(timestamp: number) {
    return formatAbsoluteTime(timestamp);
}

function isReplyParentType(itemType: ActivityTimelineItem['itemType']): itemType is ActivityReplyParentItemType {
    return itemType === 'comment' || itemType === 'topic';
}

function ReplyPreview({ replies }: { replies?: ActivityReply[] }) {
    if (!replies?.length) return null;
    return (
        <div className="activity-timeline__replies ml-8 mt-3 flex flex-col gap-3 border-l [border-left-style:solid] border-[var(--color-line-divider-short-divider,var(--app-border))] pl-3" aria-label="回复预览">
            {replies.map((reply) => (
                <div className="flex gap-2" key={reply.id}>
                    <Avatar autoContrast name={reply.author.name} rounded size={20} src={resolveAbeeAwareAvatarUrl(reply.author)} />
                    <div className="min-w-0 flex-1">
                        <div className="flex items-center gap-2 text-[12px] leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">
                            <strong className="font-medium">{reply.author.name}</strong>
                            <time className="ml-auto shrink-0 text-xs leading-4 text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{formatTime(reply.createdAt)}</time>
                        </div>
                        <ActivityContent content={reply.content} mentionedUsers={reply.mentionedUsers} />
                    </div>
                </div>
            ))}
        </div>
    );
}

type TimelineItemProps = {
    item: ActivityTimelineItem;
    collabTargets?: ActivityCollabTargets;
    onCollabSynced?: () => void;
    taskAssigneeUserId?: string | null;
    bugAssigneeUserIds?: string[];
    progressHandlerName?: string;
    progressEvidenceUnavailable?: boolean;
    replySubmitting: boolean;
    currentUser?: { userId?: string; name?: string; avatarUrl?: string };
    fetchMentions: (query: string) => Promise<ActivityMentionUser[]>;
    onSubmitReply: (payload: ActivityComposerSubmission, target?: { itemType: ActivityItemType; id: string }) => Promise<string | undefined>;
    onInvokeAbeeAfterEdit?: (payload: ActivityComposerSubmission, context: {
        entryKind: 'comment' | 'reply';
        entryId: string;
        threadItem: ActivityTimelineItem;
    }) => Promise<void>;
    onPreviewArtifact?: (item: ActivityTimelineItem) => void;
    highlightedCommentId?: string;
    streamingAbeeReplies?: AbeeLocalReply[];
    listedAbeeReplyIds?: string[];
    onContinueAbee?: (text: string) => void;
    focusItemId?: string | null;
    onFocusResolved?: () => void;
    highlightedReplyId?: string;
    abeeBusy?: boolean;
    canManageProjectProgress?: boolean;
};

type ActivityFilter = 'all' | 'comments' | 'changes';
const ACTIVITY_FILTERS: { value: ActivityFilter; label: string; itemTypes?: ActivityItemType[] }[] = [
    { value: 'all', label: '全部' },
    { value: 'comments', label: '评论', itemTypes: ['comment', 'topic'] },
    { value: 'changes', label: '变更', itemTypes: ['system_event'] },
];

const UNGROUPED_FEEDBACK_EVENTS = new Set(['feedback_rollback_node', 'feedback_return_confirmation', 'feedback_return_processing', 'feedback_terminate', 'feedback_restart']);

function sameSystemEventGroup(previous: ActivityTimelineItem, item: ActivityTimelineItem) {
    if (item.objectType === 'feedback' && item.eventType && UNGROUPED_FEEDBACK_EVENTS.has(item.eventType)) return false;
    const previousActor = previous.actor ?? previous.author;
    const actor = item.actor ?? item.author;
    return Boolean(previous.eventType && item.eventType)
        && previous.eventType === item.eventType
        && previous.actionType === item.actionType
        && previousActor?.id === actor?.id
        && previousActor?.type === actor?.type
        && formatTime(previous.occurredAt).slice(0, 10) === formatTime(item.occurredAt).slice(0, 10);
}

type TimelineRenderGroup =
    | { type: 'system_events'; items: ActivityTimelineItem[] }
    | { type: 'item'; item: ActivityTimelineItem };

function groupConsecutiveSystemEvents(items: ActivityTimelineItem[]): TimelineRenderGroup[] {
    const groups: TimelineRenderGroup[] = [];
    let systemEvents: ActivityTimelineItem[] = [];

    const flushSystemEvents = () => {
        if (systemEvents.length === 0) return;
        groups.push({ type: 'system_events', items: systemEvents });
        systemEvents = [];
    };

    for (const item of items) {
        if (item.itemType === 'system_event') {
            const previous = systemEvents[systemEvents.length - 1];
            if (previous && !sameSystemEventGroup(previous, item)) flushSystemEvents();
            systemEvents.push(item);
            continue;
        }
        flushSystemEvents();
        groups.push({ type: 'item', item });
    }

    flushSystemEvents();
    return groups;
}


function TimelineItem({
    item,
    collabTargets,
    onCollabSynced,
    taskAssigneeUserId,
    bugAssigneeUserIds,
    progressHandlerName,
    progressEvidenceUnavailable,
    replySubmitting,
    currentUser,
    fetchMentions,
    onSubmitReply,
    onInvokeAbeeAfterEdit,
    onPreviewArtifact,
    highlightedCommentId,
    streamingAbeeReplies = [],
    listedAbeeReplyIds,
    onContinueAbee,
    focusItemId = null,
    onFocusResolved,
    highlightedReplyId,
    abeeBusy = false,
    canManageProjectProgress,
}: TimelineItemProps) {
    const actor = item.author ?? item.actor;
    const isSystemEvent = item.itemType === 'system_event';

    if (item.itemType === 'comment' || item.itemType === 'topic') {
        return (
            <ActivityCommentThread
                collabTargets={collabTargets}
                onCollabSynced={onCollabSynced}
                taskAssigneeUserId={taskAssigneeUserId}
                bugAssigneeUserIds={bugAssigneeUserIds}
                progressHandlerName={progressHandlerName}
                progressEvidenceUnavailable={progressEvidenceUnavailable}
                abeeBusy={abeeBusy}
                currentUser={currentUser}
                fetchMentions={fetchMentions}
                focusItemId={focusItemId}
                item={item}
                onFocusResolved={onFocusResolved}
                replySubmitting={replySubmitting}
                streamingAbeeReplies={streamingAbeeReplies}
                listedAbeeReplyIds={listedAbeeReplyIds}
                onContinueAbee={onContinueAbee}
                onSubmitReply={onSubmitReply}
                onInvokeAbeeAfterEdit={onInvokeAbeeAfterEdit ? (payload, context) => (
                    onInvokeAbeeAfterEdit(payload, { ...context, threadItem: item })
                ) : undefined}
                highlighted={item.id === highlightedCommentId}
                highlightedReplyId={item.id === highlightedCommentId ? highlightedReplyId : undefined}
                canManageProjectProgress={canManageProjectProgress}
            />
        );
    }

    if (isSystemEvent) {
        return (
            <article className="activity-timeline__item activity-timeline__item--system">
                <ActivityTimelineMarker item={item} />
                <ActivitySystemEventLine item={item} onPreviewArtifact={onPreviewArtifact} />
                <ActivityContent className="activity-timeline__content mt-1.5" content={item.content} />
            </article>
        );
    }

    return (
        <article className="activity-timeline__item">
            <ActivityTimelineMarker item={item} />
            <div className="activity-thread__card">
            <div className="flex items-center gap-2 text-[12px] leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">
                <Avatar autoContrast name={actor?.name ?? '系统'} rounded size={20} src={resolveAbeeAwareAvatarUrl(actor)} />
                <strong className="font-medium">{actor?.name ?? '系统'}</strong>
                <time className="ml-auto shrink-0 text-xs leading-4 text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{formatTime(item.occurredAt || item.createdAt)}</time>
            </div>
            {item.title ? (
                <div className="mt-2 flex items-center gap-2 text-[12px] font-semibold leading-5 text-[var(--color-text-text-primary,var(--app-text))]">
                    {item.title}
                    {item.status === 'resolved' ? <span className="rounded-full bg-[var(--tag-status-completed-bg,var(--app-status-completed-bg))] px-1.5 py-px text-[11px] font-medium text-[var(--tag-status-completed-text,var(--app-status-completed-text))]">已解决</span> : null}
                </div>
            ) : null}
            <ActivityContent content={item.content} mentionedUsers={item.mentionedUsers} />
            <ReplyPreview replies={item.replyPreview} />
            {item.replyCount && item.replyCount > (item.replyPreview?.length ?? 0) ? <div className="ml-8 mt-2 text-xs text-[var(--color-link-default,var(--app-accent))]">还有 {item.replyCount - (item.replyPreview?.length ?? 0)} 条回复</div> : null}
            </div>
        </article>
    );
}

/** Unified activity timeline and top-level comment composer for a detail object. */
function ActivityTimelinePanelInner({
    objectType,
    taskAssigneeUserId,
    bugAssigneeUserIds,
    objectId,
    className,
    height,
    pageSize = 20,
    headerExtra,
    onCountChange,
    embedded = false,
    dockComposer = false,
    composerContainer,
    wrapperPadding = true,
    emptyVariant = 'illustrated',
    initialCommentId,
    initialParentCommentId,
    canManageProjectProgress,
}: ActivityTimelinePanelProps) {
    const currentUser = useCurrentUserStore((state) => state.user);
    const activeUsers = useAllUsersQuery({ status: 'ACTIVE', pageSize: 100 });
    const fetchMentions = useCallback(async (query: string): Promise<ActivityMentionUser[]> => {
        const keyword = query.trim().toLocaleLowerCase();
        return (activeUsers.data ?? [])
            .filter((user) => !keyword
                || user.username.toLocaleLowerCase().includes(keyword)
                || user.userKey.toLocaleLowerCase().includes(keyword))
            .map((user) => ({ id: user.id, username: user.username, avatarUrl: user.avatarUrl }));
    }, [activeUsers.data]);
    const currentUserSummary = useMemo(
        () => ({ userId: currentUser?.userId, name: currentUser?.username, avatarUrl: currentUser?.avatarUrl }),
        [currentUser?.avatarUrl, currentUser?.userId, currentUser?.username],
    );
    const [activityFilter, setActivityFilter] = useState<ActivityFilter>('all');
    const [expandedEventGroups, setExpandedEventGroups] = useState<Set<string>>(() => new Set());
    const timeline = useActivityTimelineInfiniteQuery({
        objectType,
        objectId,
        includeSystemEvents: true,
        includeCollabSyncTargets: objectType === 'project' || objectType === 'requirement' || objectType === 'feedback',
        itemTypes: ACTIVITY_FILTERS.find((filter) => filter.value === activityFilter)?.itemTypes,
        includeReplyPreview: true,
        replyPreviewLimit: 3,
        pageSize,
    });
    const createComment = useCreateActivityCommentMutation();
    const createReply = useCreateActivityReplyMutation();
    const [replySubmittingItemIds, setReplySubmittingItemIds] = useState<Set<string>>(() => new Set());
    const [abeeReplies, setAbeeReplies] = useState<AbeeLocalReply[]>([]);
    /** 落库后、拆流式卡前：挡住快照里没有的 Abee 回复。 */
    const [abeeRevealGate, setAbeeRevealGate] = useState<{ threadItemId: string; listedReplyIds: string[] } | null>(null);
    const abeeBusy = useMemo(() => isActivityAbeeBusy(abeeReplies), [abeeReplies]);
    const location = useLocation();
    const params = useParams();
    const [searchParams, setSearchParams] = useSearchParams();
    const deepLinkTarget = useMemo(() => readActivityDeepLinkTarget(searchParams), [searchParams]);
    const deepLinkFocusResolvedRef = useRef(false);
    const initialCommentFocusResolvedKeyRef = useRef<string | null>(null);
    const limenApi = useOptionalSharedLimenThreadStreamApi();
    const resetActivityThread = limenApi?.resetThread;
    const adoptActivityThreadId = limenApi?.adoptThreadId;
    const activityEntityKey = `${objectType}:${objectId}`;
    const activityEntityKeyRef = useRef(activityEntityKey);
    const resumeAttemptedForEntityRef = useRef<string | null>(null);
    const pendingLimenAbeeRef = useRef<PendingLimenAbeeReply | null>(null);
    /** 换实体才 reset；同实体首屏/刷新不要清，否则接不回 sessionStorage 里的 thread。 */
    useEffect(() => {
        if (!objectId.trim()) return;
        const prev = activityEntityKeyRef.current;
        if (prev === activityEntityKey) return;
        activityEntityKeyRef.current = activityEntityKey;
        clearAbeeAwaitingIdleTimer(pendingLimenAbeeRef.current);
        pendingLimenAbeeRef.current = null;
        setAbeeReplies([]);
        resetActivityThread?.();
    }, [activityEntityKey, objectId, resetActivityThread]);
    const agentVisible = useCodriveAgentVisibility();
    const agentEntryEnabled = useAgentEntryEnabledForCurrentClient();
    const limenReady = Boolean(
        agentVisible
        && agentEntryEnabled
        && limenApi,
    );

    const syncActivityAbeeResumeSnapshot = useCallback(() => {
        const pending = pendingLimenAbeeRef.current;
        const threadId = limenApi?.threadId?.trim() ?? '';
        if (!pending || !threadId || pending.phase === 'persisting') return;
        writeActivityAbeeResume({
            v: 1,
            objectType,
            objectId,
            threadId,
            replyId: pending.replyId,
            baselineMessageCount: pending.baselineMessageCount,
            phase: pending.phase === 'awaiting_user' ? 'awaiting_user' : 'running',
            persist: {
                parentItemType: pending.persist.parentItemType,
                itemId: pending.persist.itemId,
                threadItemId: pending.persist.threadItemId,
            },
            createdAt: Date.now(),
        });
    }, [limenApi?.threadId, objectId, objectType]);

    useEffect(() => {
        syncActivityAbeeResumeSnapshot();
    }, [syncActivityAbeeResumeSnapshot, limenApi?.threadId]);

    const selectedSpaceId = readSelectedProjectSpaceId();
    const { data: spacesData } = useSpacesQuery(undefined, Boolean(selectedSpaceId));
    const selectedSpace = useMemo(
        () => spacesData?.list?.find((space) => space.id === selectedSpaceId),
        [spacesData?.list, selectedSpaceId],
    );
    // 与悬浮窗 T41 对齐：复用详情 query 缓存，把编号/标题注入 page_context.entity。
    const boundRequirementId = objectType === 'requirement' ? objectId : undefined;
    const boundBugId = objectType === 'bug' ? objectId : undefined;
    const { data: boundRequirement } = useRequirementQuery(boundRequirementId);
    const { data: boundBug } = useBugDetailQuery(boundBugId);
    const boundRequirementSummary = useMemo(
        () => (boundRequirementId && boundRequirement
            ? { no: boundRequirement.requirementNo ?? null, title: boundRequirement.title ?? null }
            : null),
        [boundRequirementId, boundRequirement],
    );
    const boundBugSummary = useMemo(
        () => (boundBugId && boundBug
            ? { no: boundBug.bugNo ?? null, title: boundBug.title ?? null }
            : null),
        [boundBugId, boundBug],
    );
    const boundEntitySummary = boundRequirementSummary ?? boundBugSummary;
    const firstPage = timeline.data?.pages[0];
    const collabTargetsSnapshot = useRef<{ key: string; targets?: ActivityCollabTargets }>();
    if (firstPage) collabTargetsSnapshot.current = { key: activityEntityKey, targets: firstPage.collabSyncTargets };
    const collabTargets = collabTargetsSnapshot.current?.key === activityEntityKey ? collabTargetsSnapshot.current.targets : undefined;
    // Filtering must not unmount an in-progress composer while the next query loads.
    // Never carry permissions across detail objects; fresh responses remain authoritative.
    const permissionSnapshot = useRef<{ key: string; value: NonNullable<typeof firstPage>['permissions'] } | null>(null);
    if (firstPage?.permissions) permissionSnapshot.current = { key: activityEntityKey, value: firstPage.permissions };
    const permissions = firstPage?.permissions
        ?? (permissionSnapshot.current?.key === activityEntityKey ? permissionSnapshot.current.value : undefined);
    const requirementId = objectType === 'requirement' ? objectId : firstPage?.requirementId ?? '';
    const { resolveArtifactFile } = useRequirementArtifactContent(requirementId);
    const [artifactPreview, setArtifactPreview] = useState<{
        previewKey: string;
        fileName: string;
        body: string;
        format?: string;
        mimeType?: string;
        loading?: boolean;
    } | null>(null);
    const items = useMemo(
        () => timeline.data?.pages.flatMap((page) => page.items ?? []) ?? [],
        [timeline.data?.pages],
    );
    const timelineGroups = useMemo(() => groupConsecutiveSystemEvents(items), [items]);
    const visibleCount = items.length;
    const loadMoreSentinelRef = useRef<HTMLDivElement | null>(null);
    const autoFetchingNextPageRef = useRef(false);
    const topRef = useRef<HTMLElement | null>(null);
    const preservedScrollTopRef = useRef<number | null>(null);
    const headerRef = useRef<HTMLElement | null>(null);
    const activityParticipants = useMemo<AvatarStackItem[]>(() => {
        const participants = new Map<string, AvatarStackItem>();
        const addActor = (actor: ActivityTimelineItem['author']) => {
            if (!actor || actor.type !== 'user' || participants.has(actor.id)) return;
            participants.set(actor.id, { id: actor.id, name: actor.name, avatarUrl: actor.avatarUrl });
        };
        for (const item of items) {
            addActor(item.author ?? item.actor);
            for (const reply of item.replyPreview ?? []) addActor(reply.author);
        }
        return [...participants.values()];
    }, [items]);
    const style: CSSProperties | undefined = height == null ? undefined : { height };
    const rootClassName = [
        'activity-timeline flex min-h-0 flex-col',
        embedded ? 'activity-timeline--embedded gap-4 overflow-visible px-4 [&>header]:-mx-4' : 'gap-4 overflow-auto',
        !embedded && wrapperPadding ? 'px-5 pb-5 pt-4' : undefined,
        className,
    ].filter(Boolean).join(' ');

    useEffect(() => {
        deepLinkFocusResolvedRef.current = false;
        setActivityFilter('all');
        setExpandedEventGroups(new Set());
    }, [deepLinkTarget?.itemId, deepLinkTarget?.itemType, objectId, objectType]);

    useEffect(() => {
        if (initialCommentId || initialParentCommentId) setActivityFilter('all');
    }, [initialCommentId, initialParentCommentId]);

    const resolveDeepLinkFocus = useCallback(() => {
        if (deepLinkFocusResolvedRef.current) return;
        deepLinkFocusResolvedRef.current = true;
        setSearchParams((current) => clearActivityDeepLinkSearchParams(current), { replace: true });
    }, [setSearchParams]);

    const resolveThreadFocusItemId = useCallback((item: ActivityTimelineItem, target: ActivityDeepLinkTarget) => {
        if (target.itemType === 'reply') {
            const threadRootId = target.parentItemId?.trim() || '';
            if (threadRootId && item.id === threadRootId) {
                return target.itemId;
            }
            return null;
        }
        if (item.id === target.itemId) {
            return target.itemId;
        }
        return null;
    }, []);

    useEffect(() => {
        if (activityFilter === 'all') onCountChange?.(visibleCount);
    }, [activityFilter, onCountChange, visibleCount]);

    useEffect(() => {
        if (!deepLinkTarget || deepLinkFocusResolvedRef.current || timeline.isLoading) {
            return;
        }
        if (deepLinkTarget.itemType === 'reply') {
            const threadRootId = deepLinkTarget.parentItemId?.trim() || '';
            if (!threadRootId || !items.some((item) => item.id === threadRootId)) {
                if (timeline.hasNextPage && !timeline.isFetchingNextPage) {
                    void timeline.fetchNextPage();
                }
                return;
            }
            return;
        }
        if (!items.some((item) => item.id === deepLinkTarget.itemId)) {
            if (timeline.hasNextPage && !timeline.isFetchingNextPage) {
                void timeline.fetchNextPage();
            }
            return;
        }
        window.requestAnimationFrame(() => {
            if (scrollToActivityItem(deepLinkTarget.itemId)) {
                resolveDeepLinkFocus();
            }
        });
    }, [
        deepLinkTarget,
        items,
        resolveDeepLinkFocus,
        timeline.fetchNextPage,
        timeline.hasNextPage,
        timeline.isFetchingNextPage,
        timeline.isLoading,
    ]);

    useEffect(() => {
        const targetCommentId = initialParentCommentId || initialCommentId;
        if (!targetCommentId) {
            initialCommentFocusResolvedKeyRef.current = null;
            return;
        }
        const focusKey = `${objectType}:${objectId}:${initialParentCommentId ?? ''}:${initialCommentId ?? ''}`;
        if (initialCommentFocusResolvedKeyRef.current === focusKey || timeline.isFetchingNextPage) return;
        const target = items.find((item) => item.id === targetCommentId);
        if (!target && timeline.hasNextPage) {
            void timeline.fetchNextPage();
            return;
        }
        if (!target) return;
        const scrollToTarget = () => {
            if (scrollToActivityItem(targetCommentId)) {
                initialCommentFocusResolvedKeyRef.current = focusKey;
            }
        };
        const frameId = window.requestAnimationFrame(scrollToTarget);
        // Drawer entrance transitions can restore the scroll container after the
        // first frame. Re-apply once the transition has settled.
        const timeoutId = window.setTimeout(scrollToTarget, 360);
        return () => {
            window.cancelAnimationFrame(frameId);
            window.clearTimeout(timeoutId);
        };
    }, [initialCommentId, initialParentCommentId, items, objectId, objectType, timeline.fetchNextPage, timeline.hasNextPage, timeline.isFetchingNextPage]);
    useEffect(() => {
        const sentinel = loadMoreSentinelRef.current;
        if (!sentinel || !timeline.hasNextPage || timeline.isFetchingNextPage) return;

        const observer = new IntersectionObserver(([entry]) => {
            if (!entry.isIntersecting || autoFetchingNextPageRef.current) return;

            autoFetchingNextPageRef.current = true;
            void timeline.fetchNextPage().finally(() => {
                autoFetchingNextPageRef.current = false;
            });
        }, { rootMargin: '200px 0px' });

        observer.observe(sentinel);
        return () => observer.disconnect();
    }, [timeline.fetchNextPage, timeline.hasNextPage, timeline.isFetchingNextPage]);

    useLayoutEffect(() => {
        const container = topRef.current;
        if (!container || timeline.isLoading || !timeline.data) return;

        if (timeline.isFetching) {
            if (preservedScrollTopRef.current === null) {
                preservedScrollTopRef.current = container.scrollTop;
            }
            return;
        }

        if (preservedScrollTopRef.current !== null) {
            container.scrollTop = preservedScrollTopRef.current;
            preservedScrollTopRef.current = null;
        }
    }, [timeline.data, timeline.isFetching, timeline.isLoading]);

    const scrollToNewActivityItem = useCallback((itemId?: string) => {
        const id = itemId?.trim() ?? '';
        if (!id) return;
        scheduleScrollToActivityItem(id, { behavior: 'auto', block: 'center', highlight: false });
    }, []);

    /** 流式 running 满 5 分钟仍未收口：停 limen、关流式卡、清 resume。 */
    const dismissAbeeReplyDueToRunningTimeout = useCallback((replyId: string) => {
        const pending = pendingLimenAbeeRef.current;
        if (!canTimeoutAbeeRunning(pending, replyId)) return;

        clearAbeeAwaitingIdleTimer(pending);
        pendingLimenAbeeRef.current = null;
        clearActivityAbeeResume(objectType, objectId);
        void limenApi?.stop();
        setAbeeReplies((prev) => prev.filter((item) => item.id !== replyId));
        showNotification({ type: 'warning', message: ACTIVITY_ABEE_RUNNING_TIMEOUT_MESSAGE });
    }, [limenApi, objectId, objectType]);

    const sendAbeeViaLimen = useCallback(async (
        payload: ActivityComposerSubmission,
        persist: AbeePersistTarget = { kind: 'comment' },
        mentionedUserIds: string[] = [],
        threadContext?: AbeeThreadContextInput,
    ): Promise<string | undefined> => {
        const persistContent = payload.content.trim();
        const agentText = textForAbeeAgent(persistContent);
        const limenMediaAttachments = payload.limenMediaAttachments ?? [];
        let fileAttachments = payload.attachments ?? [];
        try {
            fileAttachments = persist.kind === 'comment' && payload.collabSync ? fileAttachments : await ensureActivityAttachmentsAreDraft(fileAttachments, {
                objectType,
                objectId,
            });
        } catch (error) {
            showNotification({
                type: 'error',
                message: error instanceof Error ? error.message : '附件准备失败',
            });
            throw error;
        }
        const limenUploadAttachments = mergeActivityAttachmentsForLimen(
            fileAttachments,
            limenMediaAttachments,
        );
        const retainedAttachments = payload.retainedAttachments ?? [];
        const hasLimenFiles = limenUploadAttachments.length > 0 || retainedAttachments.length > 0;
        const hasInlineMedia = extractMarkdownImageUrls(persistContent).length > 0;
        if (!agentText && !hasLimenFiles && !hasInlineMedia) return undefined;
        if (!limenApi || !limenReady) return undefined;

        const userContent = buildActivityAbeePersistContent(persistContent);
        const mentionIds = withoutAbeeMentionIds(mentionedUserIds);
        const apiAttachments = stripAttachmentClientFields(fileAttachments);
        let limenFiles: Awaited<ReturnType<typeof uploadActivityAttachmentsToLimen>> = [];
        if (hasLimenFiles) {
            try {
                if (limenUploadAttachments.length > 0) {
                    limenFiles = await uploadActivityAttachmentsToLimen(limenUploadAttachments);
                }
                if (retainedAttachments.length > 0) {
                    limenFiles = [
                        ...limenFiles,
                        ...await uploadRetainedActivityAttachmentsToLimen(retainedAttachments),
                    ];
                }
            } catch (error) {
                showNotification({
                    type: 'error',
                    message: error instanceof Error ? error.message : '附件发送给 Abee 失败',
                });
                throw error;
            }
        }
        if (hasInlineMedia && limenMediaAttachments.length === 0) {
            const inlineLimenFiles = await buildLimenFilesFromActivityAttachments(payload.content, []);
            if (inlineLimenFiles.length > 0) {
                limenFiles = [...limenFiles, ...inlineLimenFiles];
            }
        }
        let resolvedPersist: Extract<AbeePersistTarget, { kind: 'reply' }>;
        let createdUserItemId: string | undefined;
        try {
            if (persist.kind === 'reply' && persist.skipCreate) {
                resolvedPersist = {
                    kind: 'reply',
                    parentItemType: persist.parentItemType,
                    itemId: persist.itemId,
                    threadItemId: persist.threadItemId,
                };
                createdUserItemId = persist.itemId;
            } else if (persist.kind === 'reply') {
                // 用户消息挂在当前 reply 目标下；Abee 完成后应回复「用户刚发的这条」，避免显示「Abee 回复 Abee」
                const created = await createReply.mutateAsync({
                    parentItemType: persist.parentItemType,
                    itemId: persist.itemId,
                    objectType,
                    objectId,
                    content: userContent,
                    contentFormat: 'markdown',
                    mentionedUserIds: mentionIds,
                    attachments: apiAttachments,
                });
                const userReplyId = created.reply?.id;
                if (!userReplyId) {
                    throw new Error('回复创建成功但未返回 id');
                }
                resolvedPersist = {
                    kind: 'reply',
                    parentItemType: 'reply',
                    itemId: userReplyId,
                    threadItemId: persist.threadItemId,
                };
                createdUserItemId = userReplyId;
                showNotification({ type: 'success', message: '回复成功' });
            } else {
                // 用户消息落为评论；Abee 完成后作为该评论的回复写入 replies API
                const created = await createComment.mutateAsync({
                    objectType,
                    objectId,
                    content: userContent,
                    contentFormat: 'markdown',
                    mentionedUserIds: mentionIds,
                    attachments: apiAttachments,
                    clientRequestId: payload.clientRequestId,
                    collabSync: payload.collabSync,
                });
                showActivityCollabPublishFeedback(created.item?.collabSync);
                const commentId = created.item?.id;
                if (!commentId) {
                    throw new Error('评论创建成功但未返回 id');
                }
                resolvedPersist = {
                    kind: 'reply',
                    parentItemType: 'comment',
                    itemId: commentId,
                    threadItemId: commentId,
                };
                createdUserItemId = commentId;
                showNotification({ type: 'success', message: '评论成功' });
                scrollToNewActivityItem(commentId);
            }
            if (!(persist.kind === 'reply' && persist.skipCreate)) reportWorkbenchContextEvent(WORKBENCH_EVENTS.ABEE_COMMENT_SEND_RESULT, { entity_type: objectType });
        } catch (error) {
            showNotification({
                type: 'error',
                message: error instanceof Error ? error.message : (persist.kind === 'reply' ? '回复失败' : '评论失败'),
            });
            throw error;
        }

        const pageContextAnchor = persist.kind === 'reply' && threadContext
            ? buildActivityPageContextAnchor({
                root: threadContext.root,
                replyToItemType: persist.parentItemType,
                replyToItemId: persist.itemId,
            })
            : undefined;

        let activityPageContextBlock = '';
        let activityThreadContextBlock = '';
        try {
            const timelineItems = await fetchAllActivityTimeline(objectType, objectId);
            activityPageContextBlock = await buildActivityPageContextBlock({
                objectType,
                objectId,
                timelineItems,
                fetchReplies: fetchAllActivityReplies,
                anchor: pageContextAnchor,
            });
            if (threadContext) {
                const parentItemType = threadContext.root.itemType === 'topic' ? 'topic' : 'comment';
                const replies = await fetchAllActivityReplies(parentItemType, threadContext.root.id);
                activityThreadContextBlock = buildActivityThreadContextBlock(
                    threadContext.root,
                    replies,
                    threadContext.anchorReplyId,
                );
            }
        } catch {
            activityPageContextBlock = '';
            activityThreadContextBlock = '';
        }

        const finalText = buildLimenAgentSubmitText({
            text: agentText,
            files: limenFiles,
            mentions: [],
            activityPageContextBlock,
            activityThreadContextBlock,
            activityContextRulesBlock: ACTIVITY_ABEE_CONTEXT_RULES_BLOCK,
            context: {
                pathname: location.pathname,
                search: location.search,
                spaceId: selectedSpaceId || undefined,
                spaceName: selectedSpace?.name,
                routeId: params.id ?? objectId,
                currentUserRoles: currentUser?.roles,
                user: currentUser
                    ? { id: currentUser.userId, name: currentUser.username, role: currentUser.roles?.[0] }
                    : undefined,
                entitySummary: boundEntitySummary,
            },
        });
        if (!finalText) {
            return createdUserItemId;
        }
        const replyId = `abee-${Date.now()}`;
        trackAgentEvent('agent_message_sent', { input_kind: 'limen', duration_ms: null });
        try {
            limenApi.submit(finalText, limenFiles.length > 0 ? limenFiles : undefined);
        } catch {
            showNotification({
                type: 'error',
                message: `${persist.kind === 'reply' ? '回复' : '评论'}已发布，Abee 回复失败，请稍后重试`,
            });
            return createdUserItemId;
        }
        const baselineMessageCount = findLastHumanMessageIndex(limenApi.getMessages());
        pendingLimenAbeeRef.current = {
            replyId,
            baselineMessageCount,
            sawLoading: false,
            phase: 'running',
            persist: resolvedPersist,
        };
        armAbeeRunningTimeout(
            pendingLimenAbeeRef.current,
            () => dismissAbeeReplyDueToRunningTimeout(replyId),
        );
        syncActivityAbeeResumeSnapshot();
        setAbeeReplies((prev) => [
            {
                id: replyId,
                status: 'streaming',
                content: '',
                createdAt: Date.now(),
                threadItemId: resolvedPersist.threadItemId,
                baselineMessageCount,
            },
            ...prev,
        ]);
        return createdUserItemId;
    }, [
        boundEntitySummary,
        createComment,
        createReply,
        currentUser,
        dismissAbeeReplyDueToRunningTimeout,
        limenReady,
        limenApi,
        location.pathname,
        location.search,
        objectId,
        objectType,
        params.id,
        scrollToNewActivityItem,
        selectedSpace?.name,
        selectedSpaceId,
        syncActivityAbeeResumeSnapshot,
    ]);

    const dismissAbeeReplyDueToIdle = useCallback((replyId: string) => {
        const pending = pendingLimenAbeeRef.current;
        if (!canAutoDismissAbeeAwaiting(pending, replyId)) return;

        clearAbeeAwaitingIdleTimer(pending);
        pendingLimenAbeeRef.current = null;
        clearActivityAbeeResume(objectType, objectId);
        limenApi?.submit(USER_DISMISS_CARD_MESSAGE);
        setAbeeReplies((prev) => prev.filter((item) => item.id !== replyId));
    }, [limenApi, objectId, objectType]);

    const continueAbeeAfterUserAction = useCallback((text: string) => {
        const pending = pendingLimenAbeeRef.current;
        const trimmed = text.trim();
        if (!pending || !limenApi || !trimmed) return;
        if (pending.phase !== 'awaiting_user') return;
        clearAbeeAwaitingIdleTimer(pending);
        pending.phase = 'running';
        pending.sawLoading = false;
        armAbeeRunningTimeout(
            pending,
            () => dismissAbeeReplyDueToRunningTimeout(pending.replyId),
        );
        syncActivityAbeeResumeSnapshot();
        setAbeeReplies((prev) => prev.map((item) => (
            item.id === pending.replyId
                ? { ...item, status: 'streaming' }
                : item
        )));
        limenApi.submit(trimmed);
    }, [dismissAbeeReplyDueToRunningTimeout, limenApi, syncActivityAbeeResumeSnapshot]);

    useEffect(() => () => {
        clearAbeeAwaitingIdleTimer(pendingLimenAbeeRef.current);
    }, []);

    useEffect(() => {
        if (!limenReady || !adoptActivityThreadId || !objectId.trim()) return;
        if (resumeAttemptedForEntityRef.current === activityEntityKey) return;
        resumeAttemptedForEntityRef.current = activityEntityKey;

        const snapshot = readActivityAbeeResume(objectType, objectId);
        if (!snapshot) return;

        adoptActivityThreadId(snapshot.threadId);
        pendingLimenAbeeRef.current = {
            replyId: snapshot.replyId,
            baselineMessageCount: snapshot.baselineMessageCount,
            // 等 messages hydrate / 重挂流；预置 true 会在空 messages 时误报「未返回有效内容」。
            sawLoading: false,
            phase: snapshot.phase,
            persist: {
                kind: 'reply',
                parentItemType: snapshot.persist.parentItemType,
                itemId: snapshot.persist.itemId,
                threadItemId: snapshot.persist.threadItemId,
            },
        };
        setAbeeReplies([{
            id: snapshot.replyId,
            status: snapshot.phase === 'awaiting_user' ? 'awaiting_user' : 'streaming',
            content: '',
            createdAt: snapshot.createdAt,
            threadItemId: snapshot.persist.threadItemId,
            baselineMessageCount: snapshot.baselineMessageCount,
        }]);
        if (snapshot.phase === 'awaiting_user') {
            armAbeeAwaitingIdleTimer(
                pendingLimenAbeeRef.current,
                () => dismissAbeeReplyDueToIdle(snapshot.replyId),
            );
        } else {
            armAbeeRunningTimeout(
                pendingLimenAbeeRef.current,
                () => dismissAbeeReplyDueToRunningTimeout(snapshot.replyId),
            );
        }
    }, [
        activityEntityKey,
        adoptActivityThreadId,
        dismissAbeeReplyDueToIdle,
        dismissAbeeReplyDueToRunningTimeout,
        limenReady,
        objectId,
        objectType,
    ]);

    const invokeAbeeAfterEdit = useCallback(async (
        payload: ActivityComposerSubmission,
        context: {
            entryKind: 'comment' | 'reply';
            entryId: string;
            threadItem: ActivityTimelineItem;
        },
    ) => {
        if (objectType === 'feedback' || !isAbeeMentioned(payload.mentionedUserIds)) return;
        if (abeeBusy) {
            showNotification({ type: 'warning', message: 'Abee 思考中，请稍后再 @Abee' });
            return;
        }
        const mentionedUserIds = withoutAbeeMentionIds(payload.mentionedUserIds);
        const { threadItem, entryId, entryKind } = context;
        const persist: Extract<AbeePersistTarget, { kind: 'reply' }> = entryKind === 'comment'
            ? {
                kind: 'reply',
                parentItemType: 'comment',
                itemId: entryId,
                threadItemId: threadItem.id,
                skipCreate: true,
            }
            : {
                kind: 'reply',
                parentItemType: 'reply',
                itemId: entryId,
                threadItemId: threadItem.id,
                skipCreate: true,
            };
        const threadContext: AbeeThreadContextInput = {
            root: threadItem,
            anchorReplyId: entryKind === 'reply' ? entryId : undefined,
        };

        if (limenReady && limenApi) {
            await sendAbeeViaLimen(payload, persist, mentionedUserIds, threadContext);
            return;
        }

        showNotification({ type: 'error', message: 'Abee 暂不可用，请稍后重试' });
    }, [
        abeeBusy,
        limenReady,
        limenApi,
        sendAbeeViaLimen,
    ]);

    const submit = async (payload: ActivityComposerSubmission) => {
        if (activityFilter === 'changes') setActivityFilter('comments');
        const abeeMentioned = objectType !== 'feedback' && isAbeeMentioned(payload.mentionedUserIds);
        if (abeeBusy && abeeMentioned) {
            showNotification({ type: 'warning', message: 'Abee 思考中，请稍后再 @Abee' });
            return;
        }
        const mentionedUserIds = withoutAbeeMentionIds(payload.mentionedUserIds);

        // Abee 仅走 Limen；配置未就绪时先保留用户评论。
        if (abeeMentioned && limenReady && limenApi) {
            await sendAbeeViaLimen(payload, { kind: 'comment' }, mentionedUserIds);
            return;
        }

        try {
            const attachments = payload.collabSync ? payload.attachments : await ensureActivityAttachmentsAreDraft(payload.attachments ?? [], {
                objectType,
                objectId,
            });
            const created = await createComment.mutateAsync({
                objectType,
                objectId,
                content: payload.content,
                contentFormat: payload.contentFormat,
                mentionedUserIds,
                attachments,
                clientRequestId: payload.clientRequestId,
                collabSync: payload.collabSync,
            });
            showNotification({ type: 'success', message: '评论成功' });
            showActivityCollabPublishFeedback(created.item?.collabSync);
            scrollToNewActivityItem(created.item?.id);
            if (abeeMentioned) reportWorkbenchContextEvent(WORKBENCH_EVENTS.ABEE_COMMENT_SEND_RESULT, { entity_type: objectType });
        } catch (error) {
            showNotification({ type: 'error', message: error instanceof Error ? error.message : '评论失败' });
            throw error;
        }

        if (!abeeMentioned) return;

        showNotification({ type: 'error', message: '评论已发布，Abee 暂不可用，请稍后重试' });
    };
    const submitReplyTo = async (
        parent: ActivityTimelineItem,
        payload: ActivityComposerSubmission,
        target?: { itemType: ActivityItemType; id: string },
    ): Promise<string | undefined> => {
        const abeeMentioned = objectType !== 'feedback' && isAbeeMentioned(payload.mentionedUserIds);
        if (abeeBusy && abeeMentioned) {
            showNotification({ type: 'warning', message: 'Abee 思考中，请稍后再 @Abee' });
            return;
        }
        const mentionedUserIds = withoutAbeeMentionIds(payload.mentionedUserIds);
        const replyTarget: AbeePersistTarget | null = target?.itemType === 'reply'
            ? {
                kind: 'reply',
                parentItemType: 'reply',
                itemId: target.id,
                threadItemId: parent.id,
            }
            : isReplyParentType(parent.itemType)
                ? {
                    kind: 'reply',
                    parentItemType: parent.itemType,
                    itemId: parent.id,
                    threadItemId: parent.id,
                }
                : null;

        if (abeeMentioned && limenReady && limenApi && replyTarget) {
            setReplySubmittingItemIds((ids) => new Set(ids).add(parent.id));
            try {
                return await sendAbeeViaLimen(
                    payload,
                    replyTarget,
                    mentionedUserIds,
                    {
                        root: parent,
                        anchorReplyId: target?.itemType === 'reply' ? target.id : undefined,
                    },
                );
            } finally {
                setReplySubmittingItemIds((ids) => {
                    const next = new Set(ids);
                    next.delete(parent.id);
                    return next;
                });
            }
        }

        setReplySubmittingItemIds((ids) => new Set(ids).add(parent.id));
        try {
            const attachments = await ensureActivityAttachmentsAreDraft(payload.attachments ?? [], {
                objectType,
                objectId,
            });
            if (target?.itemType === 'reply') {
                const created = await createReply.mutateAsync({
                    parentItemType: 'reply',
                    itemId: target.id,
                    objectType,
                    objectId,
                    content: payload.content,
                    contentFormat: payload.contentFormat,
                    mentionedUserIds,
                    attachments,
                });
                showNotification({
                    type: abeeMentioned ? 'warning' : 'success',
                    message: abeeMentioned ? '回复已发布，Abee 暂不可用，请稍后重试' : '回复成功',
                });
                if (abeeMentioned) reportWorkbenchContextEvent(WORKBENCH_EVENTS.ABEE_COMMENT_SEND_RESULT, { entity_type: objectType });
                return created?.reply?.id;
            }
            if (!isReplyParentType(parent.itemType)) return undefined;
            const created = await createReply.mutateAsync({
                parentItemType: parent.itemType,
                itemId: parent.id,
                objectType,
                objectId,
                content: payload.content,
                contentFormat: payload.contentFormat,
                mentionedUserIds,
                attachments,
            });
            showNotification({
                type: abeeMentioned ? 'warning' : 'success',
                message: abeeMentioned ? '回复已发布，Abee 暂不可用，请稍后重试' : '回复成功',
            });
            if (abeeMentioned) reportWorkbenchContextEvent(WORKBENCH_EVENTS.ABEE_COMMENT_SEND_RESULT, { entity_type: objectType });
            return created?.reply?.id;
        } catch (error) {
            showNotification({ type: 'error', message: error instanceof Error ? error.message : '回复失败' });
            throw error;
        } finally {
            setReplySubmittingItemIds((ids) => {
                const next = new Set(ids);
                next.delete(parent.id);
                return next;
            });
        }
    };

    const openArtifactPreview = useCallback(async (item: ActivityTimelineItem) => {
        const target = resolveFinalizedArtifactFromActivityItem(item);
        if (!target) return;
        if (isFinalizedArtifactLink(target)) {
            if (!openFinalizedArtifactLink(target.sourceUrl)) {
                showNotification({ type: 'warning', message: '链接地址无效' });
            }
            return;
        }
        if (!requirementId) {
            showNotification({ type: 'warning', message: '缺少需求 ID，无法预览产物' });
            return;
        }

        const previewKey = `${requirementId}:${target.artifactId}`;
        setArtifactPreview({
            previewKey,
            fileName: target.fileName,
            body: '',
            loading: true,
        });

        try {
            const resolved = await resolveArtifactFile(
                {
                    artifactId: target.artifactId,
                    name: target.fileName,
                    fileName: target.fileName,
                },
                { forceRefresh: true, preferRemoteContent: true },
            );
            setArtifactPreview((current) => (
                current?.previewKey === previewKey
                    ? {
                        ...current,
                        fileName: resolved.fileName,
                        body: resolved.body,
                        format: resolved.format,
                        mimeType: resolved.mimeType,
                        loading: false,
                    }
                    : current
            ));
        } catch (error) {
            setArtifactPreview((current) => (
                current?.previewKey === previewKey
                    ? { ...current, loading: false }
                    : current
            ));
            showErrorToast(error, '文件内容加载失败');
        }
    }, [resolveArtifactFile, requirementId]);

    const header = (
        <header ref={headerRef} className="flex min-h-8 flex-wrap items-center justify-between gap-2" data-node-id={embedded ? '1221:131237' : '1229:143356'}>
            <div className="flex shrink-0 items-center" data-node-id={embedded ? '1221:131238' : '1229:143357'}>
                <SectionHeaderTitle title="动态" />
            </div>
            <div className="flex flex-wrap items-center gap-2" data-node-id="1229:143361">
                <div role="group" aria-label="动态筛选" className="activity-timeline__filters">
                    {ACTIVITY_FILTERS.map((filter) => (
                        <button key={filter.value} type="button" aria-pressed={activityFilter === filter.value}
                            onClick={() => setActivityFilter(filter.value)}>
                            {filter.label}
                        </button>
                    ))}
                </div>
                {!embedded && activityParticipants.length ? (
                    <div
                        aria-label="动态参与人"
                        className="flex h-8 items-center rounded-full bg-[var(--color-cmpt-button-soft,var(--app-surface-alt))] p-1.5"
                        data-node-id="1229:143362"
                    >
                        <AvatarStack
                            ariaLabel="查看动态参与人"
                            className="[&_[data-avatar-stack-overlap]>span]:ring-[var(--color-cmpt-button-soft,var(--app-surface-alt))]"
                            items={activityParticipants}
                            maxVisible={5}
                            overlap
                            showNames={false}
                            size={20}
                            expandOnMultiple
                        />
                    </div>
                ) : null}
                {headerExtra}
            </div>
        </header>
    );

    let body: ReactNode;
    if (timeline.isLoading) {
        body = (
            <ActivitySkeleton />
        );
    } else if (timeline.isError) {
        body = (
            <div className="flex min-h-[120px] items-center justify-center text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">动态加载失败，请稍后重试。</div>
        );
    } else if (permissions?.canView === false) {
        body = <EmptyState label="暂无权限查看动态" />;
    } else {
        const topLevelAbeeReplies = activityFilter === 'changes' ? [] : abeeReplies.filter((reply) => !reply.threadItemId);
        body = (
            <>
                <div className={`activity-timeline__entries ${emptyVariant === 'compact' && !timelineGroups.length && !abeeReplies.length ? '' : 'pb-6'}`}>
                    {topLevelAbeeReplies.length ? (
                        <div className="activity-timeline__item" data-abee-replies>
                            <ActivityTimelineMarker item={{ itemType: 'comment' }} />
                            {topLevelAbeeReplies.map((reply) => (
                                    <ActivityAbeeLimenReply
                                        key={reply.id}
                                        reply={reply}
                                        onContinue={continueAbeeAfterUserAction}
                                    />
                                ))}
                        </div>
                    ) : null}
                    {timelineGroups.length ? (
                        timelineGroups.map((group) => {
                            if (group.type === 'system_events') {
                                const firstId = group.items[0]?.id ?? 'empty';
                                const collapsible = group.items.length >= 3;
                                const expanded = expandedEventGroups.has(firstId);
                                const visibleItems = collapsible && !expanded ? group.items.slice(0, 1) : group.items;
                                return (
                                    <div
                                        key={`system-${firstId}`}
                                        className="activity-timeline__system-event-group flex flex-col"
                                        data-activity-timeline-group="system-events"
                                    >
                                        {visibleItems.map((item) => (
                                            <TimelineItem
                                                currentUser={currentUserSummary}
                                                fetchMentions={fetchMentions}
                                                item={item}
                                                key={item.id}
                                                replySubmitting={false}
                                                highlightedCommentId={initialParentCommentId || initialCommentId}
                                                highlightedReplyId={initialParentCommentId ? initialCommentId : undefined}
                                                onPreviewArtifact={openArtifactPreview}
                                                onSubmitReply={(payload, target) => submitReplyTo(item, payload, target)}
                                            />
                                        ))}
                                        {collapsible ? (
                                            <button type="button" className="activity-timeline__group-toggle"
                                                aria-expanded={expanded}
                                                onClick={() => setExpandedEventGroups((current) => {
                                                    const next = new Set(current);
                                                    if (next.has(firstId)) next.delete(firstId); else next.add(firstId);
                                                    return next;
                                                })}>
                                                {expanded ? '收起' : `展开 ${group.items.length - 1} 条`}
                                            </button>
                                        ) : null}
                                    </div>
                                );
                            }

                            const item = group.item;
                            const threadFocusItemId = deepLinkTarget
                                ? resolveThreadFocusItemId(item, deepLinkTarget)
                                : null;
                            return (
                                <TimelineItem
                                    abeeBusy={abeeBusy}
                                    collabTargets={collabTargets}
                                    onCollabSynced={() => { void timeline.refetch(); }}
                                    taskAssigneeUserId={taskAssigneeUserId}
                                    bugAssigneeUserIds={bugAssigneeUserIds}
                                    progressHandlerName={item.bugProgress
                                        ? item.bugProgress.nextHandlerUserIds.map(id => activeUsers.data?.find(user => user.id === id)?.username || (id === currentUserSummary?.userId ? currentUserSummary.name : id)).join('、')
                                        : activeUsers.data?.find((user) => user.id === item.taskProgress?.nextHandlerUserId)?.username}
                                    progressEvidenceUnavailable={item.taskProgress?.evidenceCommentIds?.some((id) => items.some((entry) => entry.id === id && Boolean(entry.deletedAt)))}
                                    canManageProjectProgress={canManageProjectProgress}
                                    currentUser={currentUserSummary}
                                    fetchMentions={fetchMentions}
                                    focusItemId={threadFocusItemId}
                                    item={item}
                                    key={item.id}
                                    onFocusResolved={resolveDeepLinkFocus}
                                    replySubmitting={replySubmittingItemIds.has(item.id)}
                                    streamingAbeeReplies={abeeReplies.filter((reply) => reply.threadItemId === item.id)}
                                    listedAbeeReplyIds={abeeRevealGate?.threadItemId === item.id ? abeeRevealGate.listedReplyIds : undefined}
                                    onContinueAbee={continueAbeeAfterUserAction}
                                    highlightedCommentId={initialParentCommentId || initialCommentId}
                                    highlightedReplyId={initialParentCommentId ? initialCommentId : undefined}
                                    onPreviewArtifact={openArtifactPreview}
                                    onSubmitReply={(payload, target) => submitReplyTo(item, payload, target)}
                                    onInvokeAbeeAfterEdit={invokeAbeeAfterEdit}
                                />
                            );
                        })
                    ) : topLevelAbeeReplies.length || (activityFilter !== 'changes' && abeeReplies.length) ? null : (
                        <EmptyState label={activityFilter === 'comments' ? '暂无评论' : activityFilter === 'changes' ? '暂无变更' : '暂无动态'} variant={emptyVariant} className={emptyVariant === 'compact' ? 'h-8 px-2' : undefined} />
                    )}
                </div>
                {timeline.hasNextPage ? (
                    <div
                        ref={loadMoreSentinelRef}
                        aria-label="加载更多动态"
                        className="flex h-10 items-center justify-center"
                    >
                        {timeline.isFetchingNextPage ? <InlineLoading /> : null}
                    </div>
                ) : null}
            </>
        );
    }

    const composerFlush = embedded || dockComposer;
    const composer = permissions?.canView !== false && permissions?.canComment ? (
        <ActivityComposer
            abeeMentionDisabled={abeeBusy}
            collabTargets={collabTargets}
            currentUser={currentUserSummary}
            draftKey={buildActivityComposerDraftKey(objectType, objectId)}
            fetchMentions={fetchMentions}
            flush={composerFlush}
            objectId={objectId}
            objectType={objectType}
            submitting={createComment.isPending}
            onSubmit={submit}
        />
    ) : null;
    const dockedComposer = dockComposer && composer && composerContainer
        ? createPortal(composer, composerContainer)
        : null;
    const inlineComposer = dockComposer ? null : composer;

    return (
        <section ref={topRef} className={rootClassName} style={style} aria-label="动态" data-node-id={embedded ? '1221:131235' : undefined}>
            <ActivityAbeeLimenFinalizeHost
                createReply={createReply}
                dismissAbeeReplyDueToIdle={dismissAbeeReplyDueToIdle}
                objectId={objectId}
                objectType={objectType}
                pendingRef={pendingLimenAbeeRef}
                selectedSpaceId={selectedSpaceId}
                setAbeeReplies={setAbeeReplies}
                setAbeeRevealGate={setAbeeRevealGate}
                syncActivityAbeeResumeSnapshot={syncActivityAbeeResumeSnapshot}
            />
            {header}
            {body}
            {inlineComposer}
            {dockedComposer}
            {artifactPreview ? (
                <ArtifactPreviewModal
                    open
                    fileName={artifactPreview.fileName}
                    body={artifactPreview.body}
                    format={artifactPreview.format}
                    mimeType={artifactPreview.mimeType}
                    loading={artifactPreview.loading}
                    previewSource="task-result"
                    zIndex={embedded ? ARTIFACT_PREVIEW_MODAL_ABOVE_DRAWER_Z_INDEX : undefined}
                    onClose={() => setArtifactPreview(null)}
                />
            ) : null}
        </section>
    );
}

export function ActivityTimelinePanel(props: ActivityTimelinePanelProps) {
    return (
        <LimenThreadStreamProvider entry={LIMEN_ENTRY_ACTIVITY}>
            <ActivityTimelinePanelInner {...props} />
        </LimenThreadStreamProvider>
    );
}
