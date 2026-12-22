import type {
    ActivityObjectType,
    ActivityReply,
    ActivityReplyParentItemType,
    ActivityTimelineItem,
} from '@/api/activityApi';
import { textForAbeeAgent } from './activityAbeeMentionShared';
import { fallbackSystemEventSummary } from './activitySystemEventShared';

export const ACTIVITY_PAGE_CONTEXT_MAX_ITEMS = 30;
export const ACTIVITY_PAGE_CONTEXT_MAX_REPLY_ROOTS = 5;
export const ACTIVITY_PAGE_CONTEXT_MAX_REPLIES_PER_ROOT = 10;
export const ACTIVITY_PAGE_CONTEXT_MAX_TEXT_LENGTH = 200;

/** [kind, author, text, ts] or [kind, author, text, ts, parentId] */
export type ActivityPageContextRootTuple = ['c' | 't' | 's', string, string, number];
export type ActivityPageContextReplyTuple = ['r', string, string, number, string];
export type ActivityPageContextTuple = ActivityPageContextRootTuple | ActivityPageContextReplyTuple;

/** [rootId, rootKind, replyToId, replyToKind] — 当前 @Abee 所在线程根与直接回复目标。 */
export type ActivityPageContextAnchorTuple = [string, 'c' | 't', string, 'c' | 't' | 'r'];

export type FetchActivityReplies = (
    parentItemType: Extract<ActivityReplyParentItemType, 'comment' | 'topic'>,
    itemId: string,
) => Promise<ActivityReply[]>;

export function truncatePageContextText(
    text: string,
    maxLength = ACTIVITY_PAGE_CONTEXT_MAX_TEXT_LENGTH,
): string {
    if (text.length <= maxLength) return text;
    return text.slice(0, maxLength);
}

function normalizeContent(raw: string | undefined): string {
    return truncatePageContextText(textForAbeeAgent(raw ?? '').trim());
}

export function selectRecentTimelineItems(
    items: ActivityTimelineItem[],
    maxItems = ACTIVITY_PAGE_CONTEXT_MAX_ITEMS,
): ActivityTimelineItem[] {
    return items
        .filter((item) => !item.deletedAt)
        .sort((a, b) => b.createdAt - a.createdAt)
        .slice(0, maxItems);
}

export function selectReplyRoots(
    items: ActivityTimelineItem[],
    maxRoots = ACTIVITY_PAGE_CONTEXT_MAX_REPLY_ROOTS,
): ActivityTimelineItem[] {
    return items
        .filter((item) => item.itemType === 'comment' || item.itemType === 'topic')
        .sort((a, b) => b.createdAt - a.createdAt)
        .slice(0, maxRoots);
}

export function timelineItemToTuple(item: ActivityTimelineItem): ActivityPageContextTuple | null {
    if (item.itemType === 'system_event') {
        const text = normalizeContent(fallbackSystemEventSummary(item) || item.summary);
        if (!text) return null;
        return ['s', item.actor?.name ?? item.author?.name ?? '系统', text, item.createdAt];
    }
    if (item.itemType === 'comment' || item.itemType === 'topic') {
        const text = normalizeContent(item.content?.raw ?? item.title);
        if (!text) return null;
        return [item.itemType === 'topic' ? 't' : 'c', item.author?.name ?? '', text, item.createdAt];
    }
    return null;
}

export function replyToTuple(reply: ActivityReply, parentId: string): ActivityPageContextReplyTuple | null {
    if (reply.deletedAt) return null;
    const text = normalizeContent(reply.content?.raw);
    if (!text) return null;
    return ['r', reply.author.name, text, reply.createdAt, parentId];
}

export function formatActivityPageContextBlock(
    objectType: ActivityObjectType,
    objectId: string,
    messages: ActivityPageContextTuple[],
    anchor?: ActivityPageContextAnchorTuple,
): string {
    if (!messages.length) return '';
    const payload: {
        v: 1;
        ot: ActivityObjectType;
        oid: string;
        m: ActivityPageContextTuple[];
        at?: ActivityPageContextAnchorTuple;
    } = {
        v: 1,
        ot: objectType,
        oid: objectId,
        m: messages,
    };
    if (anchor) payload.at = anchor;
    return `<activity_page_context>${JSON.stringify(payload)}</activity_page_context>`;
}

export async function buildActivityPageContextBlock(input: {
    objectType: ActivityObjectType;
    objectId: string;
    timelineItems: ActivityTimelineItem[];
    fetchReplies: FetchActivityReplies;
    anchor?: ActivityPageContextAnchorTuple;
}): Promise<string> {
    const recent = selectRecentTimelineItems(input.timelineItems);
    const tuples: ActivityPageContextTuple[] = [];

    for (const item of recent) {
        const tuple = timelineItemToTuple(item);
        if (tuple) tuples.push(tuple);
    }

    const roots = selectReplyRoots(recent);
    const replyPages = await Promise.all(
        roots.map((root) => {
            const parentItemType = root.itemType === 'topic' ? 'topic' : 'comment';
            return input.fetchReplies(parentItemType, root.id);
        }),
    );

    for (let index = 0; index < roots.length; index += 1) {
        const root = roots[index];
        const replies = replyPages[index]
            .filter((item) => !item.deletedAt)
            .sort((a, b) => b.createdAt - a.createdAt)
            .slice(0, ACTIVITY_PAGE_CONTEXT_MAX_REPLIES_PER_ROOT);
        for (const item of replies) {
            const tuple = replyToTuple(item, root.id);
            if (tuple) tuples.push(tuple);
        }
    }

    tuples.sort((left, right) => left[3] - right[3]);
    return formatActivityPageContextBlock(
        input.objectType,
        input.objectId,
        tuples,
        input.anchor,
    );
}

export function buildActivityPageContextAnchor(input: {
    root: ActivityTimelineItem;
    replyToItemType: ActivityReplyParentItemType;
    replyToItemId: string;
}): ActivityPageContextAnchorTuple {
    const rootKind = input.root.itemType === 'topic' ? 't' : 'c';
    const replyToKind = input.replyToItemType === 'reply'
        ? 'r'
        : input.replyToItemType === 'topic'
            ? 't'
            : 'c';
    return [input.root.id, rootKind, input.replyToItemId, replyToKind];
}
