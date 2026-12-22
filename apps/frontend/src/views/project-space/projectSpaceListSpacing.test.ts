/**
 * @file src/views/project-space/projectSpaceListSpacing.test.ts
 * @module project-space（项目空间）
 * @description 项目空间跨模块列表排版一致性回归测试：项目/需求/BUG/视图详情页与共享样式（managementListStyles 等）。资源日历相关断言已拆至 resource-calendar/resourceCalendarListSpacing.test.ts。
 * @owner black-fe, miquel-fe, wick-fe
 */
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const projectPageSource = readFileSync(new URL('./project-manage/table/ProjectSpaceProjectsPage.tsx', import.meta.url), 'utf8');
const requirementConfigSource = readFileSync(new URL('./requirementManagementConfig.tsx', import.meta.url), 'utf8');
const requirementScheduleCellSource = readFileSync(
    new URL('../../components/advanced-entity/RequirementScheduleCell.tsx', import.meta.url),
    'utf8',
);
const bugPageSource = readFileSync(new URL('./bugs/ProjectSpaceBugsPage.tsx', import.meta.url), 'utf8');
const queryViewDetailPageSource = readFileSync(new URL('./QueryViewDetailPage.tsx', import.meta.url), 'utf8');
const pageHeaderSource = readFileSync(new URL('../../ui/PageHeader.tsx', import.meta.url), 'utf8');
const advancedEntityListPageSource = readFileSync(
    new URL('../../components/advanced-entity/AdvancedEntityListPage.tsx', import.meta.url),
    'utf8',
);
const managementListStylesSource = readFileSync(
    new URL('../../components/advanced-entity/managementListStyles.ts', import.meta.url),
    'utf8',
);
const bugWorkspaceSource = readFileSync(
    new URL('./bugs/BugsWorkspace.tsx', import.meta.url),
    'utf8',
);
const entityViewTabsSource = readFileSync(
    new URL('../../components/advanced-entity/EntityViewTabs.tsx', import.meta.url),
    'utf8',
);
const advancedFilterPopoverSource = readFileSync(
    new URL('../../components/advanced-entity/AdvancedFilterPopover.tsx', import.meta.url),
    'utf8',
);
const entitySortPopoverSource = readFileSync(
    new URL('../../components/advanced-entity/EntitySortPopover.tsx', import.meta.url),
    'utf8',
);
const columnConfigPopoverSource = readFileSync(
    new URL('../../components/advanced-entity/ColumnConfigPopover.tsx', import.meta.url),
    'utf8',
);
const legacyEntityViewToolbarSource = readFileSync(
    new URL('../../components/advanced-entity/LegacyEntityViewToolbar.tsx', import.meta.url),
    'utf8',
);
const listToolbarActionsSource = readFileSync(new URL('../../ui/ListToolbarActions.tsx', import.meta.url), 'utf8');

test('keeps project, requirement and bug management pages on the same compact title and list structure', () => {
    for (const source of [projectPageSource, bugPageSource]) {
        assert.match(source, /variant="management"/);
        assert.match(source, /showIcon=\{false\}/);
        assert.doesNotMatch(source, /MetricSummaryCard/);
        assert.doesNotMatch(source, /SUMMARY_ICONS/);
    }
    assert.match(projectPageSource, /className="flex min-h-0 min-w-0 flex-1 p-4"/);
    assert.match(bugPageSource, /className="flex min-h-0 min-w-0 flex-1 p-4"/);
    assert.doesNotMatch(projectPageSource, /useProjectSummaryQuery/);
    assert.doesNotMatch(bugPageSource, /useBugSummaryQuery/);
});

test('keeps the project list stable without a request loading overlay', () => {
    assert.match(projectPageSource, /placeholderData: \(previous\) => previous/);
    // 首屏不再靠关掉工具栏的 pending 指示，改为整表骨架 + 视图就绪判断
    assert.match(projectPageSource, /const projectViewReady = Boolean\(projectEntityView/);
    assert.match(projectPageSource, /projectSkeleton[\s\S]*?buildAntdTableSkeleton<ProjectDisplayRow>/);
    assert.doesNotMatch(projectPageSource, /const isProjectsLoading/);
    assert.doesNotMatch(projectPageSource, /loading=\{projectViewLoading \|\| isProjectsLoading\}/);
    assert.match(legacyEntityViewToolbarSource, /metadataQuery\.isPending && showPendingIndicator/);
});

test('keeps the requirement schedule header in the shared 28px table-header row', () => {
    assert.match(requirementScheduleCellSource, /data-requirement-schedule-header/);
    assert.match(requirementScheduleCellSource, /grid h-7 items-center/);
    assert.doesNotMatch(requirementScheduleCellSource, /flex h-7 items-center justify-center/);
});

test('uses the annotated list card, tab and table geometry on all three pages', () => {
    assert.match(managementListStylesSource, /gap-2[^']+pt-2/);
    assert.match(managementListStylesSource, /MANAGEMENT_PRIMARY_LIST_SECTION_CLASS_NAME[\s\S]*?gap-3[^']+px-4 pb-4 pt-2/);
    assert.match(managementListStylesSource, /ant-table-thead>tr>th\]:!h-\[28px\]/);
    assert.match(managementListStylesSource, /ant-table-thead>tr>th\]:!px-2/);
    assert.match(managementListStylesSource, /ant-table-header\]:!rounded-none/);
    assert.match(managementListStylesSource, /ant-table-tbody>tr\.ant-table-row>td\]:!h-\[44px\]/);
    assert.match(managementListStylesSource, /ant-table-tbody>tr\.ant-table-row>td\]:!px-2/);
    assert.match(managementListStylesSource, /thead_th\]:!px-2/);
    assert.match(managementListStylesSource, /tbody_tr\]:!h-\[44px\]/);
    assert.match(managementListStylesSource, /tbody_td\]:!h-\[44px\]/);
    assert.match(managementListStylesSource, /tbody_td\]:!px-2/);
    assert.match(entityViewTabsSource, /MANAGEMENT_COMPACT_PRIMARY_TAB_CLASS_NAMES/);
    assert.match(managementListStylesSource, /MANAGEMENT_PRIMARY_TAB_SIZE = 'sm' as const/);
    assert.match(managementListStylesSource, /MANAGEMENT_STICKY_ACTION_COLUMN_PADDING_CLASS_NAME = '!pr-4'/);
    assert.match(managementListStylesSource, /\[&_tbody_td:last-child\]:!pr-4/);
    assert.match(managementListStylesSource, /VIEW_MANAGEMENT_PRIMARY_TAB_CLASS_NAMES/);
    assert.match(managementListStylesSource, /VIEW_MANAGEMENT_DATA_TABLE_CLASS_NAME/);
    assert.match(projectPageSource, /className=\{MANAGEMENT_PRIMARY_LIST_SECTION_CLASS_NAME\}/);
    assert.match(projectPageSource, /density="compact"/);
    assert.match(projectPageSource, /className=\{`project-list-table \$\{MANAGEMENT_ANT_TABLE_CLASS_NAME\}`\}/);
    assert.match(advancedEntityListPageSource, /className=\{MANAGEMENT_PRIMARY_LIST_SECTION_CLASS_NAME\}/);
    assert.match(advancedEntityListPageSource, /density="compact"/);
    assert.match(advancedEntityListPageSource, /advanced-entity-list-table \$\{MANAGEMENT_ANT_TABLE_CLASS_NAME\}/);
    assert.match(bugPageSource, /className=\{MANAGEMENT_PRIMARY_LIST_SECTION_CLASS_NAME\}/);
    assert.match(bugWorkspaceSource, /tableClassName=\{MANAGEMENT_DATA_TABLE_CLASS_NAME\}/);
    assert.match(managementListStylesSource, /thead_tr\]:!h-\[28px\]/);
    assert.match(managementListStylesSource, /thead_th\]:!h-\[28px\]/);
    assert.match(bugWorkspaceSource, /!h-\[28px\] !border-b-0 !bg-\[var\(--color-bg-secondary/);
    assert.match(bugWorkspaceSource, /BUG_SEVERITY_CODE/);
    assert.match(bugWorkspaceSource, /renderBugAssigneeCell/);
    assert.match(bugWorkspaceSource, /BUG_ASSIGNEE_AVATAR_SIZE_PX = 20/);
    assert.match(bugWorkspaceSource, /renderBugClientTypeCell/);
    assert.match(bugWorkspaceSource, /BUG_CLIENT_TYPE_VISIBLE_COUNT = 2/);
    assert.match(bugWorkspaceSource, /bodyClassName="!min-h-0 !flex-1 !overflow-auto"/);
    assert.match(bugWorkspaceSource, /: '!h-\[44px\] !border-b-0 !px-2 !py-0'/);
    assert.match(bugWorkspaceSource, /const DEFAULT_PAGE_SIZE = 20;/);
});

test('uses the annotated management header geometry', () => {
    assert.match(pageHeaderSource, /isManagement \? 'h-\[50px\] justify-center px-4 py-0' : 'p-6'/);
    assert.match(pageHeaderSource, /showIcon && Boolean\(icon\) \? \(/);
    assert.match(pageHeaderSource, /isManagement \? 'size-9 rounded-\[8px\]' : 'size-10 rounded-\[12px\]'/);
    assert.match(pageHeaderSource, /isManagement && !showIcon \? 'whitespace-nowrap text-\[16px\] font-semibold leading-6/);
    assert.match(pageHeaderSource, /: MANAGEMENT_PAGE_HEADER_TITLE_CLASS_NAME/);
});

test('keeps all three list toolbar controls one Gate UI size smaller at the same 32px height', () => {
    for (const source of [advancedFilterPopoverSource, entitySortPopoverSource, columnConfigPopoverSource]) {
        assert.match(source, /size="xs"[\s\S]*?h=\{32\}[\s\S]*?px=\{12\}/);
    }
    assert.match(projectPageSource, /<CreateButton iconSize=\{14\} size="xs" h=\{32\} px=\{12\}/);
    assert.match(bugPageSource, /<CreateButton iconSize=\{14\} size="xs" h=\{32\} px=\{12\}/);
    assert.match(advancedEntityListPageSource, /<SearchInput[\s\S]*?size="xs"[\s\S]*?h=\{32\}/);
    assert.match(entityViewTabsSource, /MANAGEMENT_PRIMARY_TAB_SIZE/);
    assert.match(entityViewTabsSource, /size=\{isCompact \? MANAGEMENT_PRIMARY_TAB_SIZE : 'lg'\}/);
    assert.match(managementListStylesSource, /MANAGEMENT_COMPACT_TOOLBAR_CLASS_NAME[\s\S]*?mt-3 flex flex-wrap items-center gap-1/);
    assert.match(advancedEntityListPageSource, /className=\{MANAGEMENT_COMPACT_TOOLBAR_CLASS_NAME\}/);
    assert.match(legacyEntityViewToolbarSource, /isCompact \? MANAGEMENT_COMPACT_TOOLBAR_CLASS_NAME/);
    assert.doesNotMatch(entityViewTabsSource, /isCompact \? 'pt-2' : ''/);
    assert.match(managementListStylesSource, /tab: '!px-0 !font-medium !text-\[14px\]'/);
    assert.match(managementListStylesSource, /MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME[\s\S]*?w-\[200px\]/);
    assert.match(managementListStylesSource, /MANAGEMENT_LIST_SEARCH_INPUT_STYLES[\s\S]*?wrapper[\s\S]*?'--gui-input-px': '12px'/);
    for (const source of [projectPageSource, advancedEntityListPageSource, bugWorkspaceSource]) {
        assert.match(source, /<SearchInput[\s\S]*?className=\{MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME\}[\s\S]*?styles=\{MANAGEMENT_LIST_SEARCH_INPUT_STYLES\}[\s\S]*?iconVariant="management-list"/);
    }
    assert.match(legacyEntityViewToolbarSource, /<EntitySortPopover[\s\S]*?variant=\{variant\}/);
});

test('uses the annotated list typography, status size, header tone and create icon on all three pages', () => {
    assert.match(managementListStylesSource, /ant-table-thead>tr>th\]:!text-\[var\(--color-text-text-secondary/);
    assert.match(managementListStylesSource, /ant-table-tbody>tr\.ant-table-row>td\]:!font-normal/);
    assert.match(managementListStylesSource, /thead_th\]:!text-\[var\(--color-text-text-secondary/);
    assert.match(managementListStylesSource, /tbody_td\]:!font-normal/);
    assert.match(projectPageSource, /truncate font-normal/);
    assert.match(projectPageSource, /variant="status"[\s\S]*?className="!text-\[12px\]"/);
    assert.match(requirementConfigSource, /truncate font-normal/);
    assert.match(requirementConfigSource, /variant="status"[\s\S]*?className="!text-\[12px\]"/);
    assert.match(bugWorkspaceSource, /truncate font-normal/);
    assert.match(bugWorkspaceSource, /variant=\{meta\.variant\}[\s\S]*?className="!text-\[12px\]"/);
    assert.match(listToolbarActionsSource, /size === 14 \? 'size-\[14px\] shrink-0' : 'size-4 shrink-0'/);
    assert.match(listToolbarActionsSource, /leftSection=\{<AddIcon size=\{iconSize\} \/>\}/);
    assert.match(requirementConfigSource, /maxVisible=\{3\}[\s\S]*?size=\{20\}[\s\S]*?overlap/);
    assert.match(requirementConfigSource, /key: 'updatedAt'[\s\S]*?text-\[var\(--color-text-text-primary,var\(--app-text\)\)\]/);
    assert.match(bugWorkspaceSource, /key: 'updatedAt'[\s\S]*?text-\[var\(--color-text-text-primary,var\(--app-text\)\)\]/);
});

test('keeps the view detail page on the same compact management geometry', () => {
    const styles = readFileSync(new URL('./QueryViewDetailPage.module.css', import.meta.url), 'utf8');
    assert.match(queryViewDetailPageSource, /variant="management"/);
    assert.match(queryViewDetailPageSource, /showIcon=\{false\}/);
    assert.match(queryViewDetailPageSource, /className=\{MANAGEMENT_PRIMARY_LIST_SECTION_CLASS_NAME\}/);
    assert.match(queryViewDetailPageSource, /className=\{frameStyles\.header\}/);
    assert.match(queryViewDetailPageSource, /\$\{frameStyles\.body\} \$\{styles\.body\}/);
    assert.match(queryViewDetailPageSource, /<SearchInput[\s\S]*?size="xs"[\s\S]*?h=\{32\}/);
    assert.match(queryViewDetailPageSource, /className=\{MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME\}/);
    assert.match(queryViewDetailPageSource, /iconVariant="management-list"/);
    assert.match(queryViewDetailPageSource, /tableClassName=\{MANAGEMENT_DATA_TABLE_CLASS_NAME\}/);
    assert.match(queryViewDetailPageSource, /bodyClassName="!min-h-0 !flex-1 !overflow-auto"/);
    assert.match(queryViewDetailPageSource, /!h-\[32px\] !border-b-0/);
    assert.match(queryViewDetailPageSource, /relative flex h-7 w-full min-w-0 items-center pr-2/);
    assert.match(queryViewDetailPageSource, /!h-\[44px\]/);
    assert.match(queryViewDetailPageSource, /!h-\[44px\] !border-b-0 !px-2 !py-0/);
    assert.match(queryViewDetailPageSource, /items-center gap-2 font-normal text-\[var\(--color-text-text-primary/);
    assert.match(queryViewDetailPageSource, /<DataTablePagination\s+bordered=\{false\}/);
    assert.match(styles, /\.body \.pagination\s*\{[^}]*height: 36px;[^}]*border: 0;/);
    assert.match(queryViewDetailPageSource, /className: 'query-view-detail-pagination'/);
});

test('keeps project, requirement and bug toolbar actions in the same display order', () => {
    assert.match(
        legacyEntityViewToolbarSource,
        /\{leadingActions\}[\s\S]*?<AdvancedFilterPopover[\s\S]*?<EntitySortPopover[\s\S]*?存为视图[\s\S]*?\{trailingActions\}/,
    );
    assert.match(
        advancedEntityListPageSource,
        /placeholder="搜索需求名称"[\s\S]*?<AdvancedFilterPopover[\s\S]*?<EntitySortPopover[\s\S]*?\{canEditActiveView \? '保存' : '存为视图'\}[\s\S]*?<ColumnConfigPopover/,
    );
    assert.match(projectPageSource, /leadingActions=\{\([\s\S]*?<SearchInput/);
    assert.match(projectPageSource, /trailingActions=\{\([\s\S]*?<ColumnConfigPopover/);
    assert.match(bugPageSource, /viewToolbar=\{\(\{ leadingActions, trailingActions, saveConfigPatch \}\)/);
    assert.match(bugPageSource, /leadingActions=\{leadingActions\}[\s\S]*?trailingActions=\{trailingActions\}/);
});
