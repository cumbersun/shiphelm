/**
 * @file src/views/project-space/agentOverlayCreateGuard.test.ts
 * @module project-space
 * @description 项目空间创建入口与 Agent Overlay 折叠行为的跨页面回归测试。
 * @owner miquel-fe, wick-fe
 */
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const projectsSource = readFileSync(
    new URL('./project-manage/table/ProjectSpaceProjectsPage.tsx', import.meta.url),
    'utf8',
);
const bugsSource = readFileSync(
    new URL('./bugs/ProjectSpaceBugsPage.tsx', import.meta.url),
    'utf8',
);
const bugsWorkspaceSource = readFileSync(
    new URL('./bugs/BugsWorkspace.tsx', import.meta.url),
    'utf8',
);

test('project creation keeps the Agent in floating mode while drawers are open', () => {
    assert.match(projectsSource, /const handleOpenDrawer = \(\) => \{\s*collapseToDrawerIfHalfOpen\(\);[\s\S]*?setDrawerOpen\(true\);\s*\};/);
    assert.match(projectsSource, /setDetailOpen\(Boolean\(detailProjectId\) \|\| drawerOpen\);/);
    assert.match(projectsSource, /useEffect\(\(\) => \(\) => \{\s*setDetailOpen\(false\);\s*\}, \[setDetailOpen\]\);/);
    assert.match(projectsSource, /if \(detailProjectId\) collapseToDrawerIfHalfOpen\(\);/);
    assert.match(projectsSource, /open=\{Boolean\(detailProjectId\)\}/);
});

test('BUG create and detail drawers keep the Agent in floating mode while open', () => {
    assert.match(bugsSource, /setDetailOpen\(createOpen \|\| detailOpen\);/);
    assert.match(bugsSource, /const openCreateModal = \(\) => \{\s*collapseToDrawerIfHalfOpen\(\);\s*setCreateOpen\(true\);\s*\};/s);
    assert.match(bugsSource, /if \(detailOpen\) collapseToDrawerIfHalfOpen\(\);/);
    assert.match(bugsSource, /agentDetailOpen=\{createOpen \|\| detailOpen\}/);
    assert.match(bugsWorkspaceSource, /setDetailOpen\(previewRequirementId !== null \|\| agentDetailOpen\)/);
});
