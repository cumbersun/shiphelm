/**
 * @file src/views/project-space/resource-calendar/resourceCalendarListSpacing.test.ts
 * @module project-space/resource-calendar（资源日历）
 * @description 资源日历视图列表页与视图管理页的排版一致性回归测试（由 project-space/projectSpaceListSpacing.test.ts 中资源日历相关断言拆分而来）。
 * @owner miquel-fe
 */
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const resourceCalendarPageSource = readFileSync(new URL('./ViewListPage.tsx', import.meta.url), 'utf8');
const resourceCalendarColumnsSource = readFileSync(new URL('./viewListColumns.tsx', import.meta.url), 'utf8');
const resourceCalendarModuleSource = resourceCalendarPageSource + resourceCalendarColumnsSource;
const globalStyles = readFileSync(new URL('../../../index.css', import.meta.url), 'utf8');
const viewManagementPageSource = readFileSync(
    new URL('../../../components/advanced-entity/EntityViewManagementPage.tsx', import.meta.url),
    'utf8',
);

test('keeps resource calendar and view management on the same compact management shell', () => {
    for (const source of [resourceCalendarPageSource, viewManagementPageSource]) {
        assert.match(source, /variant="management"/);
        assert.match(source, /showIcon=\{false\}/);
        assert.match(source, /MANAGEMENT_LIST_SECTION_CLASS_NAME/);
        assert.doesNotMatch(source, /!h-20/);
    }
    assert.match(resourceCalendarPageSource, /tableClassName=\{`\$\{MANAGEMENT_DATA_TABLE_CLASS_NAME\} \$\{tableHeaderStyles.table\}`\}/);
    assert.match(viewManagementPageSource, /<ViewManagementTable/);
    assert.match(viewManagementPageSource, /tableStyles\.table/);
    const tableSource = readFileSync(new URL('../../../components/advanced-entity/ViewManagementTable.tsx', import.meta.url), 'utf8');
    assert.match(tableSource, /VIEW_MANAGEMENT_DATA_TABLE_CLASS_NAME/);
});

test('keeps management search controls at 32px and shared table rows at 44px', () => {
    for (const source of [resourceCalendarModuleSource, viewManagementPageSource]) {
        assert.match(source, /<SearchInput[\s\S]*?iconVariant="management-list"[\s\S]*?size="xs"[\s\S]*?h=\{32\}/);

    }
    const sharedStyles = readFileSync(new URL('../../../components/advanced-entity/managementListStyles.ts', import.meta.url), 'utf8');
    assert.match(sharedStyles, /MANAGEMENT_DATA_TABLE_CLASS_NAME[\s\S]*?\[&_tbody_td\]:!h-\[44px\]/);
    assert.match(sharedStyles, /VIEW_MANAGEMENT_DATA_TABLE_CLASS_NAME[\s\S]*?\[&_tbody_td\]:!h-\[44px\]/);
});

test('aligns resource calendar list table typography with view management', () => {
    // Shared cells own title overflow/copy and read-only person presentation.
    assert.match(resourceCalendarColumnsSource, /<ListTitleCell title=\{row.original.name\}/);
    assert.match(resourceCalendarColumnsSource, /<ListPersonCell name=\{row.original.creatorName/);
    assert.doesNotMatch(resourceCalendarColumnsSource, /RESOURCE_CALENDAR_CREATOR_AVATAR_SIZE_PX/);
    assert.match(resourceCalendarModuleSource, /RequirementListTimeCell value=\{row.original.createdAt\} includeTime enhanced/);
    assert.match(resourceCalendarModuleSource, /cursor-col-resize[\s\S]*?hover:after:bg-\[var\(--color-brand-primary,var\(--app-accent\)\)\]/);
    assert.match(resourceCalendarColumnsSource, /id: 'actions',[\s\S]*?headerAlign: 'right'/);
});

test('aligns resource calendar list tab and table spacing with view management', () => {
    assert.match(resourceCalendarPageSource, /MANAGEMENT_LIST_SECTION_CLASS_NAME\} !gap-3/);
    assert.match(resourceCalendarPageSource, /VIEW_MANAGEMENT_PRIMARY_TAB_CLASS_NAMES/);
    assert.match(resourceCalendarPageSource, /MANAGEMENT_PRIMARY_TAB_SIZE/);
    assert.match(resourceCalendarPageSource, /flex flex-wrap items-center justify-between gap-3/);
    assert.match(resourceCalendarPageSource, /className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden"/);
    assert.doesNotMatch(resourceCalendarPageSource, /mt-2 min-h-0 min-w-0 flex-1 overflow-hidden/);
});

test('shows the resource-calendar navigation icon before each view name', () => {
    assert.match(resourceCalendarColumnsSource, /<ListTitleCell title=\{row.original.name\}[\s\S]*?SidebarMenuItemIcon itemKey="\/project-space\/resource-calendar"/);
});

test('paginates resource calendar view list through query views API', () => {
    assert.match(resourceCalendarPageSource, /RESOURCE_CALENDAR_VIEW_PAGE_SIZE_OPTIONS/);
    assert.match(resourceCalendarPageSource, /DataTablePagination/);
    assert.match(resourceCalendarPageSource, /pageSize,/);
    assert.match(resourceCalendarPageSource, /GateSelect/);
    assert.match(resourceCalendarPageSource, /条\/页/);
    assert.match(resourceCalendarPageSource, /共 \{viewTotal\} 个视图/);
    assert.match(resourceCalendarPageSource, /RESOURCE_CALENDAR_PAGE_SIZE_PREFERENCE_KEY/);
});

test('removes only the resource calendar header-to-body divider', () => {
    assert.match(
        globalStyles,
        /\.resource-calendar-view-table thead th \{\s*border-bottom: 0 !important;\s*\}/,
    );
});
