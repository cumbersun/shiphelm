import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
const v5Source = readFileSync(
    new URL('./TaskManagementPanelV5.tsx', import.meta.url),
    'utf8',
);

const requirementDrawerSource = readFileSync(
    new URL('./RequirementDetailPreviewDrawer.tsx', import.meta.url),
    'utf8',
);
const boardPageSource = readFileSync(
    new URL('./BoardPageV5.tsx', import.meta.url),
    'utf8',
);
const boardV5Source = readFileSync(
    new URL('../BoardV5.tsx', import.meta.url),
    'utf8',
);
const workItemExecutionPageSource = readFileSync(
    new URL('./work-item-execution-v5/WorkItemExecutionPageV5.tsx', import.meta.url),
    'utf8',
);

test('keeps V5 schedule picker logic while restyling the antd calendar popup', () => {
    assert.match(v5Source, /function AssigneeScheduleRangePicker/);
    assert.match(v5Source, /fetchAssigneeSchedule\(\{\s*assigneeUserId: normalizedAssigneeUserId,\s*anchorDate: scheduleAnchorDate,/);
    assert.match(v5Source, /mapOccupiedRequirementsByDate\(occupiedRanges\)/);
    assert.match(v5Source, /classNames=\{\{ popup: \{ root: SCHEDULE_PICKER_POPUP_CLASS \} \}\}/);
    assert.match(v5Source, /getPopupContainer=\{\(\) => document\.body\}/);
    assert.match(v5Source, /placement="bottomRight"/);
    assert.match(v5Source, /document\.addEventListener\('wheel', stopSchedulePickerBackgroundScroll/);
    assert.match(v5Source, /assignee-schedule-occupied-dots/);
    assert.match(v5Source, /onPickerValueChange/);
    assert.match(v5Source, /pickerValue=\{pickerValue\}/);
    assert.match(v5Source, /syncSchedulePanels/);
    assert.match(v5Source, /if \(info\.source !== 'panel'\) return;/);
    assert.match(v5Source, /syncSchedulePanels\(panelValues, info\.range\)/);
    assert.doesNotMatch(v5Source, /onPanelChange=\{\(dates\) => \{\s*setScheduleAnchorDate\(dates\?\.\[0\]\?\.format\('YYYY-MM-DD'\)\)/);
    assert.match(v5Source, /renderExtraFooter/);
    assert.match(v5Source, /function OccupiedAssigneePopover/);
    assert.doesNotMatch(v5Source, /该日人力已被占用/);
    assert.match(v5Source, /FileTextOutlined/);
    assert.doesNotMatch(v5Source, /占用需求/);
    assert.doesNotMatch(v5Source, /DateRangePickerDesktop/);
    assert.match(v5Source, /日期下方彩色菱形表示该人员已有排期/);
});

test('keeps the V5 occupied requirement popover interactive and opens requirement detail', () => {
    assert.match(v5Source, /function OccupiedAssigneePopover/);
    assert.match(v5Source, /mouseLeaveDelay=\{0\.15\}/);
    assert.match(v5Source, /root:\s*\{[\s\S]*?pointerEvents: 'auto'/);
    assert.match(v5Source, /container:\s*\{[\s\S]*?borderBottom: 0/);
    assert.match(v5Source, /onOpenRequirement\(requirement\.requirementId\)/);
    assert.match(v5Source, /const handleOpenOccupiedRequirement = useCallback/);
    assert.match(v5Source, /navigate\(buildRequirementDetailFullPagePath\(requirementId, \{ preserveCurrentSearch: true \}\)\)/);
    assert.match(v5Source, /onOpenRequirement=\{onOpenRequirement \?\? \(\(\) => undefined\)\}/);
    assert.doesNotMatch(v5Source, /occupiedRequirementPreviewId/);
    assert.match(requirementDrawerSource, /linkedRequirementHistory/);
    assert.match(requirementDrawerSource, /onOpenRequirementPreview=\{handleOpenLinkedRequirement\}/);
});

test('restores the source requirement node after closing an occupied requirement preview', () => {
    assert.match(boardPageSource, /onOpenRequirementPreview\?\.\(requirementId, mapDetailCard\?\.id\)/);
    assert.match(boardPageSource, /initialSelectedCardId\?: string/);
    assert.match(boardPageSource, /const restoredCard = mindMapPhases[\s\S]*?initialSelectedCardId/);
    assert.match(requirementDrawerSource, /returnCardId/);
    assert.match(requirementDrawerSource, /setRestoredSelection\(linkedPreview\.returnCardId \? \{[\s\S]*?cardId: linkedPreview\.returnCardId/);
    assert.match(requirementDrawerSource, /initialSelectedCardId=\{restoredSelection\?\.requirementId === activeRequirementId/);
});

test('wires occupied schedule navigation on standalone requirement and execution pages', () => {
    assert.match(boardV5Source, /onOpenRequirementPreview=\{handleOpenRequirementPreview\}/);
    assert.match(boardV5Source, /buildRequirementDetailFullPagePath\(requirementId, \{ preserveCurrentSearch: true \}\)/);
    assert.match(workItemExecutionPageSource, /onOpenRelatedRequirement=\{handleOpenRelatedRequirement\}/);
    assert.match(workItemExecutionPageSource, /const handleOpenRelatedRequirement = useCallback/);
});

test('keeps the current requirement visible but non-interactive in occupied schedule popovers', () => {
    assert.match(v5Source, /const isCurrentRequirement = requirement\.requirementId === currentRequirementId/);
    assert.match(v5Source, /disabled=\{isCurrentRequirement \|\| !requirement\.canView\}/);
    assert.match(v5Source, /occupiedRequirementLabel\(requirement\)/);
    assert.match(v5Source, /if \(isCurrentRequirement \|\| !requirement\.canView\) return;/);
    assert.doesNotMatch(v5Source, /title=\{requirement\.requirementName\}/);
    assert.match(v5Source, /currentRequirementId=\{reqId\}/);
});

test('uses the concise AI review entry hint for every review task', () => {
    assert.match(v5Source, /isReviewWorkItem\(item\) \? '点击进入AI审查' : item\.workItemType/);
    assert.doesNotMatch(v5Source, /AI审查 · 进入详情操作/);
});

test('keeps task entry availability aligned with row interactions', () => {
    assert.match(v5Source, /if \(rowEditing \|\| !canOpenTask\) return;/);
    assert.match(v5Source, /!rowEditing && canOpenTask \? 'cursor-pointer' : ''/);
    assert.match(v5Source, /canOpenTask=\{canOpenTask\}/);
    assert.match(v5Source, /requirement=\{req\}/);
});

test('keeps existing-task assignee remote search focusable', () => {
    const ownerCellSource = v5Source.slice(
        v5Source.indexOf('function OwnerCell('),
        v5Source.indexOf('function DocumentsCell('),
    );

    assert.match(ownerCellSource, /<GateSearchSelect/);
    assert.match(ownerCellSource, /withSearchBox/);
    assert.match(ownerCellSource, /triggerSearchBoxFocus/);
    assert.match(ownerCellSource, /disableInternalSearch/);
    assert.match(ownerCellSource, /onSearchChange=\{onSearch\}/);
    assert.match(ownerCellSource, /withinPortal=\{false\}/);
    assert.doesNotMatch(ownerCellSource, /<GateSelect/);
    assert.doesNotMatch(ownerCellSource, /topSection/);
    assert.doesNotMatch(ownerCellSource, /inlineSearchable/);
});

test('keeps new-task assignee search inside the requirement dialog focus trap', () => {
    const taskEditRowSource = v5Source.slice(
        v5Source.indexOf('function TaskEditRow('),
        v5Source.indexOf('function TaskItem('),
    );

    assert.match(taskEditRowSource, /searchPlaceholder="搜索成员"/);
    assert.match(taskEditRowSource, /withinPortal=\{false\}/);
});


test('keeps dual-month schedule popup compact without extra panel whitespace', () => {
    const css = readFileSync(
        new URL('./AssigneeScheduleRangePicker.css', import.meta.url),
        'utf8',
    );
    assert.match(css, /--assignee-schedule-cell: 32px/);
    assert.match(css, /--assignee-schedule-panel-pad-x: 16px/);
    assert.match(css, /--assignee-schedule-panel-gap: 16px/);
    assert.match(css, /--assignee-schedule-panel-width: calc\(var\(--assignee-schedule-cell\) \* 7\)/);
    assert.match(css, /\.ant-picker-panel-container \{\s*[\s\S]*?padding: 8px var\(--assignee-schedule-panel-pad-x\) 0;/);
    assert.match(css, /\.ant-picker-date-panel \.ant-picker-body[\s\S]*?padding: 0 !important;/);
    assert.match(css, /\.ant-picker-panels \{\s*[\s\S]*?gap: var\(--assignee-schedule-panel-gap\);/);
    assert.match(css, /\.ant-picker-cell::before[\s\S]*?display: none !important;/);
    assert.match(css, /cell-range-start[\s\S]*?border-radius: 6px !important;/);
    assert.match(css, /\.ant-picker-year-btn[\s\S]*?white-space: nowrap !important;/);
    assert.match(css, /\.ant-picker-header-view \{\s*[\s\S]*?flex-wrap: nowrap;/);
    assert.match(css, /\.assignee-schedule-occupied-dots \{[\s\S]*?bottom: 5px;[\s\S]*?gap: 2px;/);
    assert.match(css, /\.assignee-schedule-occupied-dots \{[\s\S]*?z-index: 2;/);
    assert.match(v5Source, /<svg[\s\S]*?className="assignee-schedule-occupied-diamond"[\s\S]*?viewBox="0 0 4 4"/);
    assert.match(v5Source, /<path d="M2 0L4 2L2 4L0 2Z" fill=\{color\} \/>/);
    assert.match(css, /\.assignee-schedule-occupied-diamond \{[\s\S]*?width: 4px;[\s\S]*?height: 4px;/);
    assert.match(css, /\.ant-picker-cell:hover \.ant-picker-cell-inner \{[\s\S]*?border-color: transparent !important;[\s\S]*?border-radius: 6px !important;[\s\S]*?background: var\(--color-cmpt-button-soft, #f5f6f7\) !important;/);
    assert.match(css, /\.ant-picker-cell-inner \{[\s\S]*?border: 1px solid transparent;/);
    assert.match(v5Source, /className="assignee-schedule-date-number"/);
    assert.match(css, /\.assignee-schedule-date-number \{[\s\S]*?transform: translateY\(2px\);/);
    assert.match(css, /cell-range-end:not\(\.ant-picker-cell-range-start\)[\s\S]*?background: var\(--color-cmpt-button-soft, #f5f6f7\) !important;[\s\S]*?border: 1px solid transparent;/);
    assert.doesNotMatch(css, /border: 1px solid var\(--color-text-text-primary/);
    assert.doesNotMatch(css, /cell-range-hover::before/);
});
