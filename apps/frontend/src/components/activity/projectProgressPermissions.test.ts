import assert from 'node:assert/strict';
import test from 'node:test';
import {
    isProjectProgressTimelineItem,
    resolveProjectProgressItemPermissions,
} from './projectProgressPermissions';

test('detects project progress timeline items', () => {
    assert.equal(isProjectProgressTimelineItem({
        objectType: 'project',
        itemType: 'topic',
        subType: 'progress',
    }), true);
    assert.equal(isProjectProgressTimelineItem({
        objectType: 'project',
        itemType: 'comment',
        subType: 'progress',
    }), false);
});

test('restricts project progress edit and delete to PMO or admin gate', () => {
    const base = { canReply: true, canEdit: true, canDelete: true };
    assert.deepEqual(
        resolveProjectProgressItemPermissions(base, true),
        { canReply: true, canEdit: true, canDelete: true },
    );
    assert.deepEqual(
        resolveProjectProgressItemPermissions(base, false),
        { canReply: true, canEdit: false, canDelete: false },
    );
    assert.deepEqual(
        resolveProjectProgressItemPermissions(base, true, Date.now()),
        { canReply: true, canEdit: false, canDelete: false },
    );
});
