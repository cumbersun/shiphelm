/**
 * @file src/components/advanced-entity/advancedEntityListLayout.test.ts
 * @module advanced-entity
 * @description 高级实体列表与项目列表共享布局约束的源码回归测试。
 * @owner black-fe, wick-fe
 */
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const css = readFileSync(new URL('../../index.css', import.meta.url), 'utf8');
const source = readFileSync(new URL('./AdvancedEntityListPage.tsx', import.meta.url), 'utf8');
const queryViewDetailSource = readFileSync(
    new URL('../../views/project-space/QueryViewDetailPage.tsx', import.meta.url),
    'utf8',
);
const bugWorkspaceSource = readFileSync(
    new URL('../../views/project-space/bugs/BugsWorkspace.tsx', import.meta.url),
    'utf8',
);
const projectListSource = readFileSync(
    new URL('../../views/project-space/project-manage/table/ProjectSpaceProjectsPage.tsx', import.meta.url),
    'utf8',
);

test('lets the advanced entity table body fill the available flex height', () => {
    assert.match(
        css,
        /\.advanced-entity-list-table \.ant-table-body\s*\{[^}]*max-height:\s*none\s*!important;[^}]*flex:\s*1 1 auto;/s,
    );
});

test('prevents the advanced entity table header from being squeezed by the flex body', () => {
    assert.match(
        css,
        /\.advanced-entity-list-table \.ant-table-header\s*\{[^}]*flex:\s*0 0 auto;/s,
    );
});

test('keeps grouped wide tables inside the requirement list surface', () => {
    assert.match(
        source,
        /className="advanced-entity-list-table-spin relative flex min-h-0 min-w-0 max-w-full flex-1 flex-col overflow-hidden"/,
    );
    assert.match(
        css,
        /\.advanced-entity-list-table-spin,[\s\S]*?\.advanced-entity-list-table \.ant-table-container\s*\{[^}]*min-width:\s*0;[^}]*max-width:\s*100%;[^}]*overflow:\s*hidden;/s,
    );
    assert.match(
        css,
        /\.advanced-entity-list-table \.ant-table-body\s*\{[^}]*width:\s*100%;[^}]*max-width:\s*100%;[^}]*overflow:\s*auto\s*!important;/s,
    );
});

test('keeps the fixed-column shadow continuous across grouped rows', () => {
    assert.match(
        source,
        /'--advanced-entity-fixed-start-width': `\$\{fixedStartWidth\}px`/,
    );
    assert.match(
        css,
        /\.advanced-entity-list-table \.ant-table-tbody > tr > td\[colspan\]\.ant-table-cell-fix-start-shadow::after\s*\{[^}]*display:\s*none\s*!important;/s,
    );
    assert.match(
        css,
        /\.advanced-entity-list-table \.ant-table\.ant-table-fix-start-shadow-show > \.ant-table-container::before\s*\{[^}]*display:\s*block\s*!important;[^}]*inset-inline-start:\s*var\(--advanced-entity-fixed-start-width\)\s*!important;[^}]*box-shadow:\s*inset 10px 0 8px -8px/s,
    );
});

test('keeps the project table header outer corners at 4px', () => {
    assert.match(
        css,
        /\.project-list-table \.ant-table-thead > tr:first-child > th:first-child\s*\{[^}]*border-radius:\s*4px 0 0 4px\s*!important;/s,
    );
    assert.match(
        css,
        /\.project-list-table \.ant-table-thead > tr:first-child > th:last-child\s*\{[^}]*border-radius:\s*0 4px 4px 0\s*!important;/s,
    );
});

test('keeps project and requirement table headers at 28px', () => {
    assert.match(
        css,
        /\.project-list-table \.ant-table-thead > tr > th,\s*html body \.advanced-entity-list-table \.ant-table-thead > tr > th\s*\{[^}]*height:\s*28px\s*!important;[^}]*padding-top:\s*0\s*!important;[^}]*padding-bottom:\s*0\s*!important;/s,
    );
});

test('keeps the table height independent from view-switch render timing', () => {
    assert.match(source, /y:\s*'100%'/);
    assert.doesNotMatch(source, /tableScrollY|setTableScrollY|ResizeObserver/);
});

test('keeps the query view detail table container in the table flex chain', () => {
    assert.match(
        queryViewDetailSource,
        /className="query-view-detail-table !flex !h-full !min-h-0 !flex-1 !flex-col/,
    );
    assert.match(queryViewDetailSource, /bodyClassName="!min-h-0 !flex-1 !overflow-auto"/);
    assert.match(queryViewDetailSource, /<DataTable/);
});

test('debounces keyword queries while keeping the search input responsive', () => {
    assert.match(source, /const search = useEntitySearch\(\)/);
    assert.match(source, /config: queryConfig/);
    assert.match(source, /&& search\.ready/);
    assert.match(source, /value=\{keyword\}/);
    assert.match(source, /config\.entity === 'requirements' \? '搜索需求名称 \/ 编号' : '搜索标题 \/ 编号'/);
    assert.doesNotMatch(source, /按编号 \/ 标题查找/);
    assert.match(
        queryViewDetailSource,
        /const debouncedKeyword = useDebounce\(keyword, \{ wait: 300 \}\)/,
    );
    assert.match(queryViewDetailSource, /value=\{keyword\}/);
    assert.match(queryViewDetailSource, /config: queryConfig/);
    assert.match(
        bugWorkspaceSource,
        /const debouncedKeyword = useDebounce\(keyword, \{ wait: 300 \}\)/,
    );
    assert.match(
        bugWorkspaceSource,
        /\{ quick: 'all', keyword: debouncedKeyword, advanced, currentUserId \}/,
    );
    assert.match(
        projectListSource,
        /const debouncedProjectKeyword = useDebounce\(projectKeyword, \{ wait: 300 \}\)/,
    );
    assert.match(
        projectListSource,
        /keyword: debouncedProjectKeyword\.trim\(\) \|\| undefined/,
    );
});

test('keeps toolbar title searches out of saved views while preserving filter-popup conditions', () => {
    assert.match(source, /config: omitEntityViewKeyword\(draftConfig\)/);
    assert.match(
        projectListSource,
        /saveConfigPatch=\{\{\s*columns: projectColumnConfig,\s*\}\}/,
    );
    assert.match(
        bugWorkspaceSource,
        /saveConfigPatch: \{\s*columns: bugColumnConfig,\s*\}/,
    );
});

test('allows a cancelled debounced query key to be requested again', () => {
    assert.match(
        source,
        /cancelled = true;\s*if \(lastStartedQueryKeyRef\.current === queryKey\) \{\s*lastStartedQueryKeyRef\.current = undefined;/s,
    );
});
