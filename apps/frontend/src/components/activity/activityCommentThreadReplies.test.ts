import { describe, expect, it } from 'vitest';
import {
    mergeActivityThreadReplies,
    resolveThreadBottomScrollElement,
    shouldRefetchExpandedThreadReplies,
    shouldScrollThreadAfterReplySubmit,
    type ExpandedThreadRefetchState,
} from './activityCommentThreadReplies';
import type { ActivityReply } from '@/api/activityApi';

const reply = (id: string): ActivityReply => ({
    id,
    parentItemId: 'comment-1',
    parentItemType: 'comment',
    objectType: 'bug',
    objectId: 'bug-1',
    author: { id: 'user-2', type: 'user', name: '李四' },
    content: { format: 'markdown', raw: id },
    createdAt: 1,
    updatedAt: 1,
    permissions: { canReply: true, canEdit: false, canDelete: false },
});

describe('mergeActivityThreadReplies', () => {
    it('merges preview and loaded replies by id with loaded winning conflicts', () => {
        const preview = [reply('a'), reply('b')];
        const loaded: ActivityReply[] = [
            { ...reply('b'), content: { format: 'markdown' as const, raw: 'updated' } },
            reply('c'),
        ];

        expect(mergeActivityThreadReplies(preview, loaded)).toEqual([
            reply('a'),
            { ...reply('b'), content: { format: 'markdown' as const, raw: 'updated' } },
            reply('c'),
        ] satisfies ActivityReply[]);
    });
});

describe('shouldRefetchExpandedThreadReplies', () => {
    const base: ExpandedThreadRefetchState = {
        expanded: true,
        justExpanded: false,
        replyCount: 4,
        displayedReplyCount: 3,
        prevReplyCount: 4,
        streamingReplyCount: 0,
        prevStreamingReplyCount: 0,
    };

    it('does not refetch while collapsed', () => {
        expect(shouldRefetchExpandedThreadReplies({ ...base, expanded: false })).toBe(false);
    });

    it('refetches when a thread is just expanded and preview does not cover all replies', () => {
        expect(shouldRefetchExpandedThreadReplies({ ...base, justExpanded: true })).toBe(true);
    });

    it('does not refetch on every render while expanded and counts stay stale', () => {
        expect(shouldRefetchExpandedThreadReplies(base)).toBe(false);
    });

    it('refetches when replyCount increases while expanded', () => {
        expect(shouldRefetchExpandedThreadReplies({
            ...base,
            replyCount: 5,
            displayedReplyCount: 5,
            prevReplyCount: 4,
        })).toBe(true);
    });

    it('refetches when Abee streaming finishes while expanded', () => {
        expect(shouldRefetchExpandedThreadReplies({
            ...base,
            replyCount: 3,
            displayedReplyCount: 3,
            prevReplyCount: 3,
            prevStreamingReplyCount: 1,
            streamingReplyCount: 0,
        })).toBe(true);
    });

    it('does not refetch when expanded list already matches and streaming unchanged', () => {
        expect(shouldRefetchExpandedThreadReplies({
            ...base,
            replyCount: 3,
            displayedReplyCount: 3,
            prevReplyCount: 3,
        })).toBe(false);
    });
});

describe('shouldScrollThreadAfterReplySubmit', () => {
    it('scrolls when the thread already has replies before submitting', () => {
        expect(shouldScrollThreadAfterReplySubmit(1)).toBe(true);
        expect(shouldScrollThreadAfterReplySubmit(4)).toBe(true);
    });

    it('does not scroll for the first reply on a thread', () => {
        expect(shouldScrollThreadAfterReplySubmit(0)).toBe(false);
    });
});

describe('resolveThreadBottomScrollElement', () => {
    it('prefers the last reply element over the composer', () => {
        const composer = document.createElement('div');
        const toggle = document.createElement('button');
        const lastReply = document.createElement('article');
        lastReply.id = 'activity-item-last';
        document.body.append(lastReply, composer, toggle);

        expect(resolveThreadBottomScrollElement(
            [reply('a'), reply('last')],
            composer,
            toggle,
        )).toBe(lastReply);

        lastReply.remove();
        composer.remove();
        toggle.remove();
    });
});
