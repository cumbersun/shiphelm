import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const buttonSource = readFileSync(new URL('./ViewPinActionButton.tsx', import.meta.url), 'utf8');
const resourceCalendarPageSource = readFileSync(
    new URL('../../views/project-space/resource-calendar/ViewListPage.tsx', import.meta.url),
    'utf8',
);
const resourceCalendarColumnsSource = readFileSync(
    new URL('../../views/project-space/resource-calendar/viewListColumns.tsx', import.meta.url),
    'utf8',
);
const viewManagementSource = readFileSync(new URL('./EntityViewManagementPage.tsx', import.meta.url), 'utf8');
const queryAdapterSource = readFileSync(
    new URL('../../views/project-space/requirementManagementQueryAdapter.ts', import.meta.url),
    'utf8',
);

test('uses the supplied blue pin and orange unpin SVGs in a compact circular action button', () => {
    assert.match(buttonSource, /query-view-pin\.svg/);
    assert.match(buttonSource, /query-view-unpin\.svg/);
    assert.match(buttonSource, /type="secondary"/);
    assert.match(buttonSource, /h=\{28\}/);
    assert.match(buttonSource, /w=\{28\}/);
    assert.match(buttonSource, /radius=\{99\}/);
    assert.match(buttonSource, /pinned \? queryViewUnpinIconUrl : queryViewPinIconUrl/);
});

test('reuses the icon action in resource calendar and view management lists', () => {
    for (const source of [resourceCalendarColumnsSource, viewManagementSource]) {
        assert.match(source, /<ViewPinActionButton/);
    }
    assert.match(resourceCalendarPageSource, /sortScheduleViewsWithPinnedFirst/);
    assert.match(resourceCalendarPageSource, /data=\{views\}/);
});

test('keeps both lists on the shared query-view pin API', () => {
    assert.match(queryAdapterSource, /pinQueryView/);
    assert.match(queryAdapterSource, /unpinQueryView/);
    assert.doesNotMatch(queryAdapterSource, /request\.(post|delete)\(`\/api\/query\/views\/\$\{viewId\}\/pin`/);
});
