import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const appSource = readFileSync(new URL('../../../App.tsx', import.meta.url), 'utf8');
const bugPageSource = readFileSync(new URL('./ProjectSpaceBugsPage.tsx', import.meta.url), 'utf8');
const bugDrawerSource = readFileSync(new URL('./BugDetailPreviewDrawer.tsx', import.meta.url), 'utf8');
const bugDetailSource = readFileSync(new URL('./ProjectSpaceBugDetailPage.tsx', import.meta.url), 'utf8');
const workspaceSource = readFileSync(new URL('./BugsWorkspace.tsx', import.meta.url), 'utf8');
const requirementBugPanelSource = readFileSync(new URL('../../requirement-lifecycle/RequirementBugPanelV5.tsx', import.meta.url), 'utf8');

test('renders BUG drawer and standalone detail routes', () => {
    assert.match(
        appSource,
        /Route path="bugs" element=\{withRouteSuspense\(<ProjectSpaceBugsPage \/>\)\}/,
    );
    assert.match(
        appSource,
        /Route path="bugs\/:id" element=\{withRouteSuspense\(<ProjectSpaceBugsPage \/>\)\}/,
    );
    assert.match(
        appSource,
        /Route path="bugs\/:id\/detail" element=\{withRouteSuspense\(<ProjectSpaceBugDetailPage \/>\)\}/,
    );
    assert.doesNotMatch(appSource, /ProjectSpaceBugExecutionPage|bugs\/:id\/execute/);
});

test('opens the reusable BUG detail drawer from the route-controlled list page', () => {
    assert.match(bugPageSource, /useParams<\{ id: string \}>\(\)/);
    assert.match(bugPageSource, /<BugDetailPreviewDrawer/);
    assert.match(bugPageSource, /bugId=\{detailBugId\}/);
    assert.match(bugPageSource, /onOpenFullPage=\{handleOpenDetailPage\}/);
    assert.doesNotMatch(bugPageSource, /width=\{detailFullscreen \?/);
    assert.match(bugPageSource, /BUG_DETAIL_FULLSCREEN_PARAM/);
    assert.match(bugPageSource, /buildBugDetailFullPagePath/);

    assert.match(bugDrawerSource, /<RightDrawer/);
    assert.match(bugDrawerSource, /width = BUG_DETAIL_DRAWER_WIDTH/);
    assert.match(bugDrawerSource, /<ProjectSpaceBugDetailPage/);
    assert.match(bugDrawerSource, /embeddedPreview/);
    assert.match(bugDrawerSource, /onClosePreview=\{close\}/);
    // 全屏态落在 URL 上，抽屉宽度随之切换，刷新/分享链接可直接全屏打开
    assert.match(bugDrawerSource, /readBugDetailFullscreen\(searchParams\)/);
    assert.match(bugDrawerSource, /width=\{fullscreen \? 'calc\(100vw - 20px\)' : width\}/);
    assert.match(bugDrawerSource, /onToggleFullscreen=/);
});

test('lets the BUG detail title use the available header width in display and edit states', () => {
    assert.match(
        bugDetailSource,
        /className="min-w-0 flex-1"/,
    );
    assert.doesNotMatch(bugDetailSource, /max-w-\[520px\]/);
});

test('keeps the shared detail-open flag stable while entering a BUG route', () => {
    assert.match(
        bugPageSource,
        /useEffect\(\(\) => \{\s*setDetailOpen\(createOpen \|\| detailOpen\);\s*\}, \[createOpen, detailOpen, setDetailOpen\]\);/,
    );
    assert.match(
        workspaceSource,
        /useEffect\(\(\) => \{\s*setDetailOpen\(previewRequirementId !== null \|\| agentDetailOpen\);\s*\}, \[agentDetailOpen, previewRequirementId, setDetailOpen\]\);/,
    );
    assert.match(
        bugPageSource,
        /useEffect\(\(\) => \(\) => \{\s*setDetailOpen\(false\);\s*\}, \[setDetailOpen\]\);/,
    );
    assert.match(
        workspaceSource,
        /useEffect\(\(\) => \(\) => \{\s*setDetailOpen\(false\);\s*\}, \[setDetailOpen\]\);/,
    );
    assert.match(
        bugDetailSource,
        /setAgentDetailOpen\(embeddedPreview \|\| previewRequirementId !== null\);/,
    );
});

test('preserves list query state in the detail URL and closes with replace navigation', () => {
    const openDetailBlock = workspaceSource.slice(
        workspaceSource.indexOf('const openBugDetail'),
        workspaceSource.indexOf('const initial'),
    );

    assert.match(openDetailBlock, /new URLSearchParams\(location\.search\)/);
    assert.doesNotMatch(openDetailBlock, /new URLSearchParams\(\{ returnTo:/);
    assert.match(openDetailBlock, /navigate\(`\/project-space\/bugs\/\$\{encodeURIComponent\(id\)\}/);
    assert.match(bugPageSource, /safeInternalReturnPath/);
    assert.match(bugPageSource, /navigate\(returnTo, \{ replace: true \}\)/);
    assert.match(bugPageSource, /pathname: '\/project-space\/bugs'/);
    assert.match(bugPageSource, /replace: true/);
});

test('writes requirementId when opening the related requirement drawer from BUG detail', () => {
    assert.match(bugDetailSource, /REQUIREMENT_ID_QUERY_PARAM/);
    assert.match(bugDetailSource, /next\.set\(REQUIREMENT_ID_QUERY_PARAM, requirementId\)/);
    assert.match(bugDetailSource, /readOpenedRequirementId/);
    assert.match(bugDetailSource, /syncRequirementPreviewQuery\(requirementId\)/);
    assert.match(bugDetailSource, /syncRequirementPreviewQuery\(null\)/);
    assert.doesNotMatch(bugDetailSource, /next\.set\('previewId'/);
    assert.doesNotMatch(bugDetailSource, /next\.set\('previewRequirementId'/);
});

test('embedded BUG detail does not treat host requirementId as a nested requirement drawer', () => {
    const bugDetailSource = readFileSync(new URL('./ProjectSpaceBugDetailPage.tsx', import.meta.url), 'utf8');
    assert.match(bugDetailSource, /embeddedPreview \? null : readOpenedRequirementId\(searchParams\)/);
    assert.match(bugDetailSource, /if \(embeddedPreview\) return;/);
});

test('clears requirementId when leaving or switching BUG detail', () => {
    const bugsPageSource = readFileSync(new URL('./ProjectSpaceBugsPage.tsx', import.meta.url), 'utf8');
    assert.match(bugsPageSource, /mergeRequirementDrawerShareSearchParams/);
    assert.match(bugsPageSource, /previewRequirementId: null/);
    assert.match(bugsPageSource, /bugListSearchWithoutRequirement\(location\.search\)/);
    assert.doesNotMatch(bugsPageSource, /readOpenedRequirementId/);
    assert.match(workspaceSource, /mergeRequirementDrawerShareSearchParams\(new URLSearchParams\(location\.search\), \{/);
});

test('opens BUG detail inside the current requirement page', () => {
    const openDetailBlock = requirementBugPanelSource.slice(
        requirementBugPanelSource.indexOf('const openBugDetail'),
        requirementBugPanelSource.indexOf('const openBugFullPage'),
    );

    assert.match(openDetailBlock, /setDetailBugId\(bugId\)/);
    assert.match(openDetailBlock, /syncBugQuery\(bugId\)/);
    assert.doesNotMatch(openDetailBlock, /navigate\(/);
    assert.match(requirementBugPanelSource, /useRequirementBugPreview/);
    assert.match(requirementBugPanelSource, /<BugDetailPreviewDrawer/);
    assert.match(requirementBugPanelSource, /onOpenFullPage=\{openBugFullPage\}/);
});

// BUG-（QC 2026-08-24）：BugDetailPreviewDrawer 底层 RightDrawer 的 removeScrollLock 默认
// false（锁滚动），两处调用都没传，导致 react-remove-scroll 拦截 document 上的 wheel/touch，
// 连带把不在抽屉 DOM 子树内的 Abee 面板也锁死滑不动。RequirementDetailPreviewDrawer 早就传了
// 这个 prop（见 requirementManagementDrawer.test.ts），Bug 侧漏掉了。
test('BUG detail drawer removes the scroll lock so the Abee panel stays scrollable underneath', () => {
    assert.match(bugPageSource, /<BugDetailPreviewDrawer[\s\S]*?removeScrollLock[\s\S]*?\/>/);
    assert.match(requirementBugPanelSource, /<BugDetailPreviewDrawer[\s\S]*?removeScrollLock[\s\S]*?\/>/);
    assert.match(bugDrawerSource, /removeScrollLock=\{removeScrollLock\}/);
});
