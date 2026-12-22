import { QueryClient } from '@tanstack/react-query';
import { describe, expect, it } from 'vitest';
import {
    excludeUnlistedAbeeReplies,
    findMatchingAbeeReplyId,
    isPersistedReplyInRepliesPages,
    isPersistedReplyInTimelinePages,
    resolveActivityThreadItemType,
    snapshotActivityThreadReplyIds,
} from './activityAbeePersistSync';
import type { ActivityReply, ActivityTimelineItem, ActivityTimelineResponse } from '@/api/activityApi';

const timelinePage = (items: ActivityTimelineItem[]): ActivityTimelineResponse => ({
    items,
    hasMore: false,
    objectType: 'bug',
    objectId: 'bug-1',
    permissions: {
        canView: true,
        canComment: true,
        canCreateTopic: true,
        canReply: true,
        canMention: true,
        canViewSystemEvents: true,
    },
});

describe('activityAbeePersistSync', () => {
    it('matches an already-persisted Abee reply by plain content', () => {
        const replies = [{
            id: 'reply-abee',
            parentItemId: 'comment-1',
            parentItemType: 'comment' as const,
            objectType: 'bug' as const,
            objectId: 'bug-1',
            author: { id: 'abee', type: 'system', name: 'Abee' },
            content: { format: 'markdown' as const, raw: '  已回复  ' },
            createdAt: 1,
            updatedAt: 1,
            permissions: { canReply: false, canEdit: false, canDelete: false },
        } satisfies ActivityReply];
        expect(findMatchingAbeeReplyId(replies, '已回复')).toBe('reply-abee');
        expect(findMatchingAbeeReplyId(replies, '别的')).toBeUndefined();
    });

    it('matches Abee reply when one side has entity markdown links', () => {
        const replies = [{
            id: 'reply-linked',
            parentItemId: 'comment-1',
            parentItemType: 'comment' as const,
            objectType: 'bug' as const,
            objectId: 'bug-1',
            author: { id: 'abee', type: 'system', name: 'Abee' },
            content: {
                format: 'markdown' as const,
                raw: '编号: [BUG-2700](/project-space/bugs/uuid-1)',
            },
            createdAt: 1,
            updatedAt: 1,
            permissions: { canReply: false, canEdit: false, canDelete: false },
        } satisfies ActivityReply];
        expect(findMatchingAbeeReplyId(replies, '编号: BUG-2700')).toBe('reply-linked');
        expect(findMatchingAbeeReplyId(
            replies,
            '编号: [BUG-2700](/project-space/bugs/uuid-1)',
        )).toBe('reply-linked');
    });

    it('detects persisted reply in timeline preview', () => {
        const pages = [timelinePage([{
            id: 'comment-1',
            itemType: 'comment',
            objectType: 'bug',
            objectId: 'bug-1',
            occurredAt: 1,
            replyPreview: [{
                id: 'reply-abee',
                parentItemId: 'comment-1',
                parentItemType: 'comment',
                objectType: 'bug',
                objectId: 'bug-1',
                author: { id: 'abee', type: 'system', name: 'Abee' },
                content: { format: 'markdown', raw: 'done' },
                createdAt: 1,
                updatedAt: 1,
                permissions: { canReply: true, canEdit: false, canDelete: false },
            }],
            createdAt: 1,
            updatedAt: 1,
            permissions: { canReply: true, canEdit: true, canDelete: true },
        }])];

        expect(isPersistedReplyInTimelinePages(pages, 'comment-1', 'reply-abee')).toBe(true);
        expect(isPersistedReplyInTimelinePages(pages, 'comment-1', 'missing')).toBe(false);
    });

    it('detects persisted reply in replies pages', () => {
        expect(isPersistedReplyInRepliesPages([
            { replies: [{ id: 'reply-abee' } as never] },
        ], 'reply-abee')).toBe(true);
        expect(isPersistedReplyInRepliesPages([{ replies: [] }], 'reply-abee')).toBe(false);
    });

    it('hides Abee replies that were not in the pre-persist snapshot', () => {
        const oldAbee: ActivityReply = {
            id: 'old-abee',
            parentItemId: 'comment-1',
            parentItemType: 'comment',
            objectType: 'bug',
            objectId: 'bug-1',
            author: { id: 'abee', type: 'system', name: 'Abee' },
            content: { format: 'markdown', raw: 'old' },
            createdAt: 1,
            updatedAt: 1,
            permissions: { canReply: false, canEdit: false, canDelete: false },
        };
        const newAbee: ActivityReply = { ...oldAbee, id: 'new-abee', content: { format: 'markdown', raw: 'new' } };
        const human: ActivityReply = {
            ...oldAbee,
            id: 'human-1',
            author: { id: 'u1', type: 'user', name: 'A' },
        };
        expect(excludeUnlistedAbeeReplies([oldAbee, newAbee, human], ['old-abee'])).toEqual([
            oldAbee,
            human,
        ]);
        expect(excludeUnlistedAbeeReplies([oldAbee, newAbee, human], undefined)).toEqual([
            oldAbee,
            newAbee,
            human,
        ]);
    });

    it('snapshots reply ids from timeline preview and replies cache', () => {
        const queryClient = new QueryClient();
        queryClient.setQueryData(['activity-timeline', 'bug', 'bug-1'], {
            pages: [timelinePage([{
                id: 'comment-1',
                itemType: 'comment',
                objectType: 'bug',
                objectId: 'bug-1',
                occurredAt: 1,
                replyPreview: [{
                    id: 'preview-1',
                    parentItemId: 'comment-1',
                    parentItemType: 'comment',
                    objectType: 'bug',
                    objectId: 'bug-1',
                    author: { id: 'u1', type: 'user', name: 'A' },
                    content: { format: 'markdown', raw: 'p' },
                    createdAt: 1,
                    updatedAt: 1,
                    permissions: { canReply: true, canEdit: false, canDelete: false },
                }],
                createdAt: 1,
                updatedAt: 1,
                permissions: { canReply: true, canEdit: true, canDelete: true },
            }])],
            pageParams: [undefined],
        });
        queryClient.setQueryData(['activity-replies', 'comment', 'comment-1'], {
            pages: [{ replies: [{ id: 'loaded-1' }] }],
            pageParams: [undefined],
        });

        expect(snapshotActivityThreadReplyIds(queryClient, 'bug', 'bug-1', 'comment-1')).toEqual(
            new Set(['preview-1', 'loaded-1']),
        );
    });

    it('resolves thread item type from timeline pages', () => {
        const pages = [timelinePage([{
            id: 'topic-1',
            itemType: 'topic',
            objectType: 'bug',
            objectId: 'bug-1',
            occurredAt: 1,
            createdAt: 1,
            updatedAt: 1,
            permissions: { canReply: true, canEdit: true, canDelete: true },
        }])];

        expect(resolveActivityThreadItemType(pages, 'topic-1')).toBe('topic');
        expect(resolveActivityThreadItemType(pages, 'missing')).toBe('comment');
    });
});
