import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const listSource = readFileSync(
    new URL('../../components/advanced-entity/AdvancedEntityListPage.tsx', import.meta.url),
    'utf8',
);
const pageSource = readFileSync(new URL('./RequirementManagementPageV5.tsx', import.meta.url), 'utf8');
const drawerSource = readFileSync(
    new URL('../requirement-lifecycle/RequirementDetailPreviewDrawer.tsx', import.meta.url),
    'utf8',
);
const previewSource = readFileSync(
    new URL('../requirement-lifecycle/requirementDetailPreview.ts', import.meta.url),
    'utf8',
);
const boardSource = readFileSync(
    new URL('../requirement-lifecycle/BoardPageV5.tsx', import.meta.url),
    'utf8',
);

test('locks the Agent to floating mode before opening a requirement preview or create drawer', () => {
    assert.match(listSource, /onRowClick\?: \(row: Row, rows: Row\[\]\) => void/);
    assert.match(listSource, /if \(onRowClick\) \{\s*onRowClick\(row, data\?\.list \?\? \[\]\);\s*return;/s);
    assert.match(pageSource, /resolveRequirementDetailPreviewAction\(\{[\s\S]*?requirementId: row\.id[\s\S]*?openDrawer: \(\) => \{[\s\S]*?setDetailOpen\(true\);[\s\S]*?setPreviewRequirementIds\(rows\.map\(\(item\) => item\.id\)\);[\s\S]*?setPreviewRequirementId\(row\.id\);/s);
    assert.match(pageSource, /onClick=\{\(\) => \{\s*collapseToDrawerIfHalfOpen\(\);\s*setCreateDrawerOpen\(true\);\s*\}\}/s);
    assert.match(pageSource, /setDetailOpen\(previewRequirementId !== null \|\| createDrawerOpen\);/);
    assert.match(pageSource, /return \(\) => setDetailOpen\(false\);/);
});

test('opens the same create drawer when Cmd+K routes through the create query', () => {
    assert.match(pageSource, /searchParams\.get\('create'\) !== '1'/);
    assert.match(pageSource, /collapseToDrawerIfHalfOpen\(\);\s*setCreateDrawerOpen\(true\);/s);
    assert.match(pageSource, /next\.delete\('create'\);\s*setSearchParams\(next, \{ replace: true \}\);/s);
});

test('opens requirement detail in the V5 RightDrawer with BoardPageV5', () => {
    assert.match(pageSource, /<RequirementDetailPreviewDrawer/);
    assert.match(pageSource, /requirementId=\{previewRequirementId\}/);
    assert.match(pageSource, /readRequirementDrawerShareParams/);
    assert.match(pageSource, /mergeRequirementDrawerShareSearchParams/);
    assert.match(pageSource, /initialWorkItemId=\{drawerShare\.workItemId \?\? undefined\}/);
    assert.match(drawerSource, /<BoardPageV5[\s\S]*?embeddedPreview/);
    assert.match(drawerSource, /key=\{requirementId\}/);
    assert.match(drawerSource, /closeOnClickOutside=\{false\}/);
    assert.match(drawerSource, /withOverlay=\{false\}/);
    assert.match(drawerSource, /width = REQUIREMENT_DETAIL_PREVIEW_DRAWER_WIDTH/);
    assert.match(drawerSource, /minWidth=\{`\$\{REQUIREMENT_DETAIL_PREVIEW_DRAWER_MIN_WIDTH\}px`\}/);
    assert.match(drawerSource, /removeScrollLock/);
    assert.match(drawerSource, /min-w-\[960px\]/);
    assert.match(previewSource, /max\(960px, min\(max\(960px, 65vw\), calc\(100vw - 48px\)\)\)/);
    assert.match(previewSource, /REQUIREMENT_DETAIL_PREVIEW_DRAWER_MIN_WIDTH = 960/);
    assert.match(previewSource, /REQUIREMENT_DETAIL_PREVIEW_FULLSCREEN_BREAKPOINT = 1160/);
    assert.match(previewSource, /REQUIREMENT_ID_QUERY_PARAM = 'requirementId'/);
    assert.match(previewSource, /REQUIREMENT_PREVIEW_ID_PARAM = 'previewRequirementId'/);
    assert.match(previewSource, /REQUIREMENT_PREVIEW_WORK_ITEM_ID_PARAM = 'workItemId'/);
    assert.match(previewSource, /buildRequirementWorkItemExecutionPath/);
});

test('restores previous and next requirement controls beside the drawer', () => {
    assert.match(drawerSource, /aria-label="上一条需求"[\s\S]*?disabled=\{prevDisabled\}[\s\S]*?<NavTriangle direction="up"/);
    assert.match(drawerSource, /onRequirementIdChange\?\.\(requirementIds\[previewIndex - 1\]\)/);
    assert.match(drawerSource, /aria-label="下一条需求"[\s\S]*?disabled=\{nextDisabled\}[\s\S]*?<NavTriangle direction="down"/);
    assert.match(drawerSource, /onRequirementIdChange\?\.\(requirementIds\[previewIndex \+ 1\]\)/);
    assert.match(drawerSource, /flex w-7 flex-col overflow-hidden rounded-full/);
});

test('embedded task open writes workItemId without previewRequirementId', () => {
    assert.match(boardSource, /mergeRequirementDrawerShareSearchParams\(searchParams, \{/);
    assert.doesNotMatch(boardSource, /nextSearchParams\.set\(REQUIREMENT_PREVIEW_ID_PARAM/);
});

test('drives the requirement drawer fullscreen state from the URL', () => {
    // 全屏态落在 requirementFullscreen 上，刷新/分享链接可直接以全屏打开
    assert.match(drawerSource, /readRequirementFullscreen\(searchParams\)/);
    assert.match(drawerSource, /width=\{fullscreen \? '100vw' : width\}/);
    assert.match(drawerSource, /onToggleFullscreen=/);
    assert.match(previewSource, /REQUIREMENT_FULLSCREEN_PARAM = 'requirementFullscreen'/);
    // 两处全屏按钮（需求 header + 任务执行 header）都切换抽屉全屏，而不是跳转整页
    assert.match(boardSource, /const fullscreenExpanded = Boolean\(onToggleFullscreen\) && fullscreen;/);
    assert.equal(
        boardSource.match(/title=\{fullscreenExpanded \? '取消全屏' : '全屏'\}/g)?.length,
        2,
    );
    assert.doesNotMatch(boardSource, /<Tooltip title="全屏" placement="bottom">/);
});
