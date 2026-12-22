import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const globalStyles = readFileSync(new URL('../../../index.css', import.meta.url), 'utf8');
const peopleGroupSelectSource = readFileSync(new URL('./PeopleGroupSelect.tsx', import.meta.url), 'utf8');

test('matches the annotated board typography and person-column spacing', () => {
    assert.match(globalStyles, /\.resource-calendar-board-head \{[\s\S]*?font-size: 12px;/);
    assert.match(globalStyles, /\.resource-calendar-board-person-head \{[\s\S]*?padding-left: 16px;/);
    assert.match(globalStyles, /\.resource-calendar-board-person-cell \{[\s\S]*?padding: 12px 16px;/);
    assert.match(
        globalStyles,
        /\.resource-calendar-board-person-stats > span,\s*(?:\[data-theme='dark'\] )?\.resource-calendar-board-person-stat-button \{[\s\S]*?background: var\(--color-cmpt-button-soft, #f5f6f7\);/,
    );
    assert.match(
        globalStyles,
        /\.resource-calendar-board-role \{[\s\S]*?background: var\(--color-cmpt-bluefunct-bg, #ebf6ff\);[\s\S]*?color: var\(--color-text-text-brand, #0068ff\);/,
    );
    assert.match(
        globalStyles,
        /\[data-theme='dark'\] \.resource-calendar-board-person-stats > span,\s*(?:\[data-theme='dark'\] )?\.resource-calendar-board-person-stat-button \{[\s\S]*?color: var\(--color-text-text-tertiary, #a0a3a7\);/,
    );
    assert.match(
        globalStyles,
        /\[data-theme='dark'\] \.resource-calendar-board-role \{[\s\S]*?color: var\(--color-text-text-brand, #0068ff\);/,
    );
});

test('narrow schedule bars degrade title/status before clipping estimate', () => {
    assert.match(
        globalStyles,
        /\.resource-calendar-demand-pos,[\s\S]*?container-type: inline-size;[\s\S]*?container-name: schedule-bar;/,
    );
    assert.match(
        globalStyles,
        /@container schedule-bar \(max-width: 168px\) \{[\s\S]*?\.resource-calendar-demand-title \{[\s\S]*?display: none;/,
    );
    assert.match(
        globalStyles,
        /@container schedule-bar \(max-width: 118px\) \{[\s\S]*?\.resource-calendar-demand-status \{[\s\S]*?display: none;/,
    );
    assert.match(
        globalStyles,
        /\.resource-calendar-estimate \{[\s\S]*?flex: 0 0 auto;/,
    );
});

test('uses the annotated 12px board copy and 10px status labels', () => {
    assert.match(globalStyles, /\.resource-calendar-demand-status \{[\s\S]*?font-size: 10px;/);
    assert.match(globalStyles, /\.resource-calendar-task-bar \{[\s\S]*?font-size: 12px;/);
    assert.match(globalStyles, /\.resource-calendar-task-status \{[\s\S]*?font-size: 10px;/);
    assert.match(
        globalStyles,
        /\.resource-calendar-task-bar-completed \.resource-calendar-task-status \{[\s\S]*?background: var\(--color-cmpt-button-soft-active, #dfe0e2\);[\s\S]*?color: var\(--color-text-text-tertiary, #a0a3a7\);/,
    );
    assert.match(
        globalStyles,
        /\[data-theme='dark'\] \.resource-calendar-task-bar-completed \.resource-calendar-task-status \{[\s\S]*?color: var\(--color-text-text-tertiary, #a0a3a7\);/,
    );
});

test('uses shared 13px people-option typography while preserving two-line spacing', () => {
    assert.match(peopleGroupSelectSource, /className="min-w-0 flex flex-1 flex-col gap-1"/);
    assert.match(peopleGroupSelectSource, /text-\[13px\] font-normal leading-\[18px\]/);
    assert.match(
        globalStyles,
        /\.resource-calendar-people-option \+ \.resource-calendar-people-option \{\s*margin-top: 4px;\s*\}/,
    );
});

test('uses the shared 12px Tabler close icon for selected people tags', () => {
    assert.match(peopleGroupSelectSource, /function PeopleTagCloseIcon/);
    assert.match(peopleGroupSelectSource, /<IconX size=\{12\} stroke=\{1\.5\} aria-hidden/);
    assert.doesNotMatch(peopleGroupSelectSource, />\s*×\s*<\/button>/);
    assert.match(
        globalStyles,
        /\.resource-calendar-people-tag-close svg \{[\s\S]*?width: 12px;[\s\S]*?height: 12px;[\s\S]*?flex: 0 0 12px;/,
    );
});

test('keeps selected people tags on one line and collapses overflow into N+', () => {
    assert.match(peopleGroupSelectSource, /function SelectedPeopleTagOverflow/);
    assert.match(peopleGroupSelectSource, /new ResizeObserver\(calculate\)/);
    assert.match(peopleGroupSelectSource, /\{hiddenCount\}\+/);
    assert.match(globalStyles, /\.resource-calendar-people-trigger-content \{[\s\S]*?flex-wrap: nowrap;/);
    assert.match(globalStyles, /\.resource-calendar-people-trigger-content \{[\s\S]*?overflow: hidden;/);
});

test('clicking a selected dropdown option deselects it by default', () => {
    assert.match(peopleGroupSelectSource, /allowOptionDeselect = true/);
    assert.match(
        peopleGroupSelectSource,
        /if \(value\.includes\(option\.value\)\) \{[\s\S]*?onChange\(value\.filter\(\(item\) => item !== option\.value\)\)/,
    );
});

test('matches the annotated people dropdown panel spacing and shadow', () => {
    assert.match(peopleGroupSelectSource, /h-\[28px\]/);
    assert.match(peopleGroupSelectSource, /resource-calendar-people-options-body/);
    assert.match(globalStyles, /\.resource-calendar-people-popup-shell \{[\s\S]*?padding: 8px 8px 0;/);
    assert.match(globalStyles, /\.resource-calendar-people-search-wrap \{[\s\S]*?padding: 0;/);
    assert.match(globalStyles, /body \.resource-calendar-people-popup \.resource-calendar-people-search-input\.ant-input-affix-wrapper \{[\s\S]*?height: 32px;/);
    assert.match(globalStyles, /\.resource-calendar-people-tabs \{[\s\S]*?padding: 0 8px;/);
    assert.match(globalStyles, /\.resource-calendar-people-options-body \{[\s\S]*?padding-top: 16px;/);
    assert.match(globalStyles, /\.resource-calendar-people-option-group-title \{[\s\S]*?padding: 0 16px 8px;/);
    assert.match(globalStyles, /\.resource-calendar-people-option-group \+ \.resource-calendar-people-option-group \{[\s\S]*?margin-top: 12px;/);
    assert.match(globalStyles, /\.resource-calendar-people-options \{[\s\S]*?margin: 0 -8px;/);
    assert.match(
        globalStyles,
        /\.resource-calendar-people-option-selected \{[\s\S]*?background: #ebf6ff;/,
    );
    assert.match(globalStyles, /\.resource-calendar-people-option \{[\s\S]*?border-radius: 6px;/);
    assert.match(
        globalStyles,
        /\.resource-calendar-people-popup \.ant-popover-container \{[\s\S]*?box-shadow: 0 4px 14px rgba\(0, 0, 0, 0\.08\) !important;/,
    );
    assert.match(globalStyles, /\.ant-popover\.resource-calendar-people-popup,\s*[\s\S]*?overflow: visible;/);
});

test('wraps the board detail page in the same management list card shell as the view table', () => {
    const boardSource = readFileSync(new URL('./ResourceCalendarBoard.tsx', import.meta.url), 'utf8');

    assert.match(boardSource, /MANAGEMENT_LIST_SECTION_CLASS_NAME/);
    assert.match(boardSource, /resource-calendar-detail-card/);
    assert.match(boardSource, /\$\{styles\.page\} project-space-renewal-page/);
    assert.match(boardSource, /resource-calendar-detail-body/);
    assert.match(
        boardSource,
        /resource-calendar-board-titlebar flex flex-wrap[\s\S]*?className="resource-calendar-detail-body flex min-h-0 min-w-0 flex-1"/,
    );
    assert.match(
        boardSource,
        /className="resource-calendar-detail-body flex min-h-0 min-w-0 flex-1">[\s\S]*?<section className=\{`\$\{MANAGEMENT_LIST_SECTION_CLASS_NAME\} resource-calendar-detail-card !gap-0 !p-0 !border-0`\}>/,
    );
    assert.match(globalStyles, /\.resource-calendar-detail-body \{[\s\S]*?padding: 12px 32px 10px;/);
    assert.match(boardSource, /resource-calendar-detail-card[\s\S]*?className="resource-calendar-board mt-0"/);
    assert.match(globalStyles, /\.resource-calendar-board-titlebar \{[\s\S]*?background: transparent;/);
    assert.match(globalStyles, /\.resource-calendar-detail-card \{[\s\S]*?padding-bottom: 0 !important;/);
    assert.match(globalStyles, /\.resource-calendar-detail-card \{[\s\S]*?border-radius: 12px 12px 0 0 !important;/);
});

test('uses a Tabler breadcrumb separator between calendar title and board name', () => {
    const boardSource = readFileSync(new URL('./ResourceCalendarBoard.tsx', import.meta.url), 'utf8');

    assert.match(boardSource, /function ResourceCalendarBoardBreadcrumbSeparator/);
    assert.match(boardSource, /<IconChevronRight size=\{16\} stroke=\{1\.5\}/);
    assert.match(boardSource, /<ResourceCalendarBoardBreadcrumbSeparator \/>/);
    assert.match(globalStyles, /\.resource-calendar-board-breadcrumb-separator svg \{[\s\S]*?width: 16px;/);
});

test('uses 16px horizontal padding for board density tabs', () => {
    assert.match(globalStyles, /\.resource-calendar-board-density-tab \{[\s\S]*?padding: 0 16px;/);
});

test('reuses the shared management toolbar appearance for people filtering', () => {
    assert.match(peopleGroupSelectSource, /MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME/);
});

test('vertically centers the board titlebar checkbox with its label', () => {
    assert.match(globalStyles, /\.resource-calendar-board-checkbox \{[\s\S]*?--gui-checkbox-icon-transform: none;/);
    assert.match(globalStyles, /\.resource-calendar-board-checkbox > div \{[\s\S]*?align-items: center;/);
    assert.match(globalStyles, /\.resource-calendar-board-checkbox > div > div:first-child \{[\s\S]*?margin-top: -2px;/);
});

test('uses regular date-filter text and token-based shortcut hover', () => {
    assert.match(globalStyles, /\.resource-calendar-board-date-filter \{[^}]*font-weight: 400;/);
    assert.match(globalStyles, /\.resource-calendar-board-date-shortcuts \{[\s\S]*?grid-template-columns: repeat\(7, minmax\(0, 1fr\)\);/);
    assert.match(globalStyles, /\.resource-calendar-board-date-shortcut \{[\s\S]*?font-weight: 400;/);
    assert.match(globalStyles, /\.resource-calendar-board-date-shortcut:hover \{[^}]*background: var\(--color-bg-tertiary\);/);
});

test('matches the annotated demand hover card meta typography and spacing', () => {
    const scheduleDemandHoverSource = readFileSync(new URL('./ScheduleDemandHover.tsx', import.meta.url), 'utf8');

    assert.match(globalStyles, /\.resource-calendar-demand-hover-floating \{[\s\S]*?padding: 12px;/);
    assert.match(globalStyles, /\.resource-calendar-demand-hover-floating \{[\s\S]*?box-shadow: 0 4px 14px rgba\(0, 0, 0, 0\.08\);/);
    assert.match(globalStyles, /\.resource-calendar-demand-hover-floating \{[\s\S]*?border: 1px solid var\(--color-line-divider-strong, #f2f3f4\);/);
    assert.match(globalStyles, /\.resource-calendar-demand-hover-meta \{[\s\S]*?font-size: 12px;/);
    assert.match(
        globalStyles,
        /\.resource-calendar-demand-hover-owner,[\s\S]*?font-size: 12px;[\s\S]*?gap: 4px;/,
    );
    assert.match(globalStyles, /\.resource-calendar-demand-hover-avatar,[\s\S]*?width: 14px !important;/);
    assert.match(globalStyles, /\.resource-calendar-demand-hover-time-icon \{[\s\S]*?width: 12px;/);
    assert.match(scheduleDemandHoverSource, /<Avatar size=\{14\}/);
});

test('opens unscheduled requirements and bugs from a nearby dropdown panel that stays open beside the detail drawer', () => {
    const boardSource = readFileSync(new URL('./ResourceCalendarBoard.tsx', import.meta.url), 'utf8');
    const rowSource = readFileSync(new URL('./SchedulePersonRow.tsx', import.meta.url), 'utf8');
    const panelSource = readFileSync(new URL('./PersonDropdownPanel.tsx', import.meta.url), 'utf8');

    assert.match(panelSource, /import \{ Popover \} from '@gate\/popover'/);
    assert.match(panelSource, /mode="controlled"[\s\S]*?position="bottom-start"/);
    // 详情抽屉打开期间，点外部与 Esc 都不收起面板；面板层级低于抽屉，不遮挡抽屉
    assert.match(panelSource, /if \(isDetailDrawerOpen\(\)\) return;\s*onCloseRef\.current\(\);/);
    assert.match(panelSource, /event\.key !== 'Escape' \|\| event\.defaultPrevented \|\| isDetailDrawerOpen\(\)/);
    assert.match(panelSource, /zIndex=\{1001\}/);
    assert.match(rowSource, /<PersonDropdownPanel[\s\S]*?<BugList[\s\S]*?<UnscheduledDemandList/);
    assert.doesNotMatch(boardSource, /UnscheduledDemandsModal|BugDrawer\b|activeBugPerson/);
    // 选中一项只打开详情，不收起面板；当前打开项在面板中高亮
    assert.doesNotMatch(readFileSync(new URL('./UnscheduledDemandList.tsx', import.meta.url), 'utf8'), /close\(/);
    assert.match(readFileSync(new URL('./UnscheduledDemandList.tsx', import.meta.url), 'utf8'), /aria-current=\{active \|\| undefined\}/);
    assert.match(readFileSync(new URL('./BugList.tsx', import.meta.url), 'utf8'), /aria-current=\{bug\.bugId === activeBugId \|\| undefined\}/);
    assert.match(boardSource, /activeRequirementId=\{activeRequirementPreview\?\.requirementId\}[\s\S]*?activeBugId=\{activeBugId\}/);
});

test('requirement preview opened from the unscheduled panel can step through that person\'s unscheduled list', () => {
    const boardSource = readFileSync(new URL('./ResourceCalendarBoard.tsx', import.meta.url), 'utf8');

    assert.match(boardSource, /const openUnscheduledRequirementPreview = \(person: SchedulePerson, row: UnscheduledDemandTableRow\) => \{[\s\S]*?setPreviewRequirementIds\(/);
    assert.match(boardSource, /const openBarRequirementPreview = [\s\S]*?setPreviewRequirementIds\(\[\]\)/);
    assert.match(boardSource, /<RequirementDetailPreviewDrawer[\s\S]*?requirementIds=\{previewRequirementIds\}[\s\S]*?showNavigation=\{previewRequirementIds\.length > 1\}[\s\S]*?zIndex=\{1002\}/);
});

test('opens bug detail in a preview drawer instead of navigating away from the calendar board', () => {
    const boardSource = readFileSync(new URL('./ResourceCalendarBoard.tsx', import.meta.url), 'utf8');

    assert.match(boardSource, /<BugDetailPreviewDrawer/);
    assert.match(boardSource, /const \[activeBugId, setActiveBugId\]/);
    assert.match(boardSource, /const \[previewBugIds, setPreviewBugIds\]/);
    assert.match(boardSource, /const openBugDetail = \(person: SchedulePerson, bug: ScheduleBug\) => \{[\s\S]*?setPreviewBugIds\(sortScheduleBugs/);
    assert.match(boardSource, /const closeBugDetail = \(\) => \{[\s\S]*?setActiveBugId\(null\)/);
    assert.match(boardSource, /if \(!open\) closeBugDetail\(\)/);
    assert.match(boardSource, /bugIds=\{previewBugIds\}/);
    assert.doesNotMatch(boardSource, /navigate\(`\/project-space\/bugs\/\$\{encodeURIComponent\(bug\.bugId\)\}/);
    assert.match(boardSource, /onOpenBug=\{openBugDetail\}/);
});

test('view name column shows a pointer cursor', () => {
    const columnsSource = readFileSync(new URL('./viewListColumns.tsx', import.meta.url), 'utf8');
    assert.match(columnsSource, /className="max-w-full min-w-0 cursor-pointer truncate/);
});
