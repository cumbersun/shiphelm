/**
 * @file src/components/advanced-entity/advancedFilterPopover.test.ts
 * @module query-views
 * @description 视图管理测试。
 * @owner hankin
 */
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const popoverSource = readFileSync(new URL('./AdvancedFilterPopover.tsx', import.meta.url), 'utf8');
const filterBuilderSource = readFileSync(new URL('./AdvancedFilterBuilder.tsx', import.meta.url), 'utf8');
const sortPopoverSource = readFileSync(new URL('./EntitySortPopover.tsx', import.meta.url), 'utf8');
const columnPopoverSource = readFileSync(new URL('./ColumnConfigPopover.tsx', import.meta.url), 'utf8');
const toolbarIconsSource = readFileSync(new URL('./ManagementToolbarIcons.tsx', import.meta.url), 'utf8');
const managementListStylesSource = readFileSync(new URL('./managementListStyles.ts', import.meta.url), 'utf8');
const listPageSource = readFileSync(new URL('./AdvancedEntityListPage.tsx', import.meta.url), 'utf8');
const toolbarSource = readFileSync(new URL('./LegacyEntityViewToolbar.tsx', import.meta.url), 'utf8');
const detailPageSource = readFileSync(
    new URL('../../views/project-space/QueryViewDetailPage.tsx', import.meta.url),
    'utf8',
);

// Filter presentation is verified in-browser; draft, focus and Escape use behavioral tests.

test('keeps filter and sort triggers on the same compact style with parenthesized counts', () => {
    assert.match(managementListStylesSource, /MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME/);
    assert.match(managementListStylesSource, /!gap-2[^\n]*!font-normal/);
    assert.match(popoverSource, /countFilterConditions\(appliedValue\)/);
    assert.match(sortPopoverSource, /rules\.length > 0 \? `排序 \(\$\{rules\.length\}\)` : '排序'/);
    assert.doesNotMatch(popoverSource, /rightSection=\{hasConditions/);
    assert.doesNotMatch(sortPopoverSource, /rightSection=\{rules\.length/);
    assert.doesNotMatch(managementListStylesSource, /MANAGEMENT_TOOLBAR_ACTIVE_BUTTON_CLASS_NAME/);
});

test('管理工具栏统一使用共享 Tabler 图标', () => {
    assert.match(toolbarIconsSource, /from '@\/ui\/icons'/);
    assert.match(toolbarIconsSource, /ManagementFilterIcon/);
    assert.match(toolbarIconsSource, /ManagementSortIcon/);
    assert.match(toolbarIconsSource, /ManagementGroupIcon/);
    assert.match(toolbarIconsSource, /ManagementSaveViewIcon/);
    assert.match(toolbarIconsSource, /ManagementColumnConfigIcon/);
    assert.match(popoverSource, /leftSection=\{updating \? <InlineLoading[^\n]+: <ManagementFilterIcon \/>\}/);
    assert.match(sortPopoverSource, /leftSection=\{<ManagementSortIcon \/>\}/);
    assert.match(columnPopoverSource, /leftSection=\{<ManagementColumnConfigIcon \/>\}/);
    assert.match(listPageSource, /canEditActiveView \? <IconDeviceFloppy size=\{14\}/);
    assert.match(listPageSource, /: <ManagementSaveViewIcon \/>/);
    assert.match(toolbarSource, /leftSection=\{<ManagementSaveViewIcon \/>\}/);
    assert.doesNotMatch(popoverSource, /FilterOutlined/);
    assert.doesNotMatch(sortPopoverSource, /SwapOutlined/);
    assert.doesNotMatch(columnPopoverSource, /leftSection=\{<SettingOutlined \/>\}/);
});

test('keeps the sort component behavior while using workbench Gate UI atoms', () => {
    assert.match(sortPopoverSource, /Popover as unknown|GatePopoverModule/);
    assert.match(sortPopoverSource, /w-\[min\(400px,calc\(100vw-32px\)\)\]/);
    assert.match(sortPopoverSource, /data-testid="entity-sort-panel"/);
    assert.match(sortPopoverSource, /className="space-y-2"/);
    assert.match(sortPopoverSource, /ADVANCED_ENTITY_OVERLAY_FIELD_CLASS_NAMES/);
    assert.match(sortPopoverSource, /aria-label=\{`第 \$\{index \+ 1\} 级排序方向`\}/);
    assert.match(sortPopoverSource, /Selector\.Group<EntitySortRule\['order'\]>/);
    assert.match(sortPopoverSource, /getSortDirectionLabels/);
    assert.match(sortPopoverSource, /getSortDirectionLabels\(\)\[0\]/);
    assert.match(sortPopoverSource, /getSortDirectionLabels\(\)\[1\]/);
    assert.match(sortPopoverSource, /data-\[selected\]:!bg-\[var\(--color-bg-primary/);
    assert.match(sortPopoverSource, /AdvancedEntityOverlayCloseIcon[\s\S]*?<IconGripVertical size="1em" aria-hidden \/>/);
    assert.match(sortPopoverSource, /多级，自上而下优先/);
    assert.doesNotMatch(sortPopoverSource, /暂未设置排序/);
});

test('reuses the shared advanced filter popover in every advanced entity entry', () => {
    for (const source of [listPageSource, toolbarSource, detailPageSource]) {
        assert.match(source, /AdvancedFilterPopover/);
        assert.match(source, /<AdvancedFilterPopover/);
        assert.match(source, /onCancel=/);
        assert.match(source, /onApply=/);
        assert.doesNotMatch(source, /<AdvancedFilterBuilder/);
        assert.doesNotMatch(source, /w-\[min\(840px/);
    }
});

test('uses a draft until the user applies or cancels the filter', () => {
    assert.match(popoverSource, /onCancel: \(\) => void/);
    assert.match(popoverSource, /onApply: \(\) => void/);
    // Dynamic cancel/close and apply/pending labels are covered by interaction tests.
    assert.doesNotMatch(listPageSource, /handleFilterDraftChange[\s\S]{0,240}updateDraft/);
    assert.doesNotMatch(toolbarSource, /handleFilterDraftChange[\s\S]{0,240}setDraftConfig/);
});

test('renders the selected quick filter as a clearly labelled read-only section', () => {
    assert.match(popoverSource, /data-testid="quick-filter-read-only-section"/);
    assert.match(popoverSource, /快捷筛选 · 只读/);
    assert.match(popoverSource, /快捷筛选条件仅支持在快捷筛选中编辑/);
    assert.match(popoverSource, /<AdvancedFilterBuilder[\s\S]*?readOnly/);
    assert.match(filterBuilderSource, /<fieldset[\s\S]*?disabled=\{readOnly\}/);
    assert.match(filterBuilderSource, /data-filter-builder-read-only/);
    assert.match(filterBuilderSource, /data-filter-group-actions/);
    assert.match(filterBuilderSource, /data-filter-condition-remove/);
    assert.match(detailPageSource, /readOnlySection=\{selectedQuickFilter \? \{/);
    assert.match(detailPageSource, /value: selectedQuickFilterValue/);
});
