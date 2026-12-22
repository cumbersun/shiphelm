import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const boardPageV5Source = readFileSync(new URL('./BoardPageV5.tsx', import.meta.url), 'utf8');

test('requirement V5 detail page mounts the shared Moments timeline', () => {
    assert.match(boardPageV5Source, /import \{ ActivityTimelinePanel \} from '@\/components\/activity\/ActivityTimelinePanel'/);
    assert.match(boardPageV5Source, /dockComposer/);
    assert.match(boardPageV5Source, /composerContainer=\{activityComposerDock\}/);
    assert.match(boardPageV5Source, /data-activity-composer-dock/);
    assert.match(boardPageV5Source, /<RequirementActivityPanelV5 composerContainer=\{activityComposerDock\} reqId=\{req\.id\} \/>/);
    assert.doesNotMatch(boardPageV5Source, /function CommentsTab/);
    assert.doesNotMatch(boardPageV5Source, /useCommentsQuery/);
    assert.doesNotMatch(boardPageV5Source, /暂无评论，来发表第一条评论吧/);
});

test('keeps participant member search inside the requirement dialog focus trap', () => {
    const participantDropdownIndex = boardPageV5Source.indexOf('participantDropdownRole === roleKey');
    const participantEditorSource = boardPageV5Source.slice(
        boardPageV5Source.lastIndexOf('<SidebarUserSelect', participantDropdownIndex),
        participantDropdownIndex + 1200,
    );

    assert.match(participantEditorSource, /searchPlaceholder="搜索成员"/);
    assert.match(participantEditorSource, /withinPortal=\{false\}/);
});
