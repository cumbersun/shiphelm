/**
 * @file src/components/advanced-entity/viewManagementTree.test.ts
 * @module query-views
 * @description 视图管理测试。
 * @owner hankin
 */
import assert from 'node:assert/strict';
import test from 'node:test';
import { viewTreeGuides, buildViewTreeRows, paginateViewTreeRows, searchViewRows, favoriteFolderPaths, favoriteState, visibleManagementViews, viewFolderOptions } from './viewManagementTree';
import type { ViewFolder } from '@/api/queryViewManagementApi';
import { defaultViewSettings } from '@/api/queryViewManagementDefaults';
import type { EntityView } from './advancedEntityTypes';
const folders: ViewFolder[] = [
    { id: 'root', name: '平台', businessId: 'b', parentId: '', spaceId: 's', canMaintain: true },
    { id: 'child', name: '迭代', businessId: 'b', parentId: 'root', spaceId: 's', canMaintain: true },
    { id: 'empty', name: '空目录', businessId: 'b', parentId: 'root', spaceId: 's', canMaintain: true },
];
const view = (id: string, owner = 'me', createdAt = 1): EntityView => ({ id, name: id, entity: 'requirements', ownerUserId: owner, createdAt, config: {}, visibility: 'space', management: { ...defaultViewSettings(), folderId: 'child' } });
test('every favorite is independent of ancestor folder state', () => {
    const favorites = [{ kind: 'folder' as const, id: 'root' }, { kind: 'view' as const, id: 'one' }];
    assert.deepEqual(favoriteState('view', 'one', folders, favorites, 'child'), { active: true, direct: true, inherited: false });
    assert.equal(favoriteState('view', 'two', folders, favorites, 'child').active, false);
    assert.equal(favoriteState('folder', 'child', folders, favorites).active, false);
    assert.equal(favoriteState('view', 'one', folders, favorites.slice(1), 'child').active, true);
});
test('main tabs combine name, type and scope without exposing other creators in mine', () => {
    const views = [view('ALPHA', 'me', 2), view('beta', 'other', 3)];
    assert.deepEqual(visibleManagementViews(views, folders, [], 'created', 'me', '', 'all', 'all').map((v) => v.id), ['ALPHA']);
    assert.deepEqual(visibleManagementViews(views, folders, [], 'all', 'me', 'alpha', 'all', 'all').map((v) => v.id), ['ALPHA']);
    assert.equal(visibleManagementViews(views, folders, [], 'created', undefined, '', 'all', 'all').length, 0);
    assert.equal(visibleManagementViews(views, folders, [], 'all', 'me', '', 'bugs', 'all').length, 0);
    assert.deepEqual(visibleManagementViews(views, folders, [{ kind: 'view', id: 'beta' }, { kind: 'view', id: 'ALPHA' }], 'favorites', 'me', '', 'all', 'all').map((v) => v.id), ['beta', 'ALPHA']);
});
test('view pagination retains ancestors, excludes siblings from other pages and respects collapse', () => {
    const views = [view('one'), view('two')];
    assert.deepEqual(buildViewTreeRows(folders, views, [views[0]], new Set(['root']), false, false).map((r) => r.id), ['folder:root']);
    const expanded = buildViewTreeRows(folders, views, [views[0]], new Set(['root']), true, false);
    assert.deepEqual(expanded.map((r) => r.id), ['folder:root', 'folder:child', 'one']);
    assert.equal(expanded[0].kind === 'folder' && expanded[0].count, 2);
    assert.deepEqual(viewFolderOptions(folders).map((f) => f.label), ['平台', '平台 / 迭代', '平台 / 空目录']);
});
test('unfiled legacy views remain accessible and empty folders appear on the all tab', () => {
    const unfiled = { ...view('legacy'), management: undefined };
    const rows = buildViewTreeRows(folders, [unfiled], [unfiled], new Set(), false, true);
    assert.ok(rows.some((r) => r.id === 'folder:empty'));
    assert.ok(!rows.some((r) => r.id === 'folder:unfiled'));
    assert.equal(rows.find(row => row.id === 'legacy')?.depth, 0);
    assert.ok(rows.some((r) => r.id === 'legacy'));
});

test('an empty favorited folder remains visible with its parent path so it can be unfavorited', () => {
    const retained = favoriteFolderPaths(folders, [{ kind: 'folder', id: 'empty' }]);
    assert.deepEqual(buildViewTreeRows(folders, [], [], new Set(), true, false, retained).map((r) => r.id), ['folder:root', 'folder:empty']);
});

test('favorite folders keep context paths without re-favoriting removed descendant views', () => {
    const favorites = [{ kind: 'folder' as const, id: 'root' }, { kind: 'folder' as const, id: 'child' }, { kind: 'view' as const, id: 'two' }];
    assert.equal(favoriteState('view', 'one', folders, favorites, 'child').active, false);
    assert.equal(favoriteState('view', 'two', folders, favorites, 'child').active, true);
    assert.deepEqual(visibleManagementViews([view('one'), view('two')], folders, favorites, 'favorites', 'me', '', 'all', 'all').map(v => v.id), ['two']);
});

test('view ownership and counts use the visible views rather than folder scope', () => {
    const privateView: EntityView = { ...view('private'), visibility: 'private', management: { ...defaultViewSettings(), ownership: 'personal', folderId: 'child' } };
    assert.deepEqual(visibleManagementViews([privateView], folders, [], 'all', 'me', '', 'all', 'personal').map(item => item.id), ['private']);
    const rows = buildViewTreeRows(folders, [privateView], [privateView], new Set(), false, true);
    const root = rows.find(row => row.kind === 'folder' && row.folder.id === 'root');
    assert.equal(root?.kind === 'folder' ? root.count : undefined, 1);
});

test('ordinary members may choose space directories without maintaining them', () => {
    const options = viewFolderOptions(folders.map(folder => ({ ...folder, scope: 'space', canMaintain: false, canCreateChild: false })));
    assert.equal(options.length, folders.length);
    assert.ok(options.every(option => option.disabled === false));
});

test('root pagination includes empty folders, unfiled and the complete descendant tree', () => {
    const extra = { ...folders[0], id: 'extra', name: '空根目录' };
    const views = Array.from({ length: 31 }, (_, i) => view(`view-${i}`));
    const unfiled = { ...view('legacy'), management: undefined };
    const rows = buildViewTreeRows([...folders, extra], [...views, unfiled], [...views, unfiled], new Set(), false, true);
    const first = paginateViewTreeRows(rows, 1, 1);
    assert.equal(first.filter(row => row.kind === 'view').length, 31);
    assert.ok(first.some(row => row.id === 'folder:empty'));
    assert.deepEqual(paginateViewTreeRows(rows, 2, 1).map(row => row.id), ['folder:extra']);
    assert.deepEqual(paginateViewTreeRows(rows, 3, 1).map(row => row.id), ['legacy']);
    const collapsed = buildViewTreeRows([...folders, extra], [...views, unfiled], [...views, unfiled], new Set(['root']), false, true);
    assert.deepEqual(paginateViewTreeRows(collapsed, 2, 1).map(row => row.id), ['folder:extra']);
});
test('search results are flat with full paths and legacy fallback', () => {
    const rows = searchViewRows(folders, [view('one'), { ...view('legacy'), management: undefined }]);
    assert.deepEqual(rows.map(row => row.kind === 'view' && [row.view.id, row.depth, row.folderPath]), [['one', 0, '平台 / 迭代'], ['legacy', 0, undefined]]);
});

test('standalone views paginate individually after root folders without a synthetic folder', () => {
    const views = Array.from({ length: 25 }, (_, i) => ({ ...view(`legacy-${i}`), management: undefined }));
    const rows = buildViewTreeRows([], views, views, new Set(), false, true);
    assert.ok(rows.every(row => row.kind === 'view' && row.depth === 0));
    assert.equal(paginateViewTreeRows(rows, 1, 20).length, 20);
    assert.deepEqual(paginateViewTreeRows(rows, 2, 20).map(row => row.id), views.slice(20).map(view => view.id));
});

test('path-only folders preserve tree and search context but cannot be selected for archiving', () => {
    const paths = folders.slice(0, 2).map(folder => ({ ...folder, displayOnly: true, canMaintain: false, canCreateChild: false }));
    const shared = view('shared', 'other');
    const rows = buildViewTreeRows(paths, [shared], [shared], new Set(), false, true);
    assert.deepEqual(rows.map(row => row.id), ['folder:root', 'folder:child', 'shared']);
    assert.deepEqual(rows.filter(row => row.kind === 'folder').map(row => row.count), [1, 1]);
    const match = searchViewRows(paths, [shared])[0];
    assert.equal(match.kind === 'view' && match.folderPath, '平台 / 迭代');
    assert.ok(viewFolderOptions(paths).every(option => option.disabled));
    assert.equal(buildViewTreeRows([], [shared], [shared], new Set(), false, true)[0].depth, 0);
});

test('tree guides stop at the last visible sibling and do not cross root folders', () => {
    const rows = [0, 1, 2, 2, 1, 2, 0].map(depth => ({ depth }));
    assert.deepEqual(viewTreeGuides(rows), [[], [true], [true, true], [true, false], [false], [false, false], []]);
});
