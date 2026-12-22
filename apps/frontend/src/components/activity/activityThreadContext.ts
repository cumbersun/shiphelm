import type { ActivityReply, ActivityTimelineItem } from '@/api/activityApi';
import { textForAbeeAgent } from './activityAbeeMentionShared';

export const ACTIVITY_THREAD_CONTEXT_MAX_MESSAGES = 10;

export type ActivityThreadContextMessage = {
    id: string;
    kind: 'comment' | 'topic' | 'reply';
    author: string;
    content: string;
    createdAt: number;
    replyToId?: string;
};

function normalizeContent(raw: string | undefined): string {
    return textForAbeeAgent(raw ?? '').trim();
}

function rootToMessage(root: ActivityTimelineItem): ActivityThreadContextMessage | null {
    const content = normalizeContent(root.content?.raw ?? root.title);
    if (!content) return null;
    return {
        id: root.id,
        kind: root.itemType === 'topic' ? 'topic' : 'comment',
        author: root.author?.name ?? root.actor?.name ?? '',
        content,
        createdAt: root.createdAt,
    };
}

function replyToMessage(reply: ActivityReply): ActivityThreadContextMessage | null {
    const content = normalizeContent(reply.content?.raw);
    if (!content) return null;
    return {
        id: reply.id,
        kind: 'reply',
        author: reply.author.name,
        content,
        createdAt: reply.createdAt,
        ...(reply.replyTo?.id ? { replyToId: reply.replyTo.id } : {}),
    };
}

export function buildActivityThreadAncestorChain(
    root: ActivityTimelineItem,
    repliesById: Map<string, ActivityReply>,
    anchorReplyId?: string,
): ActivityThreadContextMessage[] {
    const rootMessage = rootToMessage(root);
    const chain: ActivityThreadContextMessage[] = rootMessage ? [rootMessage] : [];
    if (!anchorReplyId) return chain;

    const visited = new Set<string>();
    const path: ActivityThreadContextMessage[] = [];
    let current = repliesById.get(anchorReplyId);

    while (current && !visited.has(current.id)) {
        visited.add(current.id);
        const message = replyToMessage(current);
        if (message) path.unshift(message);
        const parentId = current.replyTo?.id;
        if (!parentId) break;
        current = repliesById.get(parentId);
    }

    return [...chain, ...path];
}

/** 先子回复（时间倒序），再祖先链；去重后最多 maxMessages 条。 */
export function selectActivityThreadContextMessages(
    root: ActivityTimelineItem,
    replies: ActivityReply[],
    anchorReplyId?: string,
    maxMessages = ACTIVITY_THREAD_CONTEXT_MAX_MESSAGES,
): ActivityThreadContextMessage[] {
    const repliesById = new Map(replies.map((item) => [item.id, item]));
    const ancestors = buildActivityThreadAncestorChain(root, repliesById, anchorReplyId);

    const repliesDesc = replies
        .filter((item) => !item.deletedAt)
        .sort((a, b) => b.createdAt - a.createdAt);

    const selected: ActivityThreadContextMessage[] = [];
    const seen = new Set<string>();

    for (const item of repliesDesc) {
        if (selected.length >= maxMessages) break;
        if (seen.has(item.id)) continue;
        const message = replyToMessage(item);
        if (!message) continue;
        seen.add(item.id);
        selected.push(message);
    }

    for (const message of ancestors) {
        if (selected.length >= maxMessages) break;
        if (seen.has(message.id)) continue;
        seen.add(message.id);
        selected.push(message);
    }

    return selected;
}

export function formatActivityThreadContextBlock(messages: ActivityThreadContextMessage[]): string {
    if (!messages.length) return '';
    return `<activity_thread_context>${JSON.stringify({ v: 1, messages })}</activity_thread_context>`;
}

export function buildActivityThreadContextBlock(
    root: ActivityTimelineItem,
    replies: ActivityReply[],
    anchorReplyId?: string,
): string {
    const messages = selectActivityThreadContextMessages(root, replies, anchorReplyId);
    return formatActivityThreadContextBlock(messages);
}
