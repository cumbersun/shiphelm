import type { InfiniteData, QueryClient } from '@tanstack/react-query';
import {
    fetchAllActivityReplies,
    type ActivityObjectType,
    type ActivityReply,
    type ActivityReplyParentItemType,
    type ActivityTimelineResponse,
} from '@/api/activityApi';
import { isAbeeActor } from './abeeAvatar';
import { stripEntityMarkdownLinks } from './activityAbeeEntityLinks';

export type WaitForPersistedAbeeReplyInput = {
    queryClient: QueryClient;
    objectType: ActivityObjectType;
    objectId: string;
    /** 动态线程根 comment/topic id */
    threadItemId: string;
    persistedReplyId: string;
    maxAttempts?: number;
    retryDelayMs?: number;
};

type RepliesPage = { replies?: ActivityReply[] };

function sleep(ms: number) {
    return new Promise<void>((resolve) => {
        globalThis.setTimeout(resolve, ms);
    });
}

export function activityReplyPlainText(content: ActivityReply['content'] | undefined): string {
    return content?.raw?.trim() ?? '';
}

/** 刷新接回时若同正文的 Abee 回复已落库，直接复用 id，避免再 create 一条重复回复。 */
export function findMatchingAbeeReplyId(
    replies: readonly ActivityReply[] | undefined,
    content: string,
): string | undefined {
    const expected = content.trim();
    if (!expected) return undefined;
    // 编号可能已/未写成 Markdown 内链，剥链接后再比，避免刷新接回时重复落库。
    const expectedPlain = stripEntityMarkdownLinks(expected);
    for (const reply of replies ?? []) {
        if (!isAbeeActor(reply.author)) continue;
        const raw = activityReplyPlainText(reply.content);
        if (raw === expected || stripEntityMarkdownLinks(raw) === expectedPlain) return reply.id;
    }
    return undefined;
}

export function isPersistedReplyInTimelinePages(
    pages: ActivityTimelineResponse[] | undefined,
    threadItemId: string,
    replyId: string,
): boolean {
    if (!pages) return false;
    for (const page of pages) {
        for (const item of page.items ?? []) {
            if (item.id !== threadItemId) continue;
            if ((item.replyPreview ?? []).some((reply) => reply.id === replyId)) return true;
        }
    }
    return false;
}

export function isPersistedReplyInRepliesPages(
    pages: RepliesPage[] | undefined,
    replyId: string,
): boolean {
    if (!pages) return false;
    for (const page of pages) {
        if ((page.replies ?? []).some((reply) => reply.id === replyId)) return true;
    }
    return false;
}

export function resolveActivityThreadItemType(
    pages: ActivityTimelineResponse[] | undefined,
    threadItemId: string,
): Extract<ActivityReplyParentItemType, 'comment' | 'topic'> {
    for (const page of pages ?? []) {
        for (const item of page.items ?? []) {
            if (item.id === threadItemId && (item.itemType === 'comment' || item.itemType === 'topic')) {
                return item.itemType;
            }
        }
    }
    return 'comment';
}

function readTimelinePages(
    queryClient: QueryClient,
    objectType: ActivityObjectType,
    objectId: string,
): ActivityTimelineResponse[] {
    return queryClient.getQueriesData<InfiniteData<ActivityTimelineResponse>>({
        queryKey: ['activity-timeline', objectType, objectId],
    }).flatMap(([, data]) => data?.pages ?? []);
}

function readRepliesPages(
    queryClient: QueryClient,
    parentItemType: Extract<ActivityReplyParentItemType, 'comment' | 'topic'>,
    itemId: string,
): RepliesPage[] {
    return queryClient.getQueriesData<InfiniteData<RepliesPage>>({
        queryKey: ['activity-replies', parentItemType, itemId],
    }).flatMap(([, data]) => data?.pages ?? []);
}

function isPersistedReplyVisibleInCache(
    queryClient: QueryClient,
    objectType: ActivityObjectType,
    objectId: string,
    threadItemId: string,
    threadItemType: Extract<ActivityReplyParentItemType, 'comment' | 'topic'>,
    persistedReplyId: string,
): boolean {
    const timelinePages = readTimelinePages(queryClient, objectType, objectId);
    if (isPersistedReplyInTimelinePages(timelinePages, threadItemId, persistedReplyId)) {
        return true;
    }
    const repliesPages = readRepliesPages(queryClient, threadItemType, threadItemId);
    return isPersistedReplyInRepliesPages(repliesPages, persistedReplyId);
}

/** 落库前快照线程里已有的回复 id，拉列表期间用它挡住刚写入的 Abee 回复。 */
export function snapshotActivityThreadReplyIds(
    queryClient: QueryClient,
    objectType: ActivityObjectType,
    objectId: string,
    threadItemId: string,
): Set<string> {
    const ids = new Set<string>();
    const timelinePages = readTimelinePages(queryClient, objectType, objectId);
    for (const page of timelinePages) {
        for (const item of page.items ?? []) {
            if (item.id !== threadItemId) continue;
            for (const reply of item.replyPreview ?? []) {
                if (reply.id) ids.add(reply.id);
            }
        }
    }
    const threadItemType = resolveActivityThreadItemType(timelinePages, threadItemId);
    for (const page of readRepliesPages(queryClient, threadItemType, threadItemId)) {
        for (const reply of page.replies ?? []) {
            if (reply.id) ids.add(reply.id);
        }
    }
    return ids;
}

/** 流式卡还在时，不展示快照里没有的 Abee 回复。 */
export function excludeUnlistedAbeeReplies(
    replies: readonly ActivityReply[],
    listedIds: readonly string[] | undefined,
): ActivityReply[] {
    if (!listedIds) return [...replies];
    const known = new Set(listedIds);
    return replies.filter((reply) => !isAbeeActor(reply.author) || known.has(reply.id));
}

/**
 * Abee 落库后先刷新并等待评论列表进缓存。调用方应在等待期间挡住正式回复的展示，
 * 列表就绪后再拆流式卡并露出正式回复。
 */
export async function waitForPersistedAbeeReplyVisible(
    input: WaitForPersistedAbeeReplyInput,
): Promise<boolean> {
    const {
        queryClient,
        objectType,
        objectId,
        threadItemId,
        persistedReplyId,
        maxAttempts = 8,
        retryDelayMs = 120,
    } = input;

    for (let attempt = 0; attempt < maxAttempts; attempt += 1) {
        await Promise.all([
            queryClient.refetchQueries({
                queryKey: ['activity-timeline', objectType, objectId],
                type: 'active',
            }),
            queryClient.refetchQueries({
                queryKey: ['activity-replies'],
                type: 'active',
            }),
        ]);

        const timelinePages = readTimelinePages(queryClient, objectType, objectId);
        const threadItemType = resolveActivityThreadItemType(timelinePages, threadItemId);
        if (isPersistedReplyVisibleInCache(
            queryClient,
            objectType,
            objectId,
            threadItemId,
            threadItemType,
            persistedReplyId,
        )) {
            return true;
        }

        try {
            if (isPersistedReplyInTimelinePages(timelinePages, threadItemId, persistedReplyId)) {
                return true;
            }
            const replies = await fetchAllActivityReplies(threadItemType, threadItemId);
            if (replies.some((reply) => reply.id === persistedReplyId)) {
                return true;
            }
        } catch {
            // 网络抖动时继续重试
        }

        if (attempt < maxAttempts - 1) {
            await sleep(retryDelayMs);
        }
    }

    return false;
}
