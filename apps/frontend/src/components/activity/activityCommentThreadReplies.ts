import type { ActivityReply } from '@/api/activityApi';
import { activityItemDomId } from './activityDeepLink';
import { scrollElementIntoContainer } from './activityViewport';

export function mergeActivityThreadReplies(
    previewReplies: ActivityReply[],
    loadedReplies: ActivityReply[],
    extraReplies: ActivityReply[] = [],
): ActivityReply[] {
    const merged = new Map<string, ActivityReply>();
    for (const reply of [...previewReplies, ...loadedReplies, ...extraReplies]) {
        merged.set(reply.id, reply);
    }
    return [...merged.values()];
}

export type ExpandedThreadRefetchState = {
    expanded: boolean;
    /** 本次 render 是否刚从收起变为展开 */
    justExpanded: boolean;
    replyCount: number;
    displayedReplyCount: number;
    prevReplyCount: number;
    streamingReplyCount: number;
    prevStreamingReplyCount: number;
};

/** 展开态下 reply 总数或 Abee 流式结束但列表未补齐时，需要 refetch 分页回复。 */
export function shouldRefetchExpandedThreadReplies(state: ExpandedThreadRefetchState): boolean {
    if (!state.expanded) return false;
    if (state.justExpanded && state.replyCount > state.displayedReplyCount) return true;
    if (state.replyCount > state.prevReplyCount) return true;
    if (state.prevStreamingReplyCount > 0 && state.streamingReplyCount === 0) return true;
    return false;
}

/** 发布回复前线程已有回复时（发布后变为多条），需要滚到底部。 */
export function shouldScrollThreadAfterReplySubmit(existingReplyCount: number): boolean {
    return existingReplyCount >= 1;
}

export function resolveThreadBottomScrollElement(
    replies: ActivityReply[],
    composerRoot: Element | null,
    expandToggle: Element | null,
): Element | null {
    const lastReply = replies.length > 0 ? replies[replies.length - 1] : undefined;
    if (lastReply) {
        const replyElement = document.getElementById(activityItemDomId(lastReply.id));
        if (replyElement) return replyElement;
    }
    if (expandToggle) return expandToggle;
    return composerRoot;
}

export function scrollToThreadBottom(element: Element | null): boolean {
    return scrollElementIntoContainer(element, { block: 'end', behavior: 'auto', inset: 24 });
}

const THREAD_BOTTOM_SCROLL_RETRY_MS = [120, 280, 480, 800] as const;

/** 布局/async 回复加载后多次重试滚到底部。 */
export function scheduleThreadBottomScroll(resolveTarget: () => Element | null) {
    const run = () => scrollToThreadBottom(resolveTarget());
    run();
    requestAnimationFrame(() => {
        requestAnimationFrame(run);
    });
    for (const delayMs of THREAD_BOTTOM_SCROLL_RETRY_MS) {
        window.setTimeout(run, delayMs);
    }
}
