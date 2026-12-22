import assert from 'node:assert/strict';
import { describe, it } from 'vitest';
import {
    ACTIVITY_ITEM_ID_QUERY_PARAM,
    ACTIVITY_ITEM_TYPE_QUERY_PARAM,
    ACTIVITY_PARENT_ITEM_ID_QUERY_PARAM,
    ACTIVITY_PARENT_ITEM_TYPE_QUERY_PARAM,
    activityItemDomId,
    clearActivityDeepLinkSearchParams,
    readActivityDeepLinkTarget,
} from './activityDeepLink';

describe('activityDeepLink', () => {
    it('reads comment deep link target from search params', () => {
        const params = new URLSearchParams({
            [ACTIVITY_ITEM_ID_QUERY_PARAM]: 'comment-1',
            [ACTIVITY_ITEM_TYPE_QUERY_PARAM]: 'comment',
        });
        assert.deepEqual(readActivityDeepLinkTarget(params), {
            itemId: 'comment-1',
            itemType: 'comment',
            parentItemId: undefined,
            parentItemType: undefined,
        });
    });

    it('reads reply deep link target with parent thread', () => {
        const params = new URLSearchParams({
            [ACTIVITY_ITEM_ID_QUERY_PARAM]: 'reply-1',
            [ACTIVITY_ITEM_TYPE_QUERY_PARAM]: 'reply',
            [ACTIVITY_PARENT_ITEM_ID_QUERY_PARAM]: 'comment-1',
            [ACTIVITY_PARENT_ITEM_TYPE_QUERY_PARAM]: 'comment',
        });
        assert.deepEqual(readActivityDeepLinkTarget(params), {
            itemId: 'reply-1',
            itemType: 'reply',
            parentItemId: 'comment-1',
            parentItemType: 'comment',
        });
    });

    it('clears deep link params from search params', () => {
        const params = new URLSearchParams({
            spaceId: 'space-1',
            [ACTIVITY_ITEM_ID_QUERY_PARAM]: 'reply-1',
            [ACTIVITY_ITEM_TYPE_QUERY_PARAM]: 'reply',
            [ACTIVITY_PARENT_ITEM_ID_QUERY_PARAM]: 'comment-1',
            [ACTIVITY_PARENT_ITEM_TYPE_QUERY_PARAM]: 'comment',
        });
        const next = clearActivityDeepLinkSearchParams(params);
        assert.equal(next.get('spaceId'), 'space-1');
        assert.equal(next.get(ACTIVITY_ITEM_ID_QUERY_PARAM), null);
        assert.equal(next.get(ACTIVITY_ITEM_TYPE_QUERY_PARAM), null);
        assert.equal(next.get(ACTIVITY_PARENT_ITEM_ID_QUERY_PARAM), null);
        assert.equal(next.get(ACTIVITY_PARENT_ITEM_TYPE_QUERY_PARAM), null);
    });

    it('builds stable activity item dom ids', () => {
        assert.equal(activityItemDomId('comment-1'), 'activity-item-comment-1');
    });
});
