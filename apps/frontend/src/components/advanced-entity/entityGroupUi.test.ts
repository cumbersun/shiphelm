/**
 * @file src/components/advanced-entity/entityGroupUi.test.ts
 * @module advanced-entity
 * @description 分组列表 UI 在项目、需求、BUG 与查询视图中的集成回归测试。
 * @owner black-fe, miquel-fe, wick-fe
 */
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const groupRowsSource = readFileSync(new URL('./EntityGroupRows.tsx', import.meta.url), 'utf8');
const advancedListSource = readFileSync(new URL('./AdvancedEntityListPage.tsx', import.meta.url), 'utf8');
const projectListSource = readFileSync(new URL('../../views/project-space/project-manage/table/ProjectSpaceProjectsPage.tsx', import.meta.url), 'utf8');
const bugListSource = readFileSync(new URL('../../views/project-space/bugs/BugsWorkspace.tsx', import.meta.url), 'utf8');
const queryViewSource = readFileSync(new URL('../../views/project-space/QueryViewDetailPage.tsx', import.meta.url), 'utf8');

test('loads the next cursor page only after an explicit user action', () => {
    assert.doesNotMatch(groupRowsSource, /IntersectionObserver/);
    assert.doesNotMatch(groupRowsSource, /sentinelRef/);
    assert.match(groupRowsSource, /state\.hasMore \|\| isLoadingMore/);
    assert.match(groupRowsSource, /if \(!shouldRenderEntityGroupLoadStatus\(state\)\) return null/);
    assert.match(groupRowsSource, /style=\{showLoadMore \? undefined : \{ paddingInlineStart: 8 \+ depth \* 16 \}\}/);
    assert.match(groupRowsSource, /data-group-load-status="viewport-centered"/);
    assert.match(groupRowsSource, /type="text"[\s\S]*c="var\(--app-accent\)"[\s\S]*loading=\{isLoadingMore\}[\s\S]*继续加载/);
    assert.doesNotMatch(groupRowsSource, /type="secondary"[\s\S]*继续加载/);
    assert.doesNotMatch(groupRowsSource, /已加载全部/);
});

// 面板的字段搜索、计数、嵌套 Esc、自定义触发器与层级操作由
// RequirementGroupPopover.test.tsx 进行真实 DOM 交互验证，不再匹配旧面板源码。

test('keeps group titles fixed and indents grouped content across every list', () => {
    assert.match(groupRowsSource, /stickyOffset = 10/);
    assert.match(groupRowsSource, /className="sticky z-\[4\][^"]*w-fit max-w-full/);
    assert.match(groupRowsSource, /style=\{\{ left: stickyOffset, paddingInlineStart: 8 \+ node\.depth \* 16 \}\}/);
    assert.match(groupRowsSource, /data-entity-group-header="true"/);
    assert.doesNotMatch(groupRowsSource, /className="[^"]*min-h-8 w-full cursor-pointer/);
    assert.match(bugListSource, /stickyOffset=\{8\}/);
    assert.match(queryViewSource, /stickyOffset=\{8\}/);
    assert.match(groupRowsSource, /paddingInlineStart: 8 \+ groupDepth \* 16/);
    assert.match(groupRowsSource, /data-entity-group-content="true"/);
    for (const source of [advancedListSource, projectListSource, bugListSource, queryViewSource]) {
        assert.match(source, /<EntityGroupContent depth=/);
    }
    assert.match(advancedListSource, /if \(columnIndex > 0\) return content/);
    assert.match(advancedListSource, /if \(!cursorList\.grouped\) return primaryContent/);
    assert.match(projectListSource, /if \(projectGroupBy\.length === 0 \|\| columnIndex > 0\) return content/);
    assert.match(bugListSource, /if \(bugGroupBy\.length === 0 \|\| columnIndex > 0\) return content/);
    assert.match(queryViewSource, /if \(queryGroupBy\.length > 0 && columnIndex === 0\)/);
});

test('uses distinct semantic tag colors for first- and second-level groups', () => {
    assert.match(groupRowsSource, /const groupTone = node\.depth === 0 \? 'space' : 'brand'/);
    assert.match(groupRowsSource, /data-entity-group-depth=\{node\.depth\}/);
    assert.match(groupRowsSource, /<CodriveTag variant="mono" tone=\{groupTone\}>\{node\.label\}<\/CodriveTag>/);
});

test('uses page pagination without grouping and cursor loading only with grouping', () => {
    for (const source of [advancedListSource, projectListSource, bugListSource, queryViewSource]) {
        assert.match(source, /groupBy\.length > 0|GroupBy\.length > 0/);
    }
    for (const source of [advancedListSource, projectListSource, bugListSource, queryViewSource]) {
        assert.match(source, /ENTITY_GROUP_LEAF_PAGE_SIZE/);
    }
    for (const source of [advancedListSource, projectListSource, bugListSource, queryViewSource]) {
        assert.match(source, /<DataTablePagination/);
    }
    for (const source of [advancedListSource, projectListSource, bugListSource, queryViewSource]) {
        assert.doesNotMatch(source, /showQuickJumper/);
    }
    assert.match(advancedListSource, /groupBy\.length > 0\) return/);
    for (const source of [projectListSource, bugListSource, queryViewSource]) {
        assert.match(source, /GroupBy\.length === 0/);
    }
    assert.doesNotMatch(advancedListSource, /state=\{cursorList\.ungroupedState\}/);
    assert.doesNotMatch(projectListSource, /state=\{projectCursorList\.ungroupedState\}/);
    assert.doesNotMatch(bugListSource, /state=\{bugCursorList\.ungroupedState\}/);
    assert.doesNotMatch(queryViewSource, /state=\{queryCursorList\.ungroupedState\}/);
});
