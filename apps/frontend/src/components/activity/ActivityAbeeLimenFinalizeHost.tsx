import { useEffect, type Dispatch, type MutableRefObject, type SetStateAction } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { showNotification } from '@gate/gate-ui';
import {
    fetchAllActivityReplies,
    type ActivityObjectType,
    type ActivityReplyParentItemType,
} from '@/api/activityApi';
import { useOptionalSharedLimenThreadStreamLive } from '@/views/codrive-agent/LimenThreadStreamContext';
import {
    armAbeeAwaitingIdleTimer,
    clearAbeeAwaitingIdleTimer,
} from './activityAbeeAwaitingIdle';
import {
    resolveActivityAbeeBaselineAdvance,
    resolveActivityAbeeBaselineAfterSettledShrink,
    resolveActivityAbeeLimenTurn,
    isActivityAbeeTurnStillOpen,
    shouldDeferActivityAbeeFinalize,
    shouldPersistActivityAbeeReply,
} from './activityAbeeLimenStream';
import { buildAbeePersistContentWithEntityLinks } from './activityAbeeEntityLinks';
import { findMatchingAbeeReplyId, snapshotActivityThreadReplyIds, waitForPersistedAbeeReplyVisible } from './activityAbeePersistSync';
import { clearActivityAbeeResume } from './activityAbeeResume';
import type { ActivityAbeeStreamReply } from './ActivityAbeeLimenReply';

export type ActivityAbeePendingLimen = {
    replyId: string;
    baselineMessageCount: number;
    sawLoading: boolean;
    phase: 'running' | 'awaiting_user' | 'persisting';
    persist: {
        kind: 'reply';
        parentItemType: ActivityReplyParentItemType;
        itemId: string;
        threadItemId: string;
        skipCreate?: boolean;
    };
    idleTimeoutId?: ReturnType<typeof setTimeout>;
};

type CreateAbeeReply = {
    mutateAsync: (input: {
        parentItemType: ActivityReplyParentItemType;
        itemId: string;
        objectType: ActivityObjectType;
        objectId: string;
        content: string;
        contentFormat: 'markdown';
        mentionedUserIds: string[];
        userType: 'abee';
    }) => Promise<{ reply?: { id?: string } | null }>;
};

export type ActivityAbeeLimenFinalizeHostProps = {
    pendingRef: MutableRefObject<ActivityAbeePendingLimen | null>;
    setAbeeReplies: Dispatch<SetStateAction<ActivityAbeeStreamReply[]>>;
    setAbeeRevealGate: Dispatch<SetStateAction<{ threadItemId: string; listedReplyIds: string[] } | null>>;
    objectType: ActivityObjectType;
    objectId: string;
    selectedSpaceId: string;
    createReply: CreateAbeeReply;
    syncActivityAbeeResumeSnapshot: () => void;
    dismissAbeeReplyDueToIdle: (replyId: string) => void;
};

/**
 * 单独订阅 limen live：逐 token 只重渲染本宿主（return null），
 * 不牵动动态区 Panel / Composer，避免 Abee 思考中打字卡顿。
 */
export function ActivityAbeeLimenFinalizeHost({
    pendingRef,
    setAbeeReplies,
    setAbeeRevealGate,
    objectType,
    objectId,
    selectedSpaceId,
    createReply,
    syncActivityAbeeResumeSnapshot,
    dismissAbeeReplyDueToIdle,
}: ActivityAbeeLimenFinalizeHostProps) {
    const limenLive = useOptionalSharedLimenThreadStreamLive();
    const queryClient = useQueryClient();

    useEffect(() => {
        const pending = pendingRef.current;
        if (!pending || !limenLive || pending.phase === 'persisting') return;

        if (limenLive.isLoading) {
            if (!pending.sawLoading) {
                const anchoredBaseline = resolveActivityAbeeBaselineAdvance(
                    pending.baselineMessageCount,
                    limenLive.messages,
                );
                if (anchoredBaseline != null && anchoredBaseline !== pending.baselineMessageCount) {
                    pending.baselineMessageCount = anchoredBaseline;
                    syncActivityAbeeResumeSnapshot();
                    setAbeeReplies((prev) => prev.map((item) => (
                        item.id === pending.replyId
                            ? { ...item, baselineMessageCount: anchoredBaseline }
                            : item
                    )));
                }
            }
            pending.sawLoading = true;
            if (pending.phase === 'awaiting_user') {
                clearAbeeAwaitingIdleTimer(pending);
                pending.phase = 'running';
                syncActivityAbeeResumeSnapshot();
            } else {
                pending.phase = 'running';
            }
        } else {
            const shrinkBaseline = resolveActivityAbeeBaselineAfterSettledShrink(
                pending.baselineMessageCount,
                limenLive.messages,
                { isLoading: limenLive.isLoading, sawLoading: pending.sawLoading },
            );
            if (shrinkBaseline != null && shrinkBaseline !== pending.baselineMessageCount) {
                pending.baselineMessageCount = shrinkBaseline;
                syncActivityAbeeResumeSnapshot();
                setAbeeReplies((prev) => prev.map((item) => (
                    item.id === pending.replyId
                        ? { ...item, baselineMessageCount: shrinkBaseline }
                        : item
                )));
            }
        }

        const resolution = resolveActivityAbeeLimenTurn(
            limenLive.messages,
            pending.baselineMessageCount,
            limenLive.isLoading,
        );

        // 流式正文由卡片直接读 limen 快照。每个 token 写 abeeReplies 会重绘整棵动态区。
        if (resolution.kind === 'awaiting_user') {
            setAbeeReplies((prev) => prev.map((item) => (
                item.id === pending.replyId
                    ? {
                        ...item,
                        content: resolution.assistantText,
                        status: 'awaiting_user',
                    }
                    : item
            )));
        }

        const turnStillOpen = isActivityAbeeTurnStillOpen(
            limenLive.messages,
            pending.baselineMessageCount,
        );
        if (shouldDeferActivityAbeeFinalize({
            sawLoading: pending.sawLoading,
            isLoading: limenLive.isLoading,
            assistantText: resolution.assistantText,
            stillOpen: turnStillOpen || resolution.kind === 'streaming',
            messageCount: limenLive.messages.length,
            baselinePastEnd: pending.baselineMessageCount >= limenLive.messages.length,
        })) {
            return;
        }
        if (!pending.sawLoading) {
            pending.sawLoading = true;
        }

        if (resolution.kind === 'awaiting_user') {
            if (pending.phase !== 'awaiting_user') {
                pending.phase = 'awaiting_user';
                syncActivityAbeeResumeSnapshot();
                armAbeeAwaitingIdleTimer(
                    pending,
                    () => dismissAbeeReplyDueToIdle(pending.replyId),
                );
            }
            return;
        }

        if (!shouldPersistActivityAbeeReply(resolution)) return;

        clearAbeeAwaitingIdleTimer(pending);
        pending.phase = 'persisting';
        const replyId = pending.replyId;
        const error = limenLive.error;
        const rawAssistantText = resolution.assistantText.trim();
        const messagesSnapshot = limenLive.messages;
        const baselineSnapshot = pending.baselineMessageCount;

        void (async () => {
            let keepPendingAlive = false;
            try {
                if (error) {
                    const message = error instanceof Error ? error.message : 'Abee 回复失败';
                    clearActivityAbeeResume(objectType, objectId);
                    setAbeeReplies((prev) => prev.map((item) => (
                        item.id === replyId
                            ? { ...item, status: 'error', error: message }
                            : item
                    )));
                    showNotification({ type: 'error', message });
                    return;
                }
                if (!rawAssistantText) {
                    // 空正文：可能是 thinking/工具中间态或 remount 空窗，禁止一锤定音误报。
                    if (isActivityAbeeTurnStillOpen(messagesSnapshot, baselineSnapshot)) {
                        if (pendingRef.current?.replyId === replyId) {
                            pendingRef.current.phase = 'running';
                        }
                        keepPendingAlive = true;
                        return;
                    }
                    clearActivityAbeeResume(objectType, objectId);
                    setAbeeReplies((prev) => prev.map((item) => (
                        item.id === replyId
                            ? { ...item, status: 'error', error: 'Abee 未返回有效内容' }
                            : item
                    )));
                    return;
                }

                const finalContent = await buildAbeePersistContentWithEntityLinks(
                    rawAssistantText,
                    messagesSnapshot,
                    selectedSpaceId,
                );

                const threadItemId = pending.persist.threadItemId;
                setAbeeRevealGate({
                    threadItemId,
                    listedReplyIds: [...snapshotActivityThreadReplyIds(queryClient, objectType, objectId, threadItemId)],
                });

                let persistedReplyId: string | undefined;
                try {
                    const existingReplies = await fetchAllActivityReplies(
                        pending.persist.parentItemType,
                        pending.persist.itemId,
                    );
                    persistedReplyId = findMatchingAbeeReplyId(existingReplies, finalContent);
                } catch {
                    persistedReplyId = undefined;
                }

                if (!persistedReplyId) {
                    const created = await createReply.mutateAsync({
                        parentItemType: pending.persist.parentItemType,
                        itemId: pending.persist.itemId,
                        objectType,
                        objectId,
                        content: finalContent,
                        contentFormat: 'markdown',
                        mentionedUserIds: [],
                        userType: 'abee',
                    });
                    persistedReplyId = created.reply?.id;
                }
                if (!persistedReplyId) {
                    setAbeeRevealGate(null);
                    setAbeeReplies((prev) => prev.map((item) => (
                        item.id === replyId
                            ? { ...item, status: 'error', error: 'Abee 回复落库成功但未返回 id' }
                            : item
                    )));
                    return;
                }
                await waitForPersistedAbeeReplyVisible({
                    queryClient,
                    objectType,
                    objectId,
                    threadItemId,
                    persistedReplyId,
                });
                clearActivityAbeeResume(objectType, objectId);
                setAbeeReplies((prev) => prev.filter((item) => item.id !== replyId));
                setAbeeRevealGate(null);
            } catch (persistError) {
                const message = persistError instanceof Error ? persistError.message : 'Abee 回复落库失败';
                setAbeeRevealGate(null);
                setAbeeReplies((prev) => prev.map((item) => (
                    item.id === replyId
                        ? { ...item, status: 'error', error: message, content: rawAssistantText }
                        : item
                )));
                showNotification({ type: 'error', message });
            } finally {
                if (!keepPendingAlive && pendingRef.current?.replyId === replyId) {
                    pendingRef.current = null;
                }
            }
        })();
    }, [
        createReply,
        dismissAbeeReplyDueToIdle,
        limenLive,
        limenLive?.error,
        limenLive?.isLoading,
        limenLive?.messages,
        limenLive?.streamRevision,
        limenLive?.streamActivitySignal,
        objectId,
        objectType,
        pendingRef,
        queryClient,
        selectedSpaceId,
        setAbeeReplies,
        setAbeeRevealGate,
        syncActivityAbeeResumeSnapshot,
    ]);

    return null;
}
