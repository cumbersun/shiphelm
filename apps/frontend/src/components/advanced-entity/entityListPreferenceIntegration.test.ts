/**
 * @file src/components/advanced-entity/entityListPreferenceIntegration.test.ts
 * @module advanced-entity
 * @description 实体列表偏好设置在需求、项目与 BUG 页面中的集成回归测试。
 * @owner black-fe, wick-fe
 */
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const listPageSource = readFileSync(new URL('./AdvancedEntityListPage.tsx', import.meta.url), 'utf8');
const legacyToolbarSource = readFileSync(new URL('./LegacyEntityViewToolbar.tsx', import.meta.url), 'utf8');
const requirementConfigSource = readFileSync(
    new URL('../../views/project-space/requirementManagementConfig.tsx', import.meta.url),
    'utf8',
);
const projectPageSource = readFileSync(
    new URL('../../views/project-space/project-manage/table/ProjectSpaceProjectsPage.tsx', import.meta.url),
    'utf8',
);
const bugWorkspaceSource = readFileSync(
    new URL('../../views/project-space/bugs/BugsWorkspace.tsx', import.meta.url),
    'utf8',
);

test('enables local list preferences for requirement, project and bug lists', () => {
    assert.match(requirementConfigSource, /persistTemporaryFilters: true/);
    assert.match(projectPageSource, /<LegacyEntityViewToolbar[\s\S]*?persistTemporaryFilters/);
    assert.match(bugWorkspaceSource, /saveEntityListPreferences\(bugListPreferenceContext/);
    assert.match(legacyToolbarSource, /persistTemporaryFilters = false/);
});

test('persists filter, sort, grouping, columns and page size without caching the current page', () => {
    assert.match(listPageSource, /saveEntityListPreferences[\s\S]*?filter:[\s\S]*?sort:[\s\S]*?groupBy:[\s\S]*?columns:[\s\S]*?pageSize:/);
    assert.match(legacyToolbarSource, /saveEntityListPreferences[\s\S]*?filter:/);
    assert.match(legacyToolbarSource, /saveEntityListPreferences[\s\S]*?sort:/);
    assert.match(legacyToolbarSource, /saveEntityListPreferences[\s\S]*?groupBy:/);
    assert.match(projectPageSource, /saveEntityListPreferences\(projectListPreferenceContext, \{ columns \}\)/);
    assert.match(projectPageSource, /saveEntityListPreferences\(projectListPreferenceContext, \{[\s\S]*?pageSize: nextPageSize/);
    assert.match(bugWorkspaceSource, /saveEntityListPreferences\(bugListPreferenceContext, \{ columns \}\)/);
    assert.match(bugWorkspaceSource, /saveEntityListPreferences\(bugListPreferenceContext, \{[\s\S]*?pageSize: nextPageSize/);
    assert.doesNotMatch(listPageSource, /saveEntityListPreferences[\s\S]{0,240}?\bpage:/);
});

test('loads preferences through the Schema compatibility boundary', () => {
    for (const source of [listPageSource, legacyToolbarSource, projectPageSource, bugWorkspaceSource]) {
        assert.match(source, /loadEntityListPreferences/);
        assert.match(source, /fields:/);
        assert.match(source, /columns:/);
    }
    assert.match(listPageSource, /setFilterDraft\(nextDraftConfig\.filter\)/);
});
