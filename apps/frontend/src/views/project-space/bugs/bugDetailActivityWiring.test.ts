import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const bugDetailSource = readFileSync(
    new URL('./ProjectSpaceBugDetailPage.tsx', import.meta.url),
    'utf8',
);

test('BUG detail uses the shared Moments timeline with a docked composer', () => {
    assert.match(bugDetailSource, /import \{ ActivityTimelinePanel \} from '@\/components\/activity\/ActivityTimelinePanel'/);
    assert.match(bugDetailSource, /objectType="bug"/);
    assert.match(bugDetailSource, /dockComposer/);
    assert.match(bugDetailSource, /composerContainer=\{activityComposerDock\}/);
    assert.match(bugDetailSource, /data-activity-composer-dock/);
    assert.doesNotMatch(bugDetailSource, /function CommentsTab/);
    assert.doesNotMatch(bugDetailSource, /function AuditTab/);
    assert.doesNotMatch(bugDetailSource, /评论\/备注/);
    assert.doesNotMatch(bugDetailSource, /变更记录/);
});
