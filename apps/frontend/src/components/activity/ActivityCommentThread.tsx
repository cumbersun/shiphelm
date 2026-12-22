import { WORKBENCH_EVENTS } from '@/lib/analytics';
import { reportWorkbenchContextEvent } from '@/lib/analytics/workbench';
import { ActivityTimelineMarker } from './ActivityTimelineMarker';
import { ActivityTimelineIcon } from './activityTimelineIcons';
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type CSSProperties, type ReactNode } from 'react';
import { Avatar, Button, showNotification, Tooltip } from '@gate/gate-ui';
import taskProgressFeedbackImage from '@/assets/task-progress-feedback.png';
import taskProgressAgreeSolid from '@/assets/task-progress-agree-solid.svg';
import taskProgressDisagreeSolid from '@/assets/task-progress-disagree-solid.svg';
import { taskProgressTone } from '@/utils/taskProgressPresentation';
import { ArtifactPreviewModal, ARTIFACT_PREVIEW_MODAL_ABOVE_DRAWER_Z_INDEX } from '@/components/ArtifactPreviewModal';
import { getArtifactPreviewKind } from '@/utils/artifactMarkdown';
import { InlineLoading } from '@/ui';
import { TaskProgressCommentBody } from './TaskProgressCommentBody';
import {
    syncActivityCollab,
    type ActivityCollabStatus,
    type ActivityCollabTargets,
    fetchActivityAttachmentContentAsFile,
    fetchActivityAttachmentDownloadURL,
    fetchAllActivityReplies,
    useActivityRepliesInfiniteQuery,
    useDeleteActivityCommentMutation,
    useDeleteActivityReplyMutation,
    useDeleteActivityTopicMutation,
    useTaskProgressFeedbackMutation,
    useUpdateActivityCommentMutation,
    useUpdateActivityReplyMutation,
    useUpdateActivityTopicMutation,
    type ActivityMentionUser,
    type ActivityObjectType,
    type ActivityReply,
    type ActivityTimelineItem,
} from '@/api/activityApi';
import { DangerConfirmDialog, PopupMenu } from '@/ui';
import { ActivityAbeeLimenReply, type ActivityAbeeStreamReply } from './ActivityAbeeLimenReply';
import { ActivityComposer, type ActivityComposerSubmission } from './ActivityComposer';
import { ActivityContent, formatAbsoluteTime, formatRelativeTime } from './activityTimelineShared';
import { activityItemDomId, scrollToActivityItem } from './activityDeepLink';
import { resolveAbeeAwareAvatarUrl, isAbeeActor } from './abeeAvatar';
import { withImpliedAbeeMention, withoutAbeeMentionIds, isAbeeMentioned, buildActivityAbeePersistContent } from './activityAbeeMentionShared';
import { excludeUnlistedAbeeReplies } from './activityAbeePersistSync';
import {
    mergeActivityThreadReplies,
    shouldRefetchExpandedThreadReplies,
    shouldScrollThreadAfterReplySubmit,
} from './activityCommentThreadReplies';
import { ensureActivityAttachmentsAreDraft } from './activityAttachmentDraft';
import { ProjectProgressHealthSelector } from './ProjectProgressHealthSelector';
import { ProjectProgressHealthStatus } from './ProjectProgressHealthStatus';
import {
    isProjectProgressTimelineItem,
    resolveProjectProgressItemPermissions,
} from './projectProgressPermissions';

function ActivityDownloadIcon({ className }: { className?: string }) {
    return (
        <svg aria-hidden className={className} fill="none" viewBox="0 0 16 16" xmlns="http://www.w3.org/2000/svg">
            <g transform="translate(1.39975 1.33333)">
                <path d="M1.20052 11.3997H12V7.33333H13.2005V12C13.2005 12.3314 12.9316 12.6003 12.6003 12.6003H0.60026C0.441131 12.6003 0.288303 12.537 0.175781 12.4245C0.0632594 12.312 0 12.1591 0 12V7.33333H1.20052V11.3997Z" fill="currentColor" />
                <path d="M7.19596 7.875L8.83854 6.23242L9.68685 7.08073L7.02018 9.74805C6.78598 9.98225 6.40557 9.98201 6.17122 9.74805L3.51432 7.09115L4.36328 6.24219L5.99544 7.87435V0H7.19596V7.875Z" fill="currentColor" />
            </g>
        </svg>
    );
}

function MoreIcon({ className }: { className?: string }) {
    return (
        <svg aria-hidden className={className} fill="none" viewBox="0 0 16 16" xmlns="http://www.w3.org/2000/svg">
            <g fill="currentColor" transform="translate(1 7)">
                <path d="M0 0H2V2H0V0Z" />
                <path d="M6 0H8V2H6V0Z" />
                <path d="M12 0H14V2H12V0Z" />
            </g>
        </svg>
    );
}

function DeleteMenuIcon({ className }: { className?: string }) {
    return (
        <svg aria-hidden className={className} fill="none" viewBox="0 0 20 20" xmlns="http://www.w3.org/2000/svg">
            <g fill="currentColor" transform="translate(2.5 2.583)">
                <path d="M8.25033 10.7503H6.74967V5.75033H8.25033V10.7503Z" />
                <path clipRule="evenodd" d="M15 2.5V4.00065H12.8337V14.0837C12.8337 14.4979 12.4975 14.834 12.0833 14.834H2.91667C2.50245 14.834 2.16634 14.4979 2.16634 14.0837V4.00065H0V2.5H15ZM3.66699 13.3333H11.333V4.00065H3.66699V13.3333Z" fillRule="evenodd" />
                <path d="M10.8333 1.50065H4.16667V0H10.8333V1.50065Z" />
            </g>
        </svg>
    );
}

type ThreadEntry = { collabSync?: ActivityCollabStatus } & (
    | { kind: 'comment' | 'topic'; id: string; author?: { id?: string; name: string; avatarUrl?: string }; createdAt: number; content?: { raw: string }; mentionedUsers?: ActivityTimelineItem['mentionedUsers']; attachments?: ActivityTimelineItem['attachments']; permissions?: ActivityTimelineItem['permissions']; title?: string; deletedAt?: number | null; edited?: boolean }
    | { kind: 'reply'; id: string; parentItemId: string; parentItemType: ActivityReply['parentItemType']; author?: { id?: string; name: string; avatarUrl?: string }; createdAt: number; content?: { raw: string }; mentionedUsers?: ActivityReply['mentionedUsers']; attachments?: ActivityReply['attachments']; permissions?: ActivityReply['permissions']; deletedAt?: number | null; replyTo?: ActivityReply['replyTo']; edited?: boolean });

function replyExcerpt(entry: ThreadEntry) {
    if (entry.deletedAt) return '此消息已删除';
    return (entry.content?.raw ?? '')
        .replace(/\[([^\]]+)\]\([^)]+\)/g, '$1')
        .replace(/[#*>_`~]/g, '')
        .replace(/\s+/g, ' ')
        .trim()
        .slice(0, 160);
}

type InlineEditConfig = {
    autoFocus: boolean;
    currentUser?: ActivityCommentThreadProps['currentUser'];
    disabled: boolean;
    submitting: boolean;
    fetchMentions: ActivityCommentThreadProps['fetchMentions'];
    abeeMentionDisabled?: boolean;
    objectType: ActivityObjectType;
    objectId: string;
    value?: string;
    existingAttachments?: ActivityTimelineItem['attachments'];
    placeholder: string;
    editorLeading?: ReactNode;
    editorGapClassName?: string;
    onCancel: () => void;
    onSubmit: (payload: ActivityComposerSubmission) => Promise<void>;
    rootId: string;
};

export type ActivityThreadAbeeStreamReply = ActivityAbeeStreamReply;

export type ActivityCommentThreadProps = {
    item: ActivityTimelineItem;
    taskAssigneeUserId?: string | null;
    bugAssigneeUserIds?: string[];
    progressHandlerName?: string;
    progressEvidenceUnavailable?: boolean;
    currentUser?: { userId?: string; name?: string; avatarUrl?: string };
    replySubmitting: boolean;
    fetchMentions: (query: string) => Promise<ActivityMentionUser[]>;
    highlighted?: boolean;
    collabTargets?: ActivityCollabTargets;
    onCollabSynced?: () => void;
    onSubmitReply: (payload: ActivityComposerSubmission, target?: { itemType: 'comment' | 'topic' | 'reply'; id: string }) => Promise<string | undefined>;
    /** 编辑保存后若正文 @Abee，由 Panel 发起 limen 流式回复。 */
    onInvokeAbeeAfterEdit?: (payload: ActivityComposerSubmission, context: {
        entryKind: 'comment' | 'reply';
        entryId: string;
    }) => Promise<void>;
    streamingAbeeReplies?: ActivityThreadAbeeStreamReply[];
    /** 落库后、拆流式卡前：只展示快照里已有的 Abee 回复。 */
    listedAbeeReplyIds?: string[];
    onContinueAbee?: (text: string) => void;
    focusItemId?: string | null;
    onFocusResolved?: () => void;
    highlightedReplyId?: string;
    /** Abee 思考/流式期间置灰 @Abee，并禁止回复 Abee 消息。 */
    abeeBusy?: boolean;
    /** 项目进展 topic：仅 PMO / 超管可编辑与删除。 */
    canManageProjectProgress?: boolean;
};

function TaskProgressFeedback({ item }: { item: ActivityTimelineItem }) {
    const mutation = useTaskProgressFeedbackMutation();
    const [feedback, setFeedback] = useState((item.bugProgress ?? item.taskProgress)?.feedback ?? null);
    const [submitting, setSubmitting] = useState(false);
    const submittingRef = useRef(false);

    useEffect(() => {
        setFeedback((item.bugProgress ?? item.taskProgress)?.feedback ?? null);
    }, [item.id, (item.bugProgress ?? item.taskProgress)?.feedback]);

    const submit = async (value: 'AGREE' | 'DISAGREE') => {
        if (submittingRef.current) return;
        const previous = feedback;
        const next = feedback === value ? null : value;
        if (next) reportWorkbenchContextEvent(WORKBENCH_EVENTS.ABEE_FEEDBACK, { feedback: next === 'AGREE' ? 'up' : 'down', entity_type: item.objectType, insight_type: item.origin?.type ?? 'task_progress' });
        submittingRef.current = true;
        setSubmitting(true);
        setFeedback(next);
        try {
            await mutation.mutateAsync({ commentId: item.id, value: next, objectType: item.objectType, objectId: item.objectId });
        } catch (error) {
            setFeedback(previous);
            showNotification({ type: 'error', message: error instanceof Error ? error.message : '反馈保存失败' });
        } finally {
            submittingRef.current = false;
            setSubmitting(false);
        }
    };

    return (
        <div role="group" aria-label="Abee建议是否准确？" className="flex h-[17px] w-[153px] shrink-0 items-center gap-[4px] rounded-[6px] text-[12px] leading-[17px] text-[var(--color-text-text-secondary)]">
            <span className="w-[113px] shrink-0 whitespace-nowrap !font-['PingFang_SC',sans-serif]">Abee建议是否准确？</span>
            <div className="flex h-[14px] w-[36px] shrink-0 items-center gap-[8px]">
                {(['AGREE', 'DISAGREE'] as const).map((value) => (
                    <Tooltip
                        key={value}
                        label={value === 'AGREE' ? '准确' : '不准确'}
                        position="top"
                        withArrow
                        arrowPosition="center"
                        arrowSize={10}
                        offset={0}
                        withinPortal
                        zIndex={1500}
                        events={{ hover: true, focus: true }}
                        classNames={{ tooltip: '!text-[12px] !leading-[16px]' }}
                    >
                        <Button
                            type="text"
                            size="xxs"
                            htmlType="button"
                            aria-label={value === 'AGREE' ? '准确' : '不准确'}
                            aria-pressed={feedback === value}
                            disabled={submitting || mutation.isPending}
                            onClick={() => void submit(value)}
                            className={`!size-[14px] !min-h-[14px] !min-w-[14px] !border-0 !bg-transparent !p-0 disabled:cursor-wait ${feedback === value ? '!text-[var(--color-core-yellow-6)]' : '!text-[var(--color-text-text-secondary)]'}`}
                        >
                            <span aria-hidden className="block size-[14px] bg-current" style={feedback === value ? {
                                maskImage: `url("${value === 'AGREE' ? taskProgressAgreeSolid : taskProgressDisagreeSolid}")`,
                                maskSize: '14px 14px',
                                maskRepeat: 'no-repeat',
                            } : {
                                maskImage: `url(${taskProgressFeedbackImage})`,
                                maskSize: '153px 17px',
                                maskPosition: value === 'AGREE' ? '-117px -1.5px' : '-139px -1.5px',
                                maskRepeat: 'no-repeat',
                            }} />
                        </Button>
                    </Tooltip>
                ))}
            </div>
        </div>
    );
}


export function ActivityCommentThread({
    item,
    collabTargets,
    onCollabSynced,
    taskAssigneeUserId,
    bugAssigneeUserIds,
    progressHandlerName,
    progressEvidenceUnavailable,
    currentUser,
    replySubmitting,
    fetchMentions,
    onSubmitReply,
    highlighted = false,
    onInvokeAbeeAfterEdit,
    streamingAbeeReplies = [],
    listedAbeeReplyIds,
    onContinueAbee,
    focusItemId = null,
    onFocusResolved,
    highlightedReplyId,
    abeeBusy = false,
    canManageProjectProgress,
}: ActivityCommentThreadProps) {
    const [expanded, setExpanded] = useState(Boolean(highlightedReplyId));
    const [focusReplyCache, setFocusReplyCache] = useState<ActivityReply[]>([]);
    const [composerFocused, setComposerFocused] = useState(false);
    const [composerRevealNonce, setComposerRevealNonce] = useState(0);
    const [composerOpen, setComposerOpen] = useState(false);
    // Keep visited reply editors mounted in this thread so rich text, mentions and uploads
    // survive closing or switching recipients. All drafts are discarded on thread unmount.
    const [replyDraftTargets, setReplyDraftTargets] = useState<ThreadEntry[]>([]);
    const [replyToTarget, setReplyToTarget] = useState<ThreadEntry | null>(null);
    const [deleteTarget, setDeleteTarget] = useState<ThreadEntry | null>(null);
    const [editTarget, setEditTarget] = useState<ThreadEntry | null>(null);
    const [editRiskType, setEditRiskType] = useState<string>();
    const composerRootRef = useRef<HTMLDivElement | null>(null);
    const replyTriggerRef = useRef<HTMLElement | null>(null);
    const revealComposerAfterRenderRef = useRef(false);
    const articleRef = useRef<HTMLElement | null>(null);
    const [pendingScrollReplyId, setPendingScrollReplyId] = useState<string | null>(null);
    const focusHandledRef = useRef(false);
    const parentItemType = item.itemType === 'topic' ? 'topic' : 'comment';
    const extraReplies = useActivityRepliesInfiniteQuery(
        { parentItemType, itemId: item.id, pageSize: 20 },
        expanded,
    );
    const loadMoreRepliesSentinelRef = useRef<HTMLDivElement | null>(null);
    useEffect(() => {
        const sentinel = loadMoreRepliesSentinelRef.current;
        if (!sentinel || !expanded || !extraReplies.hasNextPage || extraReplies.isFetchingNextPage) return;
        const observer = new IntersectionObserver(([entry]) => {
            if (!entry?.isIntersecting || extraReplies.isFetchingNextPage) return;
            void extraReplies.fetchNextPage();
        }, {
            // 在 sentinel 距离视口底部 180px 内时提前加载，避免滚到底才出现等待。
            rootMargin: '0px 0px 180px 0px',
        });
        observer.observe(sentinel);
        return () => observer.disconnect();
    }, [expanded, extraReplies.fetchNextPage, extraReplies.hasNextPage, extraReplies.isFetchingNextPage]);
    const deleteComment = useDeleteActivityCommentMutation();
    const deleteTopic = useDeleteActivityTopicMutation();
    const deleteReply = useDeleteActivityReplyMutation();
    const updateComment = useUpdateActivityCommentMutation();
    const updateReply = useUpdateActivityReplyMutation();
    const updateTopic = useUpdateActivityTopicMutation();
    const actor = item.author ?? item.actor;
    const canTaskProgressFeedback = Boolean(!item.deletedAt && currentUser?.userId && (
        (item.taskProgress && item.objectType === 'task' && taskAssigneeUserId === currentUser.userId)
        || (item.bugProgress && item.objectType === 'bug' && bugAssigneeUserIds?.includes(currentUser.userId))
    ));
    const isProjectProgress = isProjectProgressTimelineItem(item);
    const rootPermissions = useMemo(() => (
        isProjectProgress && canManageProjectProgress !== undefined
            ? resolveProjectProgressItemPermissions(item.permissions, canManageProjectProgress, item.deletedAt)
            : item.permissions
    ), [canManageProjectProgress, isProjectProgress, item.deletedAt, item.permissions]);
    const previewReplies = item.replyPreview ?? [];
    const replies = useMemo(() => {
        const merged = expanded
            ? mergeActivityThreadReplies(
                previewReplies,
                extraReplies.data?.pages.flatMap((page) => page.replies ?? []) ?? [],
                focusReplyCache,
            )
            : previewReplies;
        return excludeUnlistedAbeeReplies(merged, listedAbeeReplyIds);
    }, [expanded, extraReplies.data?.pages, focusReplyCache, listedAbeeReplyIds, previewReplies]);
    const prevReplyCountRef = useRef(item.replyCount ?? 0);
    const prevStreamingCountRef = useRef(streamingAbeeReplies.length);
    const prevExpandedRef = useRef(expanded);
    useEffect(() => {
        const justExpanded = expanded && !prevExpandedRef.current;
        prevExpandedRef.current = expanded;
        const replyCount = item.replyCount ?? 0;
        const streamingCount = streamingAbeeReplies.length;
        const shouldRefetch = shouldRefetchExpandedThreadReplies({
            expanded,
            justExpanded,
            replyCount,
            displayedReplyCount: replies.length,
            prevReplyCount: prevReplyCountRef.current,
            streamingReplyCount: streamingCount,
            prevStreamingReplyCount: prevStreamingCountRef.current,
        });
        prevReplyCountRef.current = replyCount;
        prevStreamingCountRef.current = streamingCount;
        if (shouldRefetch && !extraReplies.isFetching && !extraReplies.isRefetching) {
            void extraReplies.refetch();
        }
    }, [
        expanded,
        extraReplies.isFetching,
        extraReplies.isRefetching,
        extraReplies.refetch,
        item.replyCount,
        replies.length,
        streamingAbeeReplies.length,
    ]);
    const canReplyToRoot = item.permissions?.canReply === true && !item.deletedAt;
    const canReplyToTarget = replyToTarget?.permissions?.canReply === true;
    const showReplyComposer = composerOpen && (replyToTarget ? canReplyToTarget : canReplyToRoot);
    const replyComposerDisabled = replySubmitting || Boolean(editTarget);
    const remaining = Math.max((item.replyCount ?? 0) - replies.length, 0);
    const canExpand = remaining > 0 || Boolean(extraReplies.hasNextPage);
    const queueScrollToSubmittedReply = useCallback((replyId: string | undefined) => {
        const id = replyId?.trim() ?? '';
        if (!id || !shouldScrollThreadAfterReplySubmit(item.replyCount ?? 0)) return;
        if (canExpand && !expanded) {
            setExpanded(true);
        }
        setPendingScrollReplyId(id);
    }, [canExpand, expanded, item.replyCount]);
    useLayoutEffect(() => {
        if (!pendingScrollReplyId) return;

        const loading = extraReplies.isFetching || extraReplies.isLoading || extraReplies.isRefetching;
        if (loading) return;

        const scrollOptions = { block: 'center' as const, behavior: 'auto' as const, highlight: false };
        const tryScroll = () => scrollToActivityItem(pendingScrollReplyId, scrollOptions);
        const inDom = Boolean(document.getElementById(activityItemDomId(pendingScrollReplyId)));
        const inReplies = replies.some((reply) => reply.id === pendingScrollReplyId);
        if (!inDom && !inReplies) return;

        if (tryScroll()) {
            setPendingScrollReplyId(null);
            return;
        }

        const frameId = window.requestAnimationFrame(tryScroll);
        const timeoutId = window.setTimeout(() => {
            if (tryScroll()) {
                setPendingScrollReplyId(null);
            }
        }, 360);
        return () => {
            window.cancelAnimationFrame(frameId);
            window.clearTimeout(timeoutId);
        };
    }, [
        pendingScrollReplyId,
        expanded,
        extraReplies.isFetching,
        extraReplies.isLoading,
        extraReplies.isRefetching,
        replies,
    ]);
    const deleting = deleteComment.isPending || deleteTopic.isPending || deleteReply.isPending;
    const editing = updateComment.isPending || updateReply.isPending;
    const threadKindLabel = item.itemType === 'topic' ? '话题' : '评论';
    const getComposerRoot = useCallback(() => (
        composerRootRef.current ?? document.getElementById(`activity-thread-reply-${item.id}`)
    ), [item.id]);

    useEffect(() => {
        if (!highlightedReplyId) return;
        if (!expanded) {
            setExpanded(true);
            return;
        }
        if (extraReplies.isFetchingNextPage || extraReplies.isLoading) return;
        if (replies.some((reply) => reply.id === highlightedReplyId)) {
            const scrollToReply = () => {
                scrollToActivityItem(highlightedReplyId);
            };
            const frameId = window.requestAnimationFrame(scrollToReply);
            const timeoutId = window.setTimeout(scrollToReply, 360);
            return () => {
                window.cancelAnimationFrame(frameId);
                window.clearTimeout(timeoutId);
            };
        }
        if (extraReplies.hasNextPage) void extraReplies.fetchNextPage();
    }, [expanded, extraReplies.fetchNextPage, extraReplies.hasNextPage, extraReplies.isFetchingNextPage, extraReplies.isLoading, highlightedReplyId, replies]);
    const focusThreadComposer = useCallback((options: { scroll?: boolean } = {}) => {
        requestAnimationFrame(() => {
            const composerRoot = getComposerRoot();
            if (!composerRoot) return;
            if (options.scroll && typeof composerRoot.scrollIntoView === 'function') {
                composerRoot.scrollIntoView({ block: 'center', behavior: 'smooth' });
            }
            composerRoot.querySelector<HTMLElement>('[contenteditable="true"]')?.focus({ preventScroll: options.scroll });
        });
    }, [getComposerRoot]);

    const focusInlineEditor = useCallback((entryId: string, options: { scroll?: boolean } = {}) => {
        requestAnimationFrame(() => {
            const composerRoot = document.getElementById(`activity-inline-edit-${entryId}`);
            if (!composerRoot) return;
            if (options.scroll && typeof composerRoot.scrollIntoView === 'function') {
                composerRoot.scrollIntoView({ block: 'center', behavior: 'smooth' });
            }
            composerRoot.querySelector<HTMLElement>('[contenteditable="true"]')?.focus({ preventScroll: options.scroll });
        });
    }, []);

    useEffect(() => {
        if (!revealComposerAfterRenderRef.current) return;
        const timeoutId = window.setTimeout(() => {
            if (!revealComposerAfterRenderRef.current) return;
            revealComposerAfterRenderRef.current = false;
            if (editTarget) {
                focusInlineEditor(editTarget.id, { scroll: true });
                return;
            }
            if (showReplyComposer) {
                focusThreadComposer({ scroll: true });
            }
        }, 0);
        return () => window.clearTimeout(timeoutId);
    }, [composerRevealNonce, editTarget, focusInlineEditor, focusThreadComposer, showReplyComposer]);

    useEffect(() => {
        focusHandledRef.current = false;
        setFocusReplyCache([]);
    }, [focusItemId, item.id]);

    useEffect(() => {
        const targetId = focusItemId?.trim() || '';
        if (!targetId || focusHandledRef.current) {
            return;
        }
        const revealFocusedItem = () => {
            if (scrollToActivityItem(targetId)) {
                focusHandledRef.current = true;
                onFocusResolved?.();
            }
        };
        if (targetId === item.id) {
            window.requestAnimationFrame(revealFocusedItem);
            return;
        }
        setExpanded(true);
        if (replies.some((reply) => reply.id === targetId)) {
            window.requestAnimationFrame(revealFocusedItem);
            return;
        }
        if (parentItemType !== 'comment' && parentItemType !== 'topic') {
            return;
        }
        void fetchAllActivityReplies(parentItemType, item.id).then((loadedReplies) => {
            if (!loadedReplies.some((reply) => reply.id === targetId)) {
                return;
            }
            setFocusReplyCache(loadedReplies);
            window.requestAnimationFrame(revealFocusedItem);
        });
    }, [focusItemId, item.id, onFocusResolved, parentItemType, replies]);


    const closeReplyComposer = () => {
        setComposerOpen(false);
        requestAnimationFrame(() => replyTriggerRef.current?.focus({ preventScroll: true }));
    };

    const focusComposer = (target?: ThreadEntry) => {
        replyTriggerRef.current = document.activeElement instanceof HTMLElement ? document.activeElement : null;
        if (target && abeeBusy && isAbeeActor(target.author)) return;
        setEditTarget(null);
        const recipient = target ?? rootThreadEntry;
        setReplyToTarget(recipient);
        setReplyDraftTargets((current) => current.some((entry) => entry.id === recipient.id) ? current : [...current, recipient]);
        setComposerOpen(true);
        revealComposerAfterRenderRef.current = true;
        setComposerFocused(true);
        setComposerRevealNonce((nonce) => nonce + 1);
    };

    const openEditor = (entry: ThreadEntry) => {
        if (entry.kind === 'topic' && !isProjectProgress) return;
        setComposerOpen(false);
        setEditTarget(entry);
        if (entry.kind === 'topic' && isProjectProgress) {
            setEditRiskType(typeof item.detail?.riskType === 'string' && item.detail.riskType.trim()
                ? item.detail.riskType.trim()
                : 'normal');
        } else {
            setEditRiskType(undefined);
        }
        revealComposerAfterRenderRef.current = true;
        setComposerRevealNonce((nonce) => nonce + 1);
        setComposerFocused(true);
    };

    const submitEdit = async (payload: ActivityComposerSubmission) => {
        if (!editTarget || !payload.canSubmit) return;
        const abeeMentioned = isAbeeMentioned(payload.mentionedUserIds);
        if (abeeBusy && abeeMentioned) {
            showNotification({ type: 'warning', message: 'Abee 思考中，请稍后再 @Abee' });
            return;
        }
        const mentionedUserIds = withoutAbeeMentionIds(payload.mentionedUserIds);
        const content = abeeMentioned ? buildActivityAbeePersistContent(payload.content) : payload.content;
        const savedEntryKind = editTarget.kind === 'reply' ? 'reply' as const : 'comment' as const;
        const savedEntryId = editTarget.id;
        try {
            const attachments = await ensureActivityAttachmentsAreDraft(payload.attachments ?? [], {
                objectType: item.objectType,
                objectId: item.objectId,
            });
            if (editTarget.kind === 'comment') {
                await updateComment.mutateAsync({
                    id: editTarget.id,
                    objectType: item.objectType,
                    objectId: item.objectId,
                    content,
                    contentFormat: payload.contentFormat,
                    mentionedUserIds,
                    attachments,
                    retainedAttachmentIds: payload.retainedAttachmentIds,
                });
            } else if (editTarget.kind === 'topic') {
                await updateTopic.mutateAsync({
                    id: editTarget.id,
                    objectType: item.objectType,
                    objectId: item.objectId,
                    content,
                    contentFormat: payload.contentFormat,
                    mentionedUserIds,
                    ...(isProjectProgress ? { riskType: editRiskType } : {}),
                });
            } else {
                await updateReply.mutateAsync({
                    id: editTarget.id,
                    objectType: item.objectType,
                    objectId: item.objectId,
                    parentItemType,
                    parentItemId: item.id,
                    content,
                    contentFormat: payload.contentFormat,
                    mentionedUserIds,
                    attachments,
                    retainedAttachmentIds: payload.retainedAttachmentIds,
                });
            }
            showNotification({ type: 'success', message: '已保存' });
            setEditTarget(null);
            setEditRiskType(undefined);
        } catch (error) {
            showNotification({ type: 'error', message: error instanceof Error ? error.message : '保存失败' });
            throw error;
        }
        // @Abee 在保存成功之后触发；失败由 sendAbeeViaLimen 自行 toast，不要再冒泡成「保存失败」。
        if (abeeMentioned && onInvokeAbeeAfterEdit) {
            await onInvokeAbeeAfterEdit(payload, { entryKind: savedEntryKind, entryId: savedEntryId });
        }
    };

    const confirmDelete = async () => {
        const target = deleteTarget;
        if (!target) return;
        try {
            if (target.kind === 'topic') {
                await deleteTopic.mutateAsync({ id: target.id, objectType: item.objectType, objectId: item.objectId });
            } else if (target.kind === 'comment') {
                await deleteComment.mutateAsync({ id: target.id, objectType: item.objectType, objectId: item.objectId });
            } else if (target.kind === 'reply') {
                await deleteReply.mutateAsync({
                    id: target.id,
                    objectType: item.objectType,
                    objectId: item.objectId,
                    parentItemType: target.parentItemType,
                    parentItemId: target.parentItemId,
                });
            }
            setDeleteTarget(null);
            showNotification({ type: 'success', message: '已删除' });
        } catch (error) {
            showNotification({ type: 'error', message: error instanceof Error ? error.message : '删除失败' });
        }
    };

    const handleExpand = () => {
        if (!expanded) {
            setExpanded(true);
            return;
        }
        if (extraReplies.hasNextPage) {
            void extraReplies.fetchNextPage();
            return;
        }
        if (remaining > 0) void extraReplies.refetch();
    };

    const handleCollapse = () => {
        setExpanded(false);
        setComposerOpen(false);
    };

    const buildInlineEditConfig = (entry: ThreadEntry): InlineEditConfig | undefined => {
        if (!editTarget || editTarget.id !== entry.id) return undefined;
        const editingProjectProgress = editTarget.kind === 'topic' && isProjectProgress;
        return {
            autoFocus: composerFocused,
            currentUser,
            disabled: replySubmitting,
            submitting: replySubmitting || editing,
            fetchMentions,
            abeeMentionDisabled: abeeBusy,
            objectType: item.objectType as ActivityObjectType,
            objectId: item.objectId,
            value: editTarget.content?.raw ?? '',
            existingAttachments: editTarget.attachments,
            placeholder: `编辑${editTarget.kind === 'reply' ? '回复' : editTarget.kind === 'topic' ? '项目进展' : '评论'}`,
            editorLeading: editingProjectProgress ? (
                <ProjectProgressHealthSelector value={editRiskType} onChange={setEditRiskType} />
            ) : undefined,
            editorGapClassName: editingProjectProgress ? '!gap-1' : undefined,
            onCancel: () => {
                setEditTarget(null);
                setEditRiskType(undefined);
            },
            onSubmit: submitEdit,
            rootId: `activity-inline-edit-${editTarget.id}`,
        };
    };

    const rootThreadEntry: ThreadEntry = {
        kind: item.itemType === 'topic' ? 'topic' : 'comment',
        id: item.id,
        author: actor ? { id: actor.id, name: actor.name, avatarUrl: actor.avatarUrl } : undefined,
        createdAt: item.occurredAt || item.createdAt,
        content: (item.bugProgress || item.taskProgress) ? undefined : item.content,
        mentionedUsers: item.mentionedUsers,
        permissions: rootPermissions,
        title: item.title,
        attachments: item.attachments,
        deletedAt: item.deletedAt,
        edited: item.edited,
        collabSync: item.collabSync,
    };
    const progress = item.bugProgress ?? item.taskProgress;
    const structuredProgress = Boolean(progress && !item.deletedAt);
    const progressTone = progress ? taskProgressTone(progress.urgency) : undefined;
    const highlightStyle: CSSProperties | undefined = highlighted && structuredProgress && progressTone ? {
        backgroundColor: progressTone.commentBackground,
        borderColor: progressTone.commentBorder,
    } : highlighted ? {
        backgroundColor: 'color-mix(in srgb, var(--color-link-default, var(--app-accent, #0068ff)) 4%, transparent)',
        borderColor: 'color-mix(in srgb, var(--color-link-default, var(--app-accent, #0068ff)) 20%, transparent)',
    } : undefined;

    return (
        <article
            ref={articleRef}
            className="activity-timeline__item activity-timeline__item--comment"
            data-node-id="1211:121383"
            id={activityItemDomId(item.id)}
            style={highlightStyle}
        >
            <ActivityTimelineMarker item={item} />
            <ThreadPost
                entry={rootThreadEntry}
                collabTargets={currentUser?.userId && rootThreadEntry.author?.id === currentUser.userId ? collabTargets : undefined}
                onCollabSynced={onCollabSynced}
                canRetryAcrossBinding={item.objectType !== 'feedback'}
                elementId={`activity-thread-post-${item.id}`}
                projectProgress={isProjectProgress}
                progressHeader={structuredProgress}
                contentStyle={highlightStyle}
                bodyContent={structuredProgress ? (
                    <TaskProgressCommentBody
                        item={item}
                        handlerName={progressHandlerName || (item.taskProgress?.nextHandlerUserId === currentUser?.userId ? currentUser?.name : undefined)}
                        evidenceUnavailable={progressEvidenceUnavailable}
                        feedback={canTaskProgressFeedback ? <TaskProgressFeedback key={`${item.id}:${currentUser?.userId}`} item={item} /> : undefined}
                    />
                ) : undefined}
                abeeReplyDisabled={abeeBusy}
                indented={false}
                inlineEdit={buildInlineEditConfig(rootThreadEntry)}
                allowTopicActions={isProjectProgress}
                showMoreMenu={item.itemType === 'comment' || isProjectProgress}
                title={isProjectProgress ? undefined : item.title}
                headerSuffix={isProjectProgress && editTarget?.id !== item.id
                    ? <ProjectProgressHealthStatus riskType={item.detail?.riskType} />
                    : undefined}
                onDelete={setDeleteTarget}
                onEdit={openEditor}
                onReply={focusComposer}
                footerLeading={(item.replyCount ?? 0) > 0 || replies.length > 0 || canExpand ? (
                    <Button
                        type="text" size="xxs" className="activity-thread__action activity-thread__toggle"
                        aria-label={expanded ? '收起回复' : `展开 ${Math.max(item.replyCount ?? 0, replies.length)} 条回复`}
                        aria-expanded={expanded} aria-controls={`activity-thread-replies-${item.id}`}
                        data-activity-thread-expand-toggle="true"
                        disabled={!expanded && extraReplies.isFetchingNextPage}
                        onClick={expanded ? handleCollapse : handleExpand}
                    >
                        <span className="activity-thread__action-label">
                            <ActivityTimelineIcon name="chevron" />
                            <span>{Math.max(item.replyCount ?? 0, replies.length)} 条回复</span>
                            <span className="activity-thread__fold-label">{expanded ? '收起' : '展开'}</span>
                        </span>
                    </Button>
                ) : null}
            >
                <div className="activity-thread__replies" id={`activity-thread-replies-${item.id}`} hidden={(!expanded && !streamingAbeeReplies.length) || (!replies.length && !streamingAbeeReplies.length && !extraReplies.hasNextPage)}>
                {replies.map((reply) => (
                    <ThreadPost
                        entry={{
                            kind: 'reply',
                            id: reply.id,
                            parentItemId: reply.parentItemId,
                            parentItemType: reply.parentItemType,
                            author: { id: reply.author.id, name: reply.author.name, avatarUrl: reply.author.avatarUrl },
                            createdAt: reply.createdAt,
                            content: reply.content,
                            mentionedUsers: reply.mentionedUsers,
                            permissions: reply.permissions,
                            deletedAt: reply.deletedAt,
                            replyTo: reply.replyTo,
                            attachments: reply.attachments,
                            edited: reply.edited,
                        }}
                        indented
                        replyRecipientName={actor?.name}
                        inlineEdit={buildInlineEditConfig({
                            kind: 'reply',
                            id: reply.id,
                            parentItemId: reply.parentItemId,
                            parentItemType: reply.parentItemType,
                            author: { id: reply.author.id, name: reply.author.name, avatarUrl: reply.author.avatarUrl },
                            createdAt: reply.createdAt,
                            content: reply.content,
                            mentionedUsers: reply.mentionedUsers,
                            permissions: reply.permissions,
                            deletedAt: reply.deletedAt,
                            replyTo: reply.replyTo,
                            attachments: reply.attachments,
                            edited: reply.edited,
                        })}
                        elementId={activityItemDomId(reply.id)}
                        highlighted={reply.id === highlightedReplyId}
                        targeted={showReplyComposer && replyToTarget?.id === reply.id}
                        key={reply.id}
                        onDelete={setDeleteTarget}
                        onEdit={openEditor}
                        onReply={focusComposer}
                        abeeReplyDisabled={abeeBusy}
                    />
                ))}
                {streamingAbeeReplies.length ? (
                    <div className="flex flex-col gap-3" data-abee-replies="thread">
                        {streamingAbeeReplies.map((reply) => (
                            <ActivityAbeeLimenReply
                                key={reply.id}
                                reply={reply}
                                onContinue={onContinueAbee}
                            />
                        ))}
                    </div>
                ) : null}
                {expanded && extraReplies.hasNextPage ? (
                    <div ref={loadMoreRepliesSentinelRef} aria-label="加载更多回复" className="flex h-8 items-center justify-center">
                        {extraReplies.isFetchingNextPage ? <InlineLoading /> : null}
                    </div>
                ) : null}
                </div>
                {replyDraftTargets.map((draftTarget) => {
                    const currentReply = replies.find((reply) => reply.id === draftTarget.id);
                    const recipient = draftTarget.id === item.id ? rootThreadEntry : currentReply ? {
                        ...draftTarget, author: currentReply.author, content: currentReply.content,
                        permissions: currentReply.permissions, deletedAt: currentReply.deletedAt,
                    } : draftTarget;
                    const allowed = recipient.kind === 'reply'
                        ? recipient.permissions?.canReply === true
                        : canReplyToRoot;
                    const active = showReplyComposer && replyToTarget?.id === recipient.id && allowed;
                    return (
                        <div
                            key={recipient.id}
                            id={active ? `activity-thread-reply-${item.id}` : undefined}
                            ref={active ? composerRootRef : undefined}
                            className="activity-thread__composer"
                            data-reply-composer={recipient.id}
                            hidden={!active}
                            onKeyDownCapture={(event) => {
                                if (event.key !== 'Escape' || event.defaultPrevented) return;
                                // Portal menus (including the send-mode menu) own their Escape key.
                                if (!event.currentTarget.contains(event.target as Node)) return;
                                // Let the editor dismiss its own suggestion/menu first. Otherwise its
                                // Escape keymap consumes the event before the thread can collapse.
                                const editorMenuOpen = [...document.querySelectorAll('.dm-mention-suggestion, .activity-slash-menu, .dm-slash-command-menu, .dm-block-context-menu')]
                                    .some((menu) => menu.getClientRects().length > 0);
                                if (editorMenuOpen) return;
                                event.stopPropagation();
                                if (event.nativeEvent.isComposing) return;
                                event.preventDefault();
                                closeReplyComposer();
                            }}
                        >
                            <div className="activity-thread__reply-context">
                                <ActivityTimelineIcon name="reply" />
                                <div className="activity-thread__reply-context-copy">
                                    <div className="activity-thread__reply-target" title={`正在回复 ${recipient.author?.name ?? '用户'}`}>正在回复 {recipient.author?.name ?? '用户'}</div>
                                    <div className="activity-thread__excerpt" title={replyExcerpt(recipient)}>{replyExcerpt(recipient)}</div>
                                </div>
                                <Button type="text" size="xxs" className="activity-thread__action activity-thread__close" aria-label="收起回复输入框" disabled={replySubmitting} onClick={closeReplyComposer}><ActivityTimelineIcon name="close" /></Button>
                            </div>
                            <ActivityComposer
                                abeeMentionDisabled={abeeBusy}
                                compact
                                className="activity-composer--timeline-reply"
                                currentUser={currentUser}
                                disabled={replyComposerDisabled || !active || (abeeBusy && isAbeeActor(recipient.author))}
                                fetchMentions={fetchMentions}
                                objectId={item.objectId}
                                objectType={item.objectType as ActivityObjectType}
                                submitting={replySubmitting}
                                onSubmit={async (payload) => {
                                    if (!allowed || (abeeBusy && isAbeeActor(recipient.author))) return;
                                    const replyId = await onSubmitReply({
                                        ...payload,
                                        mentionedUserIds: withImpliedAbeeMention(payload.mentionedUserIds, recipient.author),
                                    }, { itemType: recipient.kind, id: recipient.id });
                                    setExpanded(true);
                                    queueScrollToSubmittedReply(replyId);
                                }}
                            />
                        </div>
                    );
                })}
            </ThreadPost>
            <DangerConfirmDialog
                cancelText="取消"
                confirmText="删除"
                dataNodeId="304:12861"
                description={deleteTarget ? (deleteTarget.kind === 'topic' ? `确认删除${deleteTarget.author?.name || '该内容'}的${threadKindLabel}？` : '确定删除这条评论吗？') : ''}
                loading={deleting}
                open={Boolean(deleteTarget)}
                zIndex={1200}
                title={deleteTarget?.kind === 'reply' ? '删除回复' : `删除${threadKindLabel}`}
                onConfirm={() => void confirmDelete()}
                onOpenChange={(open) => {
                    if (!open) setDeleteTarget(null);
                }}
            />
        </article>
    );
}
function formatActivityAttachmentSize(sizeBytes?: number) {
    if (!sizeBytes || sizeBytes <= 0) return '';
    if (sizeBytes < 1024) return `${sizeBytes}B`;
    const units = ['KB', 'MB', 'GB'];
    let value = sizeBytes / 1024;
    for (const unit of units) {
        if (value < 1024 || unit === units[units.length - 1]) {
            return `${value.toFixed(2).replace(/\.?0+$/, '')}${unit}`;
        }
        value /= 1024;
    }
    return '';
}

type ActivityTimelineAttachment = NonNullable<ActivityTimelineItem['attachments']>[number];

function triggerActivityAttachmentDownload(url: string, fileName: string) {
    const anchor = document.createElement('a');
    anchor.href = url;
    anchor.download = fileName;
    anchor.style.display = 'none';
    anchor.rel = 'noopener noreferrer';
    document.body.appendChild(anchor);
    anchor.click();
    anchor.remove();
}

async function downloadActivityAttachment(attachment: ActivityTimelineAttachment) {
    const { url } = await fetchActivityAttachmentDownloadURL(attachment.id);
    const downloadURL = url.trim();
    if (!downloadURL) {
        throw new Error('未获取到附件下载地址');
    }
    triggerActivityAttachmentDownload(downloadURL, attachment.fileName);
}

/**
 * 附件预览走文档预览弹窗。
 *
 * 内容一律走同源的 /api/activity/attachments/:id/content 取，
 * 直连签名 CDN 会被 CORS 挡掉（实测报 Failed to fetch）：
 *   图片/视频 → 转成 blob: 地址交给弹窗渲染；
 *   文本类   → 读成字符串；
 *   其余格式 → 弹窗自己显示「暂不支持预览该格式」。
 */
async function loadAttachmentPreviewBody(attachment: ActivityTimelineAttachment) {
    const file = await fetchActivityAttachmentContentAsFile(
        attachment.id,
        attachment.fileName,
        attachment.contentType,
    );
    const kind = getArtifactPreviewKind(attachment.fileName, { mimeType: attachment.contentType });
    if (kind === 'image' || kind === 'video') return URL.createObjectURL(file);
    if (kind === 'unsupported') return '';
    return file.text();
}

function ThreadAttachments({ attachments }: { attachments?: ActivityTimelineItem['attachments'] }) {
    const [downloadingAttachmentIds, setDownloadingAttachmentIds] = useState<Set<string>>(() => new Set());
    const [attachmentPreview, setAttachmentPreview] = useState<{
        previewKey: string;
        fileName: string;
        body: string;
        mimeType?: string;
        loading?: boolean;
    } | null>(null);

    const handleAttachmentPreview = async (attachment: ActivityTimelineAttachment) => {
        const previewKey = attachment.id;
        setAttachmentPreview({ previewKey, fileName: attachment.fileName, body: '', loading: true });
        try {
            const body = await loadAttachmentPreviewBody(attachment);
            setAttachmentPreview((current) => (
                current?.previewKey === previewKey
                    ? { ...current, body, mimeType: attachment.contentType, loading: false }
                    : current
            ));
        } catch (error) {
            setAttachmentPreview(null);
            showNotification({
                type: 'error',
                message: error instanceof Error ? error.message : '附件预览失败',
            });
        }
    };

    if (!attachments?.length) return null;

    const handleAttachmentDownload = async (attachment: ActivityTimelineAttachment) => {
        if (downloadingAttachmentIds.has(attachment.id)) return;

        setDownloadingAttachmentIds((prev) => {
            const next = new Set(prev);
            next.add(attachment.id);
            return next;
        });

        try {
            await downloadActivityAttachment(attachment);
        } catch (error) {
            showNotification({
                type: 'error',
                message: error instanceof Error ? error.message : '附件下载失败',
            });
        } finally {
            setDownloadingAttachmentIds((prev) => {
                const next = new Set(prev);
                next.delete(attachment.id);
                return next;
            });
        }
    };

    return (
        <div aria-label="动态附件" className="activity-thread__attachment-list">
            {attachments.map((attachment) => {
                const sizeLabel = formatActivityAttachmentSize(attachment.fileSize);
                const downloading = downloadingAttachmentIds.has(attachment.id);
                return (
                    <div
                        className="activity-thread__attachment"
                        key={attachment.id}
                    >
                        <button
                            aria-label={`预览附件 ${attachment.fileName}`}
                            className="flex min-w-0 flex-1 cursor-pointer items-center gap-1 border-0 bg-transparent p-0 text-left"
                            title={attachment.fileName}
                            type="button"
                            onClick={() => void handleAttachmentPreview(attachment)}
                        >
                            <ActivityTimelineIcon name="file" />
                            <span className="activity-thread__attachment-name">
                                {attachment.fileName}
                            </span>
                        </button>
                        {sizeLabel ? (
                            <span className="activity-thread__attachment-size">
                                {sizeLabel}
                            </span>
                        ) : null}
                        <span className="flex shrink-0 items-center gap-2">
                            <button
                                aria-label={`下载附件 ${attachment.fileName}`}
                                className="activity-thread__attachment-download"
                                disabled={downloading}
                                type="button"
                                onClick={() => void handleAttachmentDownload(attachment)}
                            >
                                <ActivityDownloadIcon className="activity-timeline__icon" />
                            </button>
                        </span>
                    </div>
                );
            })}
            {attachmentPreview ? (
                <ArtifactPreviewModal
                    open
                    body={attachmentPreview.body}
                    fileName={attachmentPreview.fileName}
                    loading={attachmentPreview.loading}
                    mimeType={attachmentPreview.mimeType}
                    zIndex={ARTIFACT_PREVIEW_MODAL_ABOVE_DRAWER_Z_INDEX}
                    onClose={() => {
                        if (attachmentPreview.body.startsWith('blob:')) URL.revokeObjectURL(attachmentPreview.body);
                        setAttachmentPreview(null);
                    }}
                />
            ) : null}
        </div>
    );
}


function ThreadPost({
    entry,
    canRetryAcrossBinding = false,
    collabTargets,
    onCollabSynced,
    indented,
    progressHeader = false,
    elementId,
    highlighted = false,
    showMoreMenu = true,
    abeeReplyDisabled = false,
    title,
    headerSuffix,
    allowTopicActions = false,
    children,
    bodyContent,
    contentStyle,
    footerLeading,
    projectProgress = false,
    targeted = false,
    replyRecipientName,
    inlineEdit,
    onReply,
    onEdit,
    onDelete,
}: {
    entry: ThreadEntry;
    canRetryAcrossBinding?: boolean;
    collabTargets?: ActivityCollabTargets;
    onCollabSynced?: () => void;
    indented: boolean;
    progressHeader?: boolean;
    elementId?: string;
    highlighted?: boolean;
    showMoreMenu?: boolean;
    abeeReplyDisabled?: boolean;
    title?: string;
    headerSuffix?: ReactNode;
    allowTopicActions?: boolean;
    children?: ReactNode;
    bodyContent?: ReactNode;
    contentStyle?: CSSProperties;
    footerLeading?: ReactNode;
    projectProgress?: boolean;
    targeted?: boolean;
    replyRecipientName?: string;
    inlineEdit?: InlineEditConfig;
    onReply: (entry: ThreadEntry) => void;
    onEdit: (entry: ThreadEntry) => void;
    onDelete: (entry: ThreadEntry) => void;
}) {
    const deleted = Boolean(entry.deletedAt);
    const canReply = entry.permissions?.canReply === true;
    const replyDisabled = abeeReplyDisabled && isAbeeActor(entry.author);
    const canEditTopic = entry.kind === 'topic' && allowTopicActions;
    const canDeleteTopic = entry.kind === 'topic' && allowTopicActions;
    const canEdit = !deleted && (entry.kind !== 'topic' || canEditTopic) && entry.permissions?.canEdit === true;
    const canDelete = !deleted && (entry.kind !== 'topic' || canDeleteTopic) && entry.permissions?.canDelete === true;
    const deletedPlaceholder = entry.kind === 'comment' ? '该评论已删除' : '此消息已删除';
    const [localCollab, setLocalCollab] = useState<{ baseline: ActivityCollabStatus | undefined; status: ActivityCollabStatus }>();
    const [collabSending, setCollabSending] = useState(false);
    const collabInFlight = useRef(false);
    const collab = localCollab && localCollab.baseline === entry.collabSync ? localCollab.status : entry.collabSync;
    const groups = collabTargets?.state === 'bound' ? collabTargets.groups : [];
    const failed = collab?.targets.filter((target) => target.state === 'failed'
        && (canRetryAcrossBinding || groups.some((group) => group.chatId === target.chatId))) ?? [];
    const sending = collabSending || Boolean(collab?.targets.some((target) => target.state === 'pending' || target.state === 'sending'));
    const canSync = !deleted && !isAbeeActor(entry.author) && entry.kind === 'comment' && groups.length > 0
        && (!collab?.targets.length || failed.length > 0);
    const retryGenerations = Object.fromEntries(failed.map((target) => [target.chatId, target.generation]));
    const sync = async () => {
        if (!canSync || sending || collabInFlight.current) return;
        collabInFlight.current = true;
        setCollabSending(true);
        try {
            const status = await syncActivityCollab(entry.id, groups.map((group) => group.chatId), retryGenerations);
            setLocalCollab({ baseline: entry.collabSync, status });
        } catch (error) {
            showNotification({ type: 'warning', message: error instanceof Error ? error.message : '同步失败，请刷新后重试' });
        } finally {
            collabInFlight.current = false;
            setCollabSending(false);
            onCollabSynced?.();
        }
    };
    const syncMenu = !inlineEdit && canSync ? [{
        key: 'collab-sync',
        label: `同步至协作群 · ${groups.map((group) => group.name).join('、')}`,
        disabled: sending,
        onClick: () => void sync(),
    }] : [];
    const manualFailure = collab?.failure === 'manual_failed';
    const retryButton = (failed.length > 0 || collab?.failure) && canSync && !sending ? (
        <Button type="text" size="xxs" onClick={() => void sync()}>重试</Button>
    ) : null;
    const syncStatus = !deleted && (collab?.targets.length || collab?.failure || collabSending) ? (
        <div className="mt-2 text-xs text-[var(--color-text-text-secondary)]" aria-live="polite">
            {collabSending ? <p>同步中…</p> : null}
            {!collabSending && collab?.failure ? (
                <p>
                    {manualFailure ? '同步失败' : collab.failure === 'targets_changed' ? '协作群已变更' : '同步暂不可用'}
                    {manualFailure && retryButton ? <> · {retryButton}</> : null}
                </p>
            ) : null}
            {collab?.targets.length ? (
                <details>
                    <summary>{collab.targets.every((target) => target.state === 'sent') ? '已同步至协作群'
                        : sending ? '同步中…'
                            : collab.targets.some((target) => target.state === 'unknown') ? '同步结果待核对'
                                : '同步失败'}</summary>
                    <ul className="m-0 list-none p-0">
                        {collab.targets.map((target) => (
                            <li key={target.chatId}>{target.name} · {target.state === 'sent'
                                ? target.sentAt ? formatAbsoluteTime(target.sentAt) : '已同步'
                                : target.state === 'failed' ? '同步失败'
                                    : target.state === 'unknown' ? '待核对' : target.state === 'pending' ? '待同步' : '同步中…'}</li>
                        ))}
                    </ul>
                </details>
            ) : null}
            {!manualFailure ? retryButton : null}
        </div>
    ) : null;
    const menu = showMoreMenu ? [
        ...syncMenu,
        ...(canEdit ? [{
            key: 'edit',
            label: '编辑',
            icon: <ActivityTimelineIcon name="edit" />,
            onClick: () => onEdit(entry),
        }] : []),
        ...(canDelete ? [{
            key: 'delete',
            label: '删除',
            icon: <DeleteMenuIcon className="activity-timeline__icon" />,
            onClick: () => onDelete(entry),
        }] : []),
    ] : [];
    const moreMenu = menu.length ? (
        <PopupMenu>
            <PopupMenu.Trigger>
                <button
                    aria-label="更多操作"
                    className="activity-thread__more"
                    type="button"
                >
                    <MoreIcon className="activity-timeline__icon" />
                </button>
            </PopupMenu.Trigger>
            <PopupMenu.Content
                align="end"
                classNames={{
                    content: `z-[1500] ${syncMenu.length ? 'w-max min-w-24 max-w-64' : 'w-24 min-w-24'} rounded-[8px] border border-solid border-[var(--color-line-divider-strong,#f2f3f4)] bg-[var(--color-layer-1,#fff)] p-2 shadow-[0_4px_14px_rgba(0,0,0,0.08)]`,
                    icon: 'inline-flex size-[14px] shrink-0 items-center justify-center text-[var(--color-text-text-secondary)]',
                    item: 'flex w-full min-h-[28px] items-center gap-[6px] rounded-[6px] px-2 py-1 text-left text-[12px] font-normal leading-[20px] text-[var(--color-text-text-primary,#070808)] hover:bg-[var(--color-cmpt-input,#f5f6f7)] disabled:cursor-not-allowed disabled:opacity-40 disabled:hover:bg-transparent',
                }}
                menu={menu}
            />
        </PopupMenu>
    ) : null;
    const showReply = canReply && (!deleted || entry.kind === 'reply');
    const absoluteTime = formatAbsoluteTime(entry.createdAt);
    const recipientName = entry.kind === 'reply' ? entry.replyTo?.author?.name ?? replyRecipientName : undefined;

    return (
        <div
            id={elementId ?? activityItemDomId(entry.id)}
            className={`activity-thread__post ${indented ? 'activity-thread__reply' : ''} ${targeted ? 'activity-thread__reply--target' : ''}`}
            style={highlighted ? {
                backgroundColor: 'color-mix(in srgb, var(--color-link-default, var(--app-accent, #0068ff)) 4%, transparent)',
                borderColor: 'color-mix(in srgb, var(--color-link-default, var(--app-accent, #0068ff)) 20%, transparent)',
            } : undefined}
        >
            {deleted ? null : <div className="activity-thread__header" data-task-progress-header={progressHeader || undefined}>
                <div className="activity-thread__identity">
                    <span className="activity-thread__actor">
                        <Avatar autoContrast name={entry.author?.name ?? '用户'} rounded size={16} src={resolveAbeeAwareAvatarUrl(entry.author)} />
                        <span className="activity-thread__actor-name" title={entry.author?.name}>{entry.author?.name ?? '用户'}</span>
                    </span>
                    {recipientName ? (
                        <><span className="activity-thread__verb">回复</span><span className="activity-thread__recipient">{recipientName}</span></>
                    ) : !indented ? <span className="activity-thread__verb">{projectProgress ? '发布了项目进展' : entry.kind === 'topic' ? '发布了话题' : '发表了评论'}</span> : null}
                    {headerSuffix}
                    {entry.edited ? <span className="activity-thread__verb">已编辑</span> : null}
                </div>
                <Tooltip label={absoluteTime} zIndex={1100} withinPortal>
                    <time className="activity-thread__time" dateTime={absoluteTime}>{formatRelativeTime(entry.createdAt)}</time>
                </Tooltip>
            </div>}
            <div className={`activity-thread__content ${!indented && !deleted ? 'activity-thread__card' : ''} ${projectProgress && !deleted ? 'activity-thread__card--progress' : ''} ${inlineEdit ? 'activity-thread__content--editing' : ''} ${deleted ? 'activity-thread__content--deleted' : ''} ${!indented && menu.length ? 'activity-thread__card--has-menu' : ''}`} style={contentStyle}>

                {!indented && moreMenu ? <div className="activity-thread__menu-corner">{moreMenu}</div> : null}
                {title && !deleted ? (
                    <p className="activity-thread__title m-0 text-[12px] font-medium leading-[1.3] text-[var(--color-text-text-primary,#070808)]">{title}</p>
                ) : null}
                {deleted ? (
                    <p className="activity-thread__deleted-label">{deletedPlaceholder}</p>
                ) : inlineEdit ? (
                    <div className="activity-thread__message" id={inlineEdit.rootId}>
                        <ActivityComposer
                            key={`edit-${entry.id}`}
                            abeeMentionDisabled={inlineEdit.abeeMentionDisabled}
                            autoFocus={inlineEdit.autoFocus}
                            compact
                            currentUser={inlineEdit.currentUser}
                            disabled={inlineEdit.disabled}
                            editing
                            editorGapClassName={inlineEdit.editorGapClassName}
                            editorLeading={inlineEdit.editorLeading}
                            existingAttachments={inlineEdit.existingAttachments}
                            fetchMentions={inlineEdit.fetchMentions}
                            objectId={inlineEdit.objectId}
                            objectType={inlineEdit.objectType}
                            placeholder={inlineEdit.placeholder}
                            submitting={inlineEdit.submitting}
                            value={inlineEdit.value}
                            onCancel={inlineEdit.onCancel}
                            onSubmit={inlineEdit.onSubmit}
                        />
                    </div>
                ) : (
                    <div className="activity-thread__message flex flex-col gap-2">
                        <ActivityContent className="activity-thread__body m-0" content={entry.content} mentionedUsers={entry.mentionedUsers} />
                        <ThreadAttachments attachments={entry.attachments} />
                        {bodyContent}
                    </div>
                )}
                {syncStatus}
                {footerLeading || showReply || (indented && menu.length) ? <div className="activity-thread__footer">
                    <div>{footerLeading}</div>
                    <div className="activity-thread__actions">
                        {showReply ? (
                            <Button
                                type="text" size="xxs"
                                className={`activity-thread__action ${indented ? 'activity-thread__reply-action' : ''}`}
                                aria-label={indented ? `回复${entry.author?.name ?? '用户'}` : '回复评论'}
                                disabled={replyDisabled}
                                onClick={() => onReply(entry)}
                            ><span className="activity-thread__action-label"><ActivityTimelineIcon name="reply" />回复</span></Button>
                        ) : null}
                        {indented ? moreMenu : null}
                    </div>
                </div> : null}
                {children}
            </div>
        </div>
    );
}
