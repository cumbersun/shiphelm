import assert from 'node:assert/strict';
import test from 'node:test';
import { readFileSync } from 'node:fs';
import {
    APP_DOCUMENT_TITLE,
    findSidebarItemByKey,
    getPageTitle,
    getSidebarSelectedKey,
    getVisibleSidebarNav,
    REQUIREMENT_MANAGEMENT_MENU_KEY,
    RESOURCE_CALENDAR_MENU_KEY,
    sidebarNav,
    VIEW_MANAGEMENT_MENU_KEY,
} from './navigation.js';

function visibleKeys(isAdmin: boolean, showRoleManagement: boolean, showSystemManagement = showRoleManagement) {
    return getVisibleSidebarNav(isAdmin, { showRoleManagement, showSystemManagement })
        .flatMap((item) => item.children ?? [item])
        .map((item) => item.key);
}

test('space admins see role management without other system administration menus', () => {
    const keys = visibleKeys(false, true);
    assert.ok(keys.includes('/admin/role-management'));
    assert.ok(!keys.includes('/admin/spaces'));
    assert.ok(!keys.includes('/metrics'));
});

test('ordinary users do not see role management', () => {
    assert.ok(!visibleKeys(false, false).includes('/admin/role-management'));
});

test('owners do not see the system management group', () => {
    const navigation = getVisibleSidebarNav(false, {
        showProjectSpaceConfig: true,
        showSystemManagement: false,
        showRoleManagement: false,
    });

    assert.ok(navigation.some((item) => item.key === 'group:space'));
    assert.ok(!navigation.some((item) => item.key === 'group:system'));
});

test('test case management entry sits after bugs and is always visible (aligned with bug/requirement)', () => {
    const spaceItems = sidebarNav.find((item) => item.key === 'group:space')?.children ?? [];
    const bugIndex = spaceItems.findIndex((item) => item.key === '/project-space/bugs');
    assert.equal(spaceItems[bugIndex + 1]?.key, '/test-cases');

    // 灰度已下线：用例管理与 BUG/需求一致，无条件显示——无论是否传能力位、是否超管。
    const regular = getVisibleSidebarNav(false, {})
        .flatMap((item) => item.children ?? [item])
        .map((item) => item.key);
    assert.ok(regular.includes('/test-cases'));
    const admin = getVisibleSidebarNav(true, {})
        .flatMap((item) => item.children ?? [item])
        .map((item) => item.key);
    assert.ok(admin.includes('/test-cases'));

    assert.equal(getSidebarSelectedKey('/test-cases'), '/test-cases');
    assert.equal(getSidebarSelectedKey('/test-cases/sets/set-1'), '/test-cases');
    const testCaseItem = findSidebarItemByKey('/test-cases');
    assert.ok(testCaseItem);
    assert.equal(getPageTitle('/test-cases/sets/set-1'), testCaseItem?.label);
});

const layoutSource = readFileSync(new URL('./Layout.tsx', import.meta.url), 'utf8');
const appSource = readFileSync(new URL('../App.tsx', import.meta.url), 'utf8');
const sidebarMenuItemSource = readFileSync(new URL('../components/sidebar/SidebarMenuItem.tsx', import.meta.url), 'utf8');
const sidebarHeaderSource = readFileSync(new URL('../components/sidebar/SidebarHeader.tsx', import.meta.url), 'utf8');
const sidebarFooterSource = readFileSync(new URL('../components/sidebar/SidebarFooter.tsx', import.meta.url), 'utf8');
const sidebarFooterIconsSource = readFileSync(new URL('../components/sidebar/SidebarFooterIcons.tsx', import.meta.url), 'utf8');
const sidebarNavigationSource = readFileSync(new URL('../components/sidebar/SidebarNavigation.tsx', import.meta.url), 'utf8');
const sidebarSpaceSelectSource = readFileSync(new URL('../components/sidebar/SidebarSpaceSelect.tsx', import.meta.url), 'utf8');
const commandPaletteSource = readFileSync(new URL('../components/command-palette/CommandPalette.tsx', import.meta.url), 'utf8');
const navigationSource = readFileSync(new URL('./navigation.tsx', import.meta.url), 'utf8');

test('uses a valid navigation override instead of the destination pathname', () => {
    assert.equal(
        getSidebarSelectedKey('/project-space/requirements-v2', VIEW_MANAGEMENT_MENU_KEY),
        VIEW_MANAGEMENT_MENU_KEY,
    );
});

test('ignores an unknown navigation override', () => {
    assert.equal(
        getSidebarSelectedKey('/project-space/requirements/REQ-001', '/unknown-menu'),
        REQUIREMENT_MANAGEMENT_MENU_KEY,
    );
});

test('maps both requirement versions and detail routes to the requirement menu', () => {
    assert.equal(
        getSidebarSelectedKey('/project-space/requirements'),
        REQUIREMENT_MANAGEMENT_MENU_KEY,
    );
    assert.equal(
        getSidebarSelectedKey('/project-space/requirements-v2'),
        REQUIREMENT_MANAGEMENT_MENU_KEY,
    );
    assert.equal(
        getSidebarSelectedKey('/project-space/requirements/REQ-001'),
        REQUIREMENT_MANAGEMENT_MENU_KEY,
    );
});

test('maps resource calendar routes to the resource calendar menu', () => {
    assert.equal(
        getSidebarSelectedKey('/project-space/resource-calendar'),
        RESOURCE_CALENDAR_MENU_KEY,
    );
});

test('keeps workbench selected for root and topic routes', () => {
    assert.equal(getSidebarSelectedKey('/'), '/');
    assert.equal(getSidebarSelectedKey('/topics'), '/');
    assert.equal(getSidebarSelectedKey('/topics/thread-1'), '/');
});

test('expanded first-level sidebar items use selectedKey for active styles', () => {
    assert.match(sidebarNavigationSource, /selected=\{selectedKey === item\.key\}/);
    assert.match(sidebarMenuItemSource, /aria-current=\{selected \? 'page' : undefined\}/);
    assert.match(sidebarMenuItemSource, /selected\s*\? 'bg-\[var\(--color-bg-tertiary\)\] text-\[var\(--color-text-text-primary,var\(--app-text\)\)\]'/);
});

test('space selector synchronizes every space-aware route to the URL', () => {
    assert.match(
        layoutSource,
        /currentPath\.startsWith\('\/project-space'\) \|\| currentPath === '\/admin\/role-management'/,
    );
    assert.match(layoutSource, /currentPath === '\/creative\/topics'/);
    assert.match(layoutSource, /currentPath === '\/creative\/topics-statistics'/);
    assert.match(layoutSource, /navigate\(`\$\{currentPath\}\?spaceId=\$\{encodeURIComponent\(spaceId\)\}`\)/);
});

test('sidebar collapse toggle uses the extracted inline icon component', () => {
    // Toggle identity, focus and reversal are covered by SidebarMotion.test.tsx.
    assert.match(sidebarHeaderSource, /<svg viewBox="0 0 16 16"/);
});

test('sidebar footer keeps collapsed and expanded layouts explicit', () => {
    assert.match(sidebarFooterSource, /collapsed \? 'flex w-16 flex-col items-start gap-4 px-4 py-2' : 'flex w-\[200px\] items-center justify-center gap-2 p-2'/);
});

test('capability center follows the SkillHub, AgentHub, MCP, Context Engine order', () => {
    const capabilityItems = sidebarNav.find((item) => item.key === 'group:capability')?.children ?? [];
    const skillHubIndex = capabilityItems.findIndex((item) => item.key === '/skills');
    const agentHubIndex = capabilityItems.findIndex((item) => item.key === '/agent-management');
    const mcpIndex = capabilityItems.findIndex((item) => item.key === '/agent-mcp');
    const contextEngineIndex = capabilityItems.findIndex((item) => item.key === '/knowledge-bases');

    assert.equal(agentHubIndex, skillHubIndex + 1);
    assert.equal(capabilityItems[agentHubIndex]?.label, 'AgentHub');
    assert.equal(getSidebarSelectedKey('/agent-management'), '/agent-management');
    assert.equal(mcpIndex, agentHubIndex + 1);
    assert.equal(capabilityItems[mcpIndex]?.label, 'MCP');
    assert.equal(getSidebarSelectedKey('/agent-mcp'), '/agent-mcp');
    assert.equal(contextEngineIndex, mcpIndex + 1);
    assert.equal(capabilityItems[contextEngineIndex]?.label, '上下文引擎');
    assert.equal(capabilityItems.findIndex((item) => item.key === '/mcp'), -1);
    assert.doesNotMatch(sidebarFooterSource, /SidebarMcpIcon|onOpenMcpCenter|Codrive MCP|>\s*MCP\s*</i);
    assert.match(navigationSource, /const iconAgentMcp: ReactNode = iconWrap\(\s*<SidebarMcpIcon \/>/);
    assert.doesNotMatch(navigationSource, /iconMcp|MCP&Skill配置/);
    assert.match(sidebarFooterIconsSource, /viewBox="0 0 195 195"/);
    assert.match(sidebarFooterIconsSource, /M25 97\.8528L92\.8823 29\.9706/);
});

test('sidebar portal overlays share the global navigation layer', () => {
    assert.match(sidebarNavigationSource, /styles=\{\{ content: \{ zIndex: APP_OVERLAY_Z_INDEX\.globalNavigation \} \}\}/);
    assert.match(sidebarFooterSource, /<Popover[\s\S]*?zIndex=\{APP_OVERLAY_Z_INDEX\.globalNavigation\}/);
    assert.match(sidebarSpaceSelectSource, /zIndex=\{APP_OVERLAY_Z_INDEX\.globalNavigation\}[\s\S]*?noDefaultCheckIcon/);
    assert.doesNotMatch(`${sidebarNavigationSource}\n${sidebarFooterSource}\n${sidebarSpaceSelectSource}`, /!z-50/);
});

test('global command palette ignores ordinary dialogs, respects blocking confirmations, and listens during capture', () => {
    assert.doesNotMatch(layoutSource, /document\.querySelector\('\[role="dialog"\], \[aria-modal="true"\]'\)/);
    assert.match(layoutSource, /const openCommandPalette = \(\) => \{\s*if \(hasBlockingCommandPaletteDialog\(\)\) return;\s*setCommandPaletteOpen\(true\);\s*\}/);
    assert.match(layoutSource, /window\.addEventListener\('keydown', handleCommandShortcut, \{ capture: true \}\)/);
    assert.match(layoutSource, /window\.removeEventListener\('keydown', handleCommandShortcut, \{ capture: true \}\)/);
    assert.match(commandPaletteSource, /zIndex=\{APP_OVERLAY_Z_INDEX\.commandPalette\}/);
});

test('document titles follow sidebar labels and keep special-route overrides', () => {
    assert.equal(getPageTitle('/project-space/requirements'), '需求管理');
    assert.equal(getPageTitle('/project-space/requirements-v2'), '需求管理');
    assert.equal(getPageTitle('/project-space/requirements/REQ-001'), '需求管理');
    assert.equal(getPageTitle('/project-space/projects'), '项目管理');
    assert.equal(getPageTitle('/project-space/space-management'), '空间配置');
    assert.equal(getPageTitle('/project-space/view-management'), '视图管理');
    assert.equal(getPageTitle('/'), '工作台');
    assert.equal(getPageTitle('/release-dashboard'), '发布看板');
    assert.equal(getPageTitle('/create'), '创建需求');
    assert.equal(getPageTitle('/board/REQ-001'), '需求看板');
    assert.equal(getPageTitle('/login'), APP_DOCUMENT_TITLE);
    assert.equal(getPageTitle('/members'), APP_DOCUMENT_TITLE);
    assert.equal(getPageTitle('/settings'), APP_DOCUMENT_TITLE);
    assert.equal(getPageTitle('/unknown-route'), APP_DOCUMENT_TITLE);
    assert.doesNotMatch(appSource, /PlaceholderPage|placeholderRoutes/);
});

test('syncs the browser tab title from the current route', () => {
    assert.match(appSource, /function DocumentTitle\(\)/);
    assert.match(appSource, /setDocumentTitle\(getPageTitle\(location\.pathname\)\)/);
    assert.match(appSource, /<DocumentTitle \/>/);
});

test('full-page requirement headers override the tab title from live entity data', () => {
    const boardSource = readFileSync(
        new URL('./requirement-lifecycle/BoardPageV5.tsx', import.meta.url),
        'utf8',
    );
    const executionSource = readFileSync(
        new URL('./requirement-lifecycle/work-item-execution-v5/WorkItemExecutionViewV5.tsx', import.meta.url),
        'utf8',
    );
    assert.match(navigationSource, /export function useDocumentTitle\(title\?: string \| null\)/);
    assert.match(boardSource, /useDocumentTitle\(embeddedPreview \? null : req\?\.title\)/);
    assert.match(
        executionSource,
        /useDocumentTitle\(embeddedPreview \? null : \(workItem\?\.title \|\| workItem\?\.nodeTitle \|\| requirement\.title\)\)/,
    );
});
