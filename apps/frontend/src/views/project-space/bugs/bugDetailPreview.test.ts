import assert from 'node:assert/strict';
import test from 'node:test';
import {
    BUG_DETAIL_DRAWER_WIDTH,
    BUG_DETAIL_FULLSCREEN_PARAM,
    buildBugDetailFullPagePath,
    mergeBugDetailFullscreenParams,
    readBugDetailFullscreen,
} from './bugDetailPreview';

test('scopes the BUG fullscreen flag with a bug prefix', () => {
    // 需求抽屉与 BUG 抽屉会同时出现在一个 URL 上，参数必须各自带前缀
    assert.equal(BUG_DETAIL_FULLSCREEN_PARAM, 'bugFullscreen');
    assert.equal(readBugDetailFullscreen(new URLSearchParams('bugFullscreen=1')), true);
    assert.equal(readBugDetailFullscreen(new URLSearchParams('requirementFullscreen=1')), false);
    assert.equal(
        mergeBugDetailFullscreenParams(new URLSearchParams('spaceId=s1'), true).toString(),
        'spaceId=s1&bugFullscreen=1',
    );
    assert.equal(
        mergeBugDetailFullscreenParams(new URLSearchParams('spaceId=s1&bugFullscreen=1'), false).toString(),
        'spaceId=s1',
    );
});

test('uses the standard BUG detail drawer width', () => {
    assert.equal(BUG_DETAIL_DRAWER_WIDTH, 'min(max(960px, 65vw), calc(100vw - 48px))');
});

test('builds a standalone BUG detail path and preserves list state', () => {
    assert.equal(
        buildBugDetailFullPagePath(
            'bug/1',
            new URLSearchParams('spaceId=space-1&viewId=all&page=2&bugFullscreen=1'),
        ),
        '/project-space/bugs/bug%2F1/detail?spaceId=space-1&viewId=all&page=2&returnTo=%2Fproject-space%2Fbugs%3FspaceId%3Dspace-1%26viewId%3Dall%26page%3D2',
    );
});

test('keeps an existing internal return target', () => {
    assert.equal(
        buildBugDetailFullPagePath(
            'bug-1',
            new URLSearchParams('spaceId=space-1&returnTo=%2F%3FrestoreWorkbench%3D1'),
        ),
        '/project-space/bugs/bug-1/detail?spaceId=space-1&returnTo=%2F%3FrestoreWorkbench%3D1',
    );
});

