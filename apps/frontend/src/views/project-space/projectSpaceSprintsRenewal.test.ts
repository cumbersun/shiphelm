import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const source = readFileSync(new URL('./ProjectSpaceSprintsPage.tsx', import.meta.url), 'utf8');
const styles = readFileSync(new URL('../../index.css', import.meta.url), 'utf8');

test('aligns the sprint create modal with the Codrive V5 Figma components', () => {
    assert.match(source, /Modal as GateModal/);
    assert.match(source, /<GateModal[\s\S]*?type="md"/);
    assert.match(source, /data-node-id=\{isWeek \? '2342:321406' : '2342:321516'\}/);
    assert.match(source, /迭代类型[\s\S]*?迭代序号[\s\S]*?时间周期/);
    assert.match(source, /aria-label=\{`迭代类型：\$\{typeLabel\}`\}><SprintTypeTag type=\{type\}/);
    assert.match(source, /<GateInput htmlType="number"[\s\S]*?size="md"/);
    assert.match(source, /<GateModal\.Footer>[\s\S]*?<GateButton type="secondary" size="md"[\s\S]*?<GateButton type="primary" size="md"/);
});

test('uses the Gate date range picker without changing the iteration payload format', () => {
    assert.match(source, /DatePickerDesktop,[\s\S]*?DateRangePickerDesktop,[\s\S]*?type DateRangePickerRef/);
    assert.match(source, /<DateRangePickerDesktop[\s\S]*?inputFormat="YYYY-MM-DD"/);
    assert.match(source, /startTimePlaceholder="开始日期"/);
    assert.match(source, /endTimePlaceholder="结束日期"/);
    assert.match(source, /allowSingleDateInRange/);
    assert.match(source, /withinPortal[\s\S]*?modal[\s\S]*?zIndex=\{240\}/);
    assert.match(source, /ref=\{datePickerRef\}/);
    assert.match(source, /onDropdownOpen=\{\(\) => setDatePickerOpen\(true\)\}/);
    assert.match(source, /onDropdownClose=\{\(\) => setDatePickerOpen\(false\)\}/);
    assert.match(source, /handleDatePickerEscape[\s\S]*?datePickerRef\.current\?\.closeDropdown\(\)/);
    assert.match(source, /closeOnEscape=\{!createMutation\.isPending && !datePickerOpen\}/);
    assert.match(source, /validateFields\(\)\.catch\(\(\) => null\)[\s\S]*?if \(!values\) return/);
    assert.match(source, /startDate: dayjs\(start\)\.format\('YYYY-MM-DD'\)/);
    assert.match(source, /endDate: dayjs\(end\)\.format\('YYYY-MM-DD'\)/);
    assert.doesNotMatch(
        source,
        /function SprintCreateModal[\s\S]*?<DatePicker\.RangePicker[\s\S]*?function buildCalendarQuery/,
    );
});

test('aligns the auto-generate modal and its parameter controls with the V5 design', () => {
    const autoGenerateModal = source.match(/function AutoGenerateModal[\s\S]*?function SprintCreateModal/)?.[0] ?? '';
    const autoGenerateSteps = source.match(/function AutoGenerateSteps[\s\S]*?function isWorkday/)?.[0] ?? '';
    const previewTimeline = source.match(/function AutoGeneratePreviewTimeline[\s\S]*?function SprintCalendarTimeline/)?.[0] ?? '';

    assert.equal((autoGenerateSteps.match(/leading-none/g) ?? []).length, 2);
    assert.match(autoGenerateSteps, /className="inline-flex h-\[28px\]/);
    assert.doesNotMatch(autoGenerateSteps, /className="inline-flex h-7/);
    assert.match(autoGenerateModal, /<GateModal[\s\S]*?type="lg"/);
    assert.match(autoGenerateModal, /data-node-id="2342:322018"/);
    assert.match(autoGenerateModal, /width: 840[\s\S]*?maxHeight: 'min\(680px, calc\(100vh - 32px\)\)'[\s\S]*?flex: '0 0 840px'/);
    assert.match(autoGenerateModal, /<AutoGenerateSteps step=\{step\}/);
    assert.match(autoGenerateSteps, /step === 2 \? <Check size=\{11\}/);
    assert.match(autoGenerateSteps, /step === 1 \? '[^']*color-text-text-primary[^']*' : 'text-\[var\(--color-text-text-success,#2BC235\)\]'/);
    assert.match(autoGenerateSteps, /step === 1 \? 'bg-\[var\(--color-bg-inverse-primary,var\(--app-text\)\)\]' : 'bg-\[var\(--color-text-text-success,#2BC235\)\]'/);
    assert.doesNotMatch(autoGenerateSteps, /bg-emerald-/);
    assert.match(autoGenerateModal, /data-node-id="2338:305475"/);
    assert.match(autoGenerateModal, /迭代类型[\s\S]*?首个迭代开始日[\s\S]*?生成个数/);
    assert.match(autoGenerateModal, /<DatePickerDesktop[\s\S]*?inputFormat="YYYY-MM-DD"/);
    assert.match(autoGenerateModal, /<GateInput htmlType="number" size="md"/);
    assert.match(`${autoGenerateModal}\n${previewTimeline}`, /迭代\/类型[\s\S]*?周\$\{weekdayText\[day\.day\(\)\]\} \$\{day\.format\('M\/D'\)\}/);
    assert.match(previewTimeline, /<AutoGenerateCalendarLegend type=\{type\}/);
    assert.match(autoGenerateModal, /收起编辑[\s\S]*?编辑迭代日历[\s\S]*?<IterationCalendarEditTable/);
    assert.match(autoGenerateModal, /<GateModal\.Footer>[\s\S]*?取消[\s\S]*?上一步[\s\S]*?生成迭代列表/);
    assert.doesNotMatch(autoGenerateModal, /<Modal\b|<DatePicker\b|<Input\b/);
});

test('uses the Gate date range component for both generated-calendar list filters', () => {
    const sprintSection = source.match(/function SprintSection[\s\S]*?function AutoGenerateModal/)?.[0] ?? '';
    const calendarFilter = sprintSection.match(/<DateRangePickerDesktop[\s\S]*?\/>/)?.[0] ?? '';

    assert.match(sprintSection, /type="secondary"[\s\S]*?size="xs"[\s\S]*?h=\{32\}[\s\S]*?自动生成迭代日历/);
    assert.match(source, /<CreateButton size="xs" h=\{32\}[\s\S]*?新建单周迭代/);
    assert.match(sprintSection, /<DateRangePickerDesktop/);
    assert.match(sprintSection, /w-\[240px\][\s\S]*?<DateRangePickerDesktop/);
    assert.match(calendarFilter, /size="xs"[\s\S]*?h="32px"[\s\S]*?w="100%"/);
    assert.match(sprintSection, /<GateSelect[\s\S]*?size="xs"[\s\S]*?h=\{32\}[\s\S]*?value=\{source\}/);
    assert.match(sprintSection, /startTimePlaceholder="开始日期"/);
    assert.match(sprintSection, /endTimePlaceholder="结束日期"/);
    assert.doesNotMatch(sprintSection, /<DatePicker\.RangePicker/);
});

test('defaults generated-calendar filters to the current month and caps manual ranges at 90 days', () => {
    const sprintSection = source.match(/function SprintSection[\s\S]*?function AutoGenerateModal/)?.[0] ?? '';
    const calendarFilter = sprintSection.match(/<DateRangePickerDesktop[\s\S]*?\/>/)?.[0] ?? '';

    assert.match(source, /CALENDAR_FILTER_MAX_DAYS,[\s\S]*?buildCalendarQuery,[\s\S]*?createDefaultCalendarRange,[\s\S]*?getCalendarRangeDays/);
    assert.equal((source.match(/useState<[\s\S]*?>\(createDefaultCalendarRange\)/g) ?? []).length, 2);
    assert.match(calendarFilter, /withClear=\{false\}/);
    assert.match(calendarFilter, /allowSingleDateInRange/);
    assert.match(sprintSection, /const \[calendarDraftRange, setCalendarDraftRange\] = useState\(calendarRange\)/);
    assert.match(calendarFilter, /calendarDraftRange\?\.\[0\]\?\.toDate\(\)/);
    assert.match(
        calendarFilter,
        /setCalendarDraftRange\(nextRange\);[\s\S]*?const \[nextStart, nextEnd\] = nextRange;[\s\S]*?if \(!nextStart \|\| !nextEnd\) return;[\s\S]*?getCalendarRangeDays\(\[nextStart, nextEnd\]\)/,
    );
    assert.match(calendarFilter, /setCalendarDraftRange\(calendarRange\);[\s\S]*?onCalendarRangeChange\(nextRange\)/);
    assert.match(calendarFilter, /日期范围最多选择 90 天/);
});

test('uses Gate date ranges for every editable iteration phase', () => {
    const editTable = source.match(/function IterationCalendarEditTable[\s\S]*?function SprintSection/)?.[0] ?? '';
    const autoGenerateModal = source.match(/function AutoGenerateModal[\s\S]*?function SprintCreateModal/)?.[0] ?? '';

    assert.match(editTable, /<table className="w-full min-w-max/);
    assert.match(
        editTable,
        /<GateInput[\s\S]*?type="primary"[\s\S]*?size="sm"[\s\S]*?h=\{32\}[\s\S]*?fw=\{600\}[\s\S]*?value=\{formatIterationName\(item\.iteration\)\}[\s\S]*?readOnly/,
    );
    assert.match(
        editTable,
        /<th className="sticky[^"]*!h-\[28px\] !min-h-\[28px\][^"]*!rounded-l-\[4px\][^"]*!bg-\[var\(--color-bg-secondary,#FAFAFA\)\][^"]*!px-2 !py-0[^"]*!text-\[12px\][^"]*!font-normal[^"]*!text-\[var\(--color-text-text-secondary,var\(--app-text-secondary,#84888c\)\)\]"/,
    );
    assert.match(
        editTable,
        /<th key=\{phase\.key\} className="[^"]*!h-\[28px\] !min-h-\[28px\][^"]*!bg-\[var\(--color-bg-secondary,#FAFAFA\)\][^"]*!px-2 !py-0[^"]*!text-\[12px\][^"]*!font-normal[^"]*!text-\[var\(--color-text-text-secondary,var\(--app-text-secondary,#84888c\)\)\][^"]*last:!rounded-r-\[4px\]"/,
    );
    assert.doesNotMatch(editTable, /<Input[\s\S]*?formatIterationName\(item\.iteration\)/);
    assert.match(editTable, /<DateRangePickerDesktop/);
    assert.match(editTable, /defaultValue=\{\[[\s\S]*?toDate\(\)[\s\S]*?toDate\(\)/);
    assert.match(editTable, /inputFormat="YYYY\/MM\/DD"[\s\S]*?size="sm"[\s\S]*?w="240px"[\s\S]*?withClear=\{false\}/);
    assert.match(editTable, /allowSingleDateInRange[\s\S]*?withinPortal[\s\S]*?modal[\s\S]*?zIndex=\{240\}/);
    assert.match(editTable, /if \(!dates\[0\] \|\| !dates\[1\]\) return;[\s\S]*?dayjs\(dates\[0\]\)[\s\S]*?dayjs\(dates\[1\]\)/);
    assert.doesNotMatch(editTable, /<DatePicker\.RangePicker/);
    assert.match(editTable, /<GateTag[\s\S]*?>\s*手动\s*<\/GateTag>/);
    assert.doesNotMatch(editTable, /bg-amber-50/);
    assert.doesNotMatch(source, /import \{[^}]*\bTag\b[^}]*\} from 'antd'/);
    assert.match(autoGenerateModal, /phaseDatePickerOpen[\s\S]*?closeOnEscape=.*!phaseDatePickerOpen/);
    assert.match(autoGenerateModal, /onDatePickerOpenChange=\{setPhaseDatePickerOpen\}/);
});

test('keeps editable iteration calendars borderless without changing preview calendar separators', () => {
    const editTable = source.match(/function IterationCalendarEditTable[\s\S]*?function SprintSection/)?.[0] ?? '';
    const calendarTimeline = source.match(/function SprintCalendarTimeline[\s\S]*?function IterationCalendarEditTable/)?.[0] ?? '';

    assert.doesNotMatch(editTable, /border-b|border-r|border-solid|border-\[#f2f3f4\]/);
    assert.doesNotMatch(
        source,
        /<div className="overflow-hidden rounded-lg border border-\[var\(--app-border\)\]">\s*<IterationCalendarEditTable/,
    );
    assert.match(calendarTimeline, /<DataTable[\s\S]*?bordered[\s\S]*?withColumnBorders/);
});

test('uses a single iteration/type header for generated calendar timelines', () => {
    const calendarTimeline = source.match(/function SprintCalendarTimeline[\s\S]*?function IterationCalendarEditTable/)?.[0] ?? '';

    assert.match(calendarTimeline, /迭代\/类型/);
    assert.match(calendarTimeline, /header: `周\$\{weekdayText\[day\.day\(\)\]\} \$\{day\.format\('M\/D'\)\}`/);
    assert.match(source, /const calendarLabelColumnWidth = 136/);
    assert.match(source, /const calendarDayColumnWidth = 100/);
    assert.match(calendarTimeline, /headerClassName: '!h-\[28px\] !min-h-\[28px\]/);
    assert.match(calendarTimeline, /cellClassName: '!h-\[54px\] !min-h-\[54px\]/);
    assert.doesNotMatch(calendarTimeline, />\s*迭代\s*<\/div>/);
    assert.doesNotMatch(calendarTimeline, />\s*类型\s*<\/div>/);
});

test('styles calendar source labels as compact soft-background badges', () => {
    const calendarTimeline = source.match(/function SprintCalendarTimeline[\s\S]*?function IterationCalendarEditTable/)?.[0] ?? '';

    assert.match(calendarTimeline, /inline-flex w-fit items-center rounded-\[2px\]/);
    assert.match(calendarTimeline, /bg-\[var\(--color-cmpt-button-soft,#f5f6f7\)\]/);
    assert.match(calendarTimeline, /px-1 py-0\.5 text-\[11px\] leading-\[1\.3\]/);
    assert.match(calendarTimeline, /color-text-text-tertiary/);
});

test('keeps generated calendar headers and iteration columns on the shared content surface', () => {
    const calendarTimeline = source.match(/function SprintCalendarTimeline[\s\S]*?function IterationCalendarEditTable/)?.[0] ?? '';
    const whiteSurface = 'bg-[var(--project-space-content-bg,var(--color-bg-primary))]';

    assert.match(calendarTimeline, /headerClassName: '!h-\[28px\] !min-h-\[28px\] !bg-\[var\(--project-space-content-bg,var\(--color-bg-primary\)\)\]/);
    assert.match(calendarTimeline, /releaseHeaderClass \|\| '!bg-\[var\(--project-space-content-bg,var\(--color-bg-primary\)\)\]'/);
    assert.doesNotMatch(calendarTimeline, /!bg-\[var\(--project-space-content-bg,var\(--color-bg-primary\)\)\] \$\{getReleaseHeaderClass/);
    assert.match(calendarTimeline, /cellClassName: '!h-\[54px\] !min-h-\[54px\] !bg-\[var\(--project-space-content-bg,var\(--color-bg-primary\)\)\]/);
    assert.ok((calendarTimeline.match(new RegExp(whiteSurface.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'), 'g')) ?? []).length >= 3);
    assert.doesNotMatch(calendarTimeline, /grid bg-\[var\(--app-surface-alt\)\]/);
    assert.doesNotMatch(calendarTimeline, /bg-\[var\(--app-surface-alt\)\] px-3/);
});

test('keeps calendar grid separators while leaving the sprint list rows unseparated', () => {
    const sprintTable = source.match(/function SprintTable[\s\S]*?function getPhaseDescription/)?.[0] ?? '';
    const calendarTimeline = source.match(/function SprintCalendarTimeline[\s\S]*?function IterationCalendarEditTable/)?.[0] ?? '';

    assert.match(sprintTable, /<DataTable[\s\S]*?data=\{rows\}[\s\S]*?columns=\{columns\}/);
    assert.match(sprintTable, /createDataTableColumn<SprintRow>/);
    assert.match(sprintTable, /bordered=\{false\}/);
    assert.match(sprintTable, /hoverable=\{false\}/);
    assert.match(sprintTable, /className=\{tableStyles\.table\}/);
    assert.match(source, /import tableStyles from '@\/components\/advanced-entity\/ManagementTableHeader\.module\.css'/);
    assert.doesNotMatch(sprintTable, /\[--color-bg-secondary:#f5f6f7\]/);
    assert.match(calendarTimeline, /<DataTable[\s\S]*?bordered[\s\S]*?withColumnBorders[\s\S]*?hoverable=\{false\}/);
    assert.match(calendarTimeline, /colSpan: \(\{ row \}\) =>/);
    assert.doesNotMatch(calendarTimeline, /border-r|border-t|gridTemplateColumns/);
    assert.doesNotMatch(sprintTable, /gridTemplateColumns|rows\.map/);
});

test('uses the shared section title, icon-only edit action, compact calendar header, and table loading states', () => {
    const sprintSection = source.match(/function SprintSection[\s\S]*?function AutoGenerateModal/)?.[0] ?? '';
    const calendarTimeline = source.match(/function SprintCalendarTimeline[\s\S]*?function IterationCalendarEditTable/)?.[0] ?? '';
    const sprintTable = source.match(/function SprintTable[\s\S]*?function getPhaseDescription/)?.[0] ?? '';

    assert.match(sprintSection, /<SectionHeaderTitle title="已经生成的迭代日历" \/>/);
    assert.match(sprintSection, /<SectionHeaderTitle title="迭代列表" \/>/);
    assert.match(
        sprintSection,
        /<GateButton[\s\S]*?h=\{28\}[\s\S]*?w=\{28\}[\s\S]*?p=\{0\}[\s\S]*?radius=\{99\}[\s\S]*?aria-label="编辑迭代日历"[\s\S]*?<CalendarEditIcon \/>[\s\S]*?<\/GateButton>/,
    );
    assert.doesNotMatch(sprintSection, /<CalendarEditIcon \/>[\s\S]*?编辑[\s\S]*?<\/GateButton>/);
    assert.equal((calendarTimeline.match(/!h-\[28px\] !min-h-\[28px\]/g) ?? []).length, 2);
    assert.doesNotMatch(calendarTimeline, /!h-8 !min-h-8/);
    assert.match(calendarTimeline, /if \(!loading && \(rows\.length === 0 \|\| calendarDays\.length === 0\)\)/);
    assert.match(calendarTimeline, /loading=\{loading\}[\s\S]*?loadingVariant="skeleton"/);
    assert.match(sprintTable, /if \(!loading && rows\.length === 0\)/);
    assert.match(sprintTable, /loading=\{loading\}[\s\S]*?loadingVariant="skeleton"/);
    assert.doesNotMatch(sprintSection, /<Spin spinning=\{Boolean\(loading\)\}>/);
});

test('aligns the time-node detail and edit modal with the V5 design', () => {
    const detailModal = source.match(/function SprintDetailModal[\s\S]*?function CalendarLegend/)?.[0] ?? '';
    const typeTag = source.match(/function SprintTypeTag[\s\S]*?function CalendarBlank/)?.[0] ?? '';
    const calendarTimeline = source.match(/function SprintCalendarTimeline[\s\S]*?function IterationCalendarEditTable/)?.[0] ?? '';

    assert.match(detailModal, /<GateModal[\s\S]*?opened=\{open\}[\s\S]*?type="lg"/);
    assert.match(detailModal, /data-node-id="2338:302806"/);
    assert.match(detailModal, /title=\{<span className="text-\[20px\] font-semibold/);
    assert.match(detailModal, /!w-\[840px\]/);
    assert.match(detailModal, /content: \{ width: 840,[\s\S]*?maxHeight: 'calc\(100vh - 32px\)'[\s\S]*?flex: '0 1 840px'/);
    assert.match(detailModal, /body: \{ minHeight: 0, overflowY: 'auto' \}/);
    assert.match(detailModal, /flex min-w-0 flex-col gap-\[4px\][\s\S]*?text-\[14px\] font-medium/);
    assert.match(detailModal, /开发周期 \{visibleRow\.period\}[\s\S]*?<Avatar[\s\S]*?visibleRow\.creator/);
    assert.match(detailModal, /<span className="truncate text-\[var\(--color-text-text-secondary/);
    assert.match(detailModal, /<SprintTypeTag type=\{visibleRow\.type\}[\s\S]*?visibleRow\.sourceLabel/);
    assert.match(typeTag, /<UiTag variant="priority" tone="p2">[\s\S]*?单周/);
    assert.match(detailModal, /<UiTag variant="status" tone=\{visibleRow\.source === 'auto' \? 'success' : 'warning'\}>/);
    assert.match(detailModal, /<SprintCalendarTimeline rows=\{\[visibleRow\]\} type=\{visibleRow\.type\} hideVerticalScrollbar \/>/);
    assert.match(calendarTimeline, /hideVerticalScrollbar\?: boolean/);
    assert.match(calendarTimeline, /bodyClassName=\{hideVerticalScrollbar \? '!overflow-x-auto !overflow-y-hidden' : undefined\}/);
    assert.match(detailModal, /阶段[\s\S]*?开始日[\s\S]*?结束日[\s\S]*?说明/);
    assert.match(detailModal, /grid h-\[28px\] min-h-\[28px\][\s\S]*?rounded-\[4px\][\s\S]*?bg-\[var\(--color-bg-secondary,#FAFAFA\)\][\s\S]*?text-\[12px\] font-normal[\s\S]*?color-text-text-secondary/);
    assert.match(detailModal, /grid min-h-11[\s\S]*?text-\[13px\] font-normal[\s\S]*?color-text-text-primary/);
    assert.match(detailModal, /<div className="font-normal">\{phase\.name\}<\/div>/);
    assert.doesNotMatch(detailModal, /getPhaseDescription\(phase\)[\s\S]*?app-text-muted/);
    assert.equal((detailModal.match(/<DatePickerDesktop/g) ?? []).length, 2);
    assert.match(detailModal, /maxDate=\{dayjs\(phase\.endDate\)\.toDate\(\)\}/);
    assert.match(detailModal, /minDate=\{dayjs\(phase\.startDate\)\.toDate\(\)\}/);
    assert.match(detailModal, /inputFormat="YYYY\/MM\/DD"[\s\S]*?withinPortal[\s\S]*?modal[\s\S]*?zIndex=\{240\}/);
    assert.match(detailModal, /<GateModal\.Footer>[\s\S]*?取消编辑[\s\S]*?保存时间节点[\s\S]*?编辑时间节点/);
    assert.match(detailModal, /phases: draftItem\.phases\.map[\s\S]*?startDate: phase\.startDate[\s\S]*?endDate: phase\.endDate/);
    assert.doesNotMatch(detailModal, /<Modal\b|<DatePicker\.RangePicker|>关闭</);
});

test('uses the Figma phase palette for calendar bars, release headers, and legends', () => {
    const phaseStyle = source.match(/function getPhaseStyle[\s\S]*?function getReleaseHeaderClass/)?.[0] ?? '';
    const releaseHeader = source.match(/function getReleaseHeaderClass[\s\S]*?function getPhaseGridRange/)?.[0] ?? '';
    const calendarLegend = source.match(/function CalendarLegend[\s\S]*?function SprintCalendarTimeline/)?.[0] ?? '';
    const autoLegend = source.match(/function AutoGenerateCalendarLegend[\s\S]*?function SprintCalendarTimeline/)?.[0] ?? '';

    for (const token of [
        'requirement-sort',
        'design',
        'review',
        'planning',
        'execution',
        'retrospective',
        'other-release',
    ]) {
        assert.match(phaseStyle, new RegExp(`codrive-v5-iteration-${token}`));
    }
    assert.match(phaseStyle, /codrive-v5-iteration-text/);
    assert.match(releaseHeader, /codrive-v5-iteration-app-release/);
    assert.match(releaseHeader, /codrive-v5-iteration-other-release/);
    assert.match(releaseHeader, /day\.day\(\) === 4[^\n]*codrive-v5-iteration-other-release[^\n]*!text-white/);
    for (const token of [
        'requirement-sort',
        'design',
        'review',
        'planning',
        'execution',
        'retrospective',
        'app-release',
        'other-release',
    ]) {
        assert.match(`${calendarLegend}\n${autoLegend}`, new RegExp(`codrive-v5-iteration-${token}`));
    }
    assert.doesNotMatch(`${calendarLegend}\n${autoLegend}`, /bg-(pink|purple|red|sky|yellow|emerald|blue)-/);
    assert.match(source, /bg-\[var\(--codrive-v5-iteration-legend-bg\)\]/);
    assert.match(source, /gap-4 text-\[12px\] leading-\[130%\] text-\[var\(--codrive-v5-iteration-text\)\]/);
    assert.match(source, /bg-\[var\(--codrive-v5-iteration-legend-bg\)\] px-3 py-2 text-\[12px\] leading-\[130%\]/);
    assert.doesNotMatch(source, /border-t border-\[var\(--app-border\)\] bg-\[var\(--codrive-v5-iteration-legend-bg\)\]/);
    for (const [token, color] of [
        ['legend-bg', '#fafafa'],
        ['requirement-sort', '#faf1d3'],
        ['design', '#fddeed'],
        ['review', '#d9f1fb'],
        ['planning', '#edf6c9'],
        ['execution', '#ece2fa'],
        ['retrospective', '#dfe0e3'],
        ['app-release', '#f7594b'],
        ['other-release', '#febe00'],
    ]) {
        assert.match(styles, new RegExp(`--codrive-v5-iteration-${token}:\\s*${color}`));
    }
    for (const [token, color] of [
        ['requirement-sort', '#605739'],
        ['design', '#593949'],
        ['review', '#284c5a'],
        ['planning', '#565b3f'],
        ['execution', '#551144'],
        ['retrospective', '#323b57'],
    ]) {
        assert.match(styles, new RegExp(`--codrive-v5-iteration-${token}:\\s*${color}`, 'i'));
    }
    assert.match(styles, /--codrive-v5-iteration-legend-bg:\s*var\(--app-surface-alt\)/);
    assert.match(styles, /--codrive-v5-iteration-text:\s*var\(--app-text\)/);
});

test('uses the exact Codrive category swatches in light and dark themes', () => {
    for (const [token, light, dark] of [
        ['cyan', '#D9F1FB', '#284C5A'],
        ['teal', '#D7F6F2', '#426B66'],
        ['green', '#DAF5D8', '#456943'],
        ['purple', '#ECE2FA', '#551144'],
        ['indigo', '#E1EAFD', '#3B475F'],
        ['olive', '#EDF6C9', '#565B3F'],
        ['amber', '#FAF1D3', '#605739'],
        ['pink', '#FDDEED', '#593949'],
        ['slate', '#DFE0E3', '#323B57'],
    ]) {
        assert.match(styles, new RegExp(`--codrive-v5-tag-category-${token}-bg:\\s*${light}`, 'i'));
        assert.match(styles, new RegExp(`--codrive-v5-tag-category-${token}-bg:\\s*${dark}`, 'i'));
    }
});

test('uses the same Gate UI bordered table format inside the auto-generate preview', () => {
    const autoGenerateModal = source.match(/function AutoGenerateModal[\s\S]*?function SprintCreateModal/)?.[0] ?? '';
    const previewTimeline = source.match(/function AutoGeneratePreviewTimeline[\s\S]*?function SprintCalendarTimeline/)?.[0] ?? '';

    assert.match(autoGenerateModal, /<AutoGeneratePreviewTimeline[\s\S]*?rows=\{previewRows\}[\s\S]*?days=\{previewDays\}/);
    assert.match(previewTimeline, /<DataTable[\s\S]*?bordered[\s\S]*?withColumnBorders[\s\S]*?surface/);
    assert.match(previewTimeline, /className="\[--color-border-subtle:var\(--color-line-border-subtle\)\]"/);
    assert.match(previewTimeline, /footer=\{\([\s\S]*?<AutoGenerateCalendarLegend type=\{type\} \/>/);
    assert.doesNotMatch(autoGenerateModal, /gridTemplateColumns: `104px repeat/);
});
