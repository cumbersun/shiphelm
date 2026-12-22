import { describe, expect, it, vi } from 'vitest';
import type { ActivityReply, ActivityTimelineItem } from '@/api/activityApi';
import {
    ACTIVITY_PAGE_CONTEXT_MAX_ITEMS,
    ACTIVITY_PAGE_CONTEXT_MAX_REPLY_ROOTS,
    ACTIVITY_PAGE_CONTEXT_MAX_REPLIES_PER_ROOT,
    ACTIVITY_PAGE_CONTEXT_MAX_TEXT_LENGTH,
    buildActivityPageContextBlock,
    buildActivityPageContextAnchor,
    replyToTuple,
    selectRecentTimelineItems,
    selectReplyRoots,
    timelineItemToTuple,
    truncatePageContextText,
} from './activityPageContext';

function timelineItem(
    id: string,
    itemType: ActivityTimelineItem['itemType'],
    createdAt: number,
    raw?: string,
): ActivityTimelineItem {
    return {
        id,
        objectType: 'bug',
        objectId: 'bug-1',
        itemType,
        occurredAt: createdAt,
        createdAt,
        ...(itemType === 'system_event'
            ? { summary: raw ?? `event-${id}`, actor: { id: 'sys', type: 'system', name: '系统' } }
            : {
                content: { format: 'markdown' as const, raw: raw ?? id },
                author: { id: `u-${id}`, type: 'user', name: `User ${id}` },
            }),
    };
}

function reply(id: string, createdAt: number, raw: string): ActivityReply {
    return {
        id,
        parentItemId: 'comment-1',
        parentItemType: 'comment',
        objectType: 'bug',
        objectId: 'bug-1',
        author: { id: `u-${id}`, type: 'user', name: `User ${id}` },
        content: { format: 'markdown', raw },
        createdAt,
        updatedAt: createdAt,
        permissions: { canReply: true, canEdit: false, canDelete: false },
    };
}

describe('selectRecentTimelineItems', () => {
    it('keeps only the latest 30 non-deleted items', () => {
        const items = Array.from({ length: 35 }, (_, index) => (
            timelineItem(`item-${index}`, 'comment', 1000 + index, `c-${index}`)
        ));

        const recent = selectRecentTimelineItems(items);

        expect(recent).toHaveLength(ACTIVITY_PAGE_CONTEXT_MAX_ITEMS);
        expect(recent[0]?.id).toBe('item-34');
        expect(recent[29]?.id).toBe('item-5');
    });
});

describe('selectReplyRoots', () => {
    it('selects at most 5 comment/topic roots from recent items', () => {
        const items = [
            ...Array.from({ length: 6 }, (_, index) => (
                timelineItem(`comment-${index}`, 'comment', 2000 + index)
            )),
            timelineItem('event-1', 'system_event', 1000, '创建了 Bug'),
        ];

        const roots = selectReplyRoots(items);

        expect(roots).toHaveLength(ACTIVITY_PAGE_CONTEXT_MAX_REPLY_ROOTS);
        expect(roots.map((item) => item.id)).toEqual([
            'comment-5',
            'comment-4',
            'comment-3',
            'comment-2',
            'comment-1',
        ]);
    });
});

describe('timelineItemToTuple', () => {
    it('maps comment and system_event to compressed tuples', () => {
        expect(timelineItemToTuple(timelineItem('c-1', 'comment', 100, 'hello'))).toEqual([
            'c',
            'User c-1',
            'hello',
            100,
        ]);
        expect(timelineItemToTuple(timelineItem('s-1', 'system_event', 200, '更新了状态'))).toEqual([
            's',
            '系统',
            '更新了状态',
            200,
        ]);
    });

    it('strips @Abee from comment text', () => {
        expect(timelineItemToTuple(timelineItem(
            'c-2',
            'comment',
            300,
            '[@Abee](#activity-mention-abee) 请帮忙',
        ))).toEqual(['c', 'User c-2', '请帮忙', 300]);
    });

    it('truncates comment text to ACTIVITY_PAGE_CONTEXT_MAX_TEXT_LENGTH', () => {
        const longText = '长'.repeat(ACTIVITY_PAGE_CONTEXT_MAX_TEXT_LENGTH + 50);
        const tuple = timelineItemToTuple(timelineItem('c-3', 'comment', 400, longText));

        expect(tuple?.[2]).toHaveLength(ACTIVITY_PAGE_CONTEXT_MAX_TEXT_LENGTH);
        expect(tuple?.[2]).toBe(longText.slice(0, ACTIVITY_PAGE_CONTEXT_MAX_TEXT_LENGTH));
    });
});

describe('truncatePageContextText', () => {
    it('leaves short text unchanged', () => {
        expect(truncatePageContextText('hello')).toBe('hello');
    });

    it('truncates long text without adding ellipsis', () => {
        const longText = 'x'.repeat(ACTIVITY_PAGE_CONTEXT_MAX_TEXT_LENGTH + 1);
        expect(truncatePageContextText(longText)).toBe('x'.repeat(ACTIVITY_PAGE_CONTEXT_MAX_TEXT_LENGTH));
    });
});

describe('replyToTuple', () => {
    it('truncates reply text to ACTIVITY_PAGE_CONTEXT_MAX_TEXT_LENGTH', () => {
        const longText = '回'.repeat(ACTIVITY_PAGE_CONTEXT_MAX_TEXT_LENGTH + 20);
        const tuple = replyToTuple(reply('r-1', 1000, longText), 'comment-1');

        expect(tuple?.[2]).toHaveLength(ACTIVITY_PAGE_CONTEXT_MAX_TEXT_LENGTH);
    });
});

describe('buildActivityPageContextAnchor', () => {
    it('encodes thread root and direct reply target', () => {
        const root = timelineItem('comment-1', 'comment', 1000);
        expect(buildActivityPageContextAnchor({
            root,
            replyToItemType: 'comment',
            replyToItemId: 'comment-1',
        })).toEqual(['comment-1', 'c', 'comment-1', 'c']);
        expect(buildActivityPageContextAnchor({
            root,
            replyToItemType: 'reply',
            replyToItemId: 'reply-9',
        })).toEqual(['comment-1', 'c', 'reply-9', 'r']);
    });
});

describe('buildActivityPageContextBlock', () => {
    it('wraps timeline and reply tuples with anchor for thread @Abee', async () => {
        const fetchReplies = vi.fn(async () => [
            reply('r-1', 5000, '子回复一'),
            reply('r-2', 6000, '子回复二'),
        ]);
        const block = await buildActivityPageContextBlock({
            objectType: 'bug',
            objectId: 'bug-1',
            timelineItems: [
                timelineItem('comment-1', 'comment', 4000, '根评论'),
                timelineItem('event-1', 'system_event', 3000, '创建了 Bug'),
            ],
            fetchReplies,
            anchor: ['comment-1', 'c', 'r-9', 'r'],
        });

        expect(block).toMatch(/^<activity_page_context>/);
        expect(block).toContain('"ot":"bug"');
        expect(block).toContain('"oid":"bug-1"');
        expect(block).toContain('"at":["comment-1","c","r-9","r"]');
        expect(block).toContain('根评论');
        expect(block).toContain('子回复二');
        expect(fetchReplies).toHaveBeenCalledTimes(1);
        expect(fetchReplies).toHaveBeenCalledWith('comment', 'comment-1');
    });

    it('omits anchor for top-level @Abee comment', async () => {
        const block = await buildActivityPageContextBlock({
            objectType: 'requirement',
            objectId: 'req-1',
            timelineItems: [timelineItem('comment-1', 'comment', 1000, '顶层')],
            fetchReplies: vi.fn(async () => []),
        });

        expect(block).not.toContain('"at"');
        expect(block).toContain('顶层');
    });

    it('returns empty string when there are no messages', async () => {
        await expect(buildActivityPageContextBlock({
            objectType: 'bug',
            objectId: 'bug-1',
            timelineItems: [],
            fetchReplies: vi.fn(async () => []),
        })).resolves.toBe('');
    });

    it('caps replies per root at ACTIVITY_PAGE_CONTEXT_MAX_REPLIES_PER_ROOT', async () => {
        const manyReplies = Array.from({ length: 15 }, (_, index) => (
            reply(`r-${index}`, 1000 + index, `reply-${index}`)
        ));
        const block = await buildActivityPageContextBlock({
            objectType: 'bug',
            objectId: 'bug-1',
            timelineItems: [timelineItem('comment-1', 'comment', 2000, '根')],
            fetchReplies: vi.fn(async () => manyReplies),
        });

        const payload = block.match(/<activity_page_context>(.*)<\/activity_page_context>/)?.[1];
        const parsed = JSON.parse(payload ?? '{}') as { m: unknown[] };
        const replyTuples = parsed.m.filter((item) => Array.isArray(item) && item[0] === 'r');
        expect(replyTuples).toHaveLength(ACTIVITY_PAGE_CONTEXT_MAX_REPLIES_PER_ROOT);
    });
});
