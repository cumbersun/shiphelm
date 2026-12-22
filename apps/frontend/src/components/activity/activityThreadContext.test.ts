import { describe, expect, it } from 'vitest';
import type { ActivityReply, ActivityTimelineItem } from '@/api/activityApi';
import {
    ACTIVITY_THREAD_CONTEXT_MAX_MESSAGES,
    buildActivityThreadContextBlock,
    selectActivityThreadContextMessages,
} from './activityThreadContext';

function rootComment(id = 'comment-1', raw = '顶层评论'): ActivityTimelineItem {
    return {
        id,
        objectType: 'requirement',
        objectId: 'req-1',
        itemType: 'comment',
        occurredAt: 1000,
        createdAt: 1000,
        content: { format: 'markdown', raw },
        author: { id: 'u1', type: 'user', name: 'Alice' },
    };
}

function reply(
    id: string,
    createdAt: number,
    raw: string,
    replyTo?: { id: string; author: { id: string; type: 'user'; name: string } },
): ActivityReply {
    return {
        id,
        parentItemId: 'comment-1',
        parentItemType: 'comment',
        objectType: 'requirement',
        objectId: 'req-1',
        author: { id: `u-${id}`, type: 'user', name: `User ${id}` },
        content: { format: 'markdown', raw },
        createdAt,
        updatedAt: createdAt,
        permissions: { canReply: true, canEdit: false, canDelete: false },
        ...(replyTo ? { replyTo } : {}),
    };
}

describe('selectActivityThreadContextMessages', () => {
    it('returns replies newest-first then ancestor chain, capped at 10', () => {
        const root = rootComment();
        const replies = [
            reply('r1', 2000, '最早回复'),
            reply('r2', 5000, '中间回复', { id: 'r1', author: { id: 'u-r1', type: 'user', name: 'User r1' } }),
            reply('r3', 8000, '最新回复', { id: 'r2', author: { id: 'u-r2', type: 'user', name: 'User r2' } }),
        ];

        const messages = selectActivityThreadContextMessages(root, replies, 'r3');

        expect(messages.map((m) => m.id)).toEqual([
            'r3',
            'r2',
            'r1',
            'comment-1',
        ]);
        expect(messages[0].content).toBe('最新回复');
        expect(messages[messages.length - 1]?.kind).toBe('comment');
    });

    it('caps total messages at ACTIVITY_THREAD_CONTEXT_MAX_MESSAGES', () => {
        const root = rootComment();
        const replies = Array.from({ length: 12 }, (_, index) => (
            reply(`r${index}`, 1000 + index, `reply-${index}`)
        ));

        const messages = selectActivityThreadContextMessages(root, replies);

        expect(messages).toHaveLength(ACTIVITY_THREAD_CONTEXT_MAX_MESSAGES);
        expect(messages[0].id).toBe('r11');
        expect(messages[9].id).toBe('r2');
        expect(messages.some((m) => m.id === 'comment-1')).toBe(false);
    });

    it('fills remaining slots with ancestors after replies', () => {
        const root = rootComment();
        const replies = Array.from({ length: 9 }, (_, index) => (
            reply(`r${index}`, 1000 + index, `reply-${index}`)
        ));

        const messages = selectActivityThreadContextMessages(root, replies, 'r8');

        expect(messages).toHaveLength(10);
        expect(messages[0].id).toBe('r8');
        expect(messages[8].id).toBe('r0');
        expect(messages[9].id).toBe('comment-1');
    });

    it('skips deleted replies', () => {
        const root = rootComment();
        const replies = [
            { ...reply('r1', 2000, '可见'), deletedAt: null },
            { ...reply('r2', 3000, '已删'), deletedAt: 1 },
        ];

        const messages = selectActivityThreadContextMessages(root, replies as ActivityReply[]);

        expect(messages.map((m) => m.id)).toEqual(['r1', 'comment-1']);
    });
});

describe('buildActivityThreadContextBlock', () => {
    it('wraps selected messages in activity_thread_context', () => {
        const block = buildActivityThreadContextBlock(
            rootComment(),
            [reply('r1', 2000, '子回复')],
        );

        expect(block).toMatch(/^<activity_thread_context>/);
        expect(block).toMatch(/<\/activity_thread_context>$/);
        expect(block).toContain('"id":"r1"');
        expect(block).toContain('子回复');
    });

    it('returns empty string when there are no messages', () => {
        expect(buildActivityThreadContextBlock(
            { ...rootComment(), content: undefined },
            [],
        )).toBe('');
    });
});
