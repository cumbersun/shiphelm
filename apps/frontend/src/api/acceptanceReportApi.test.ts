import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const source = readFileSync(new URL('./acceptanceReportApi.ts', import.meta.url), 'utf8');
const taskViewSource = readFileSync(new URL('../views/requirement-lifecycle/work-item-execution-v5/WorkItemExecutionViewV5.tsx', import.meta.url), 'utf8');
const taskPageSource = readFileSync(new URL('../views/requirement-lifecycle/work-item-execution-v5/WorkItemExecutionPageV5.tsx', import.meta.url), 'utf8');
const acceptanceViewSource = readFileSync(new URL('../views/requirement-lifecycle/acceptance-report/AcceptanceReportView.tsx', import.meta.url), 'utf8');
const acceptanceWorkspaceSource = readFileSync(new URL('../views/requirement-lifecycle/work-item-execution-v5/AcceptanceReportWorkspace.tsx', import.meta.url), 'utf8');
const acceptanceWorkspaceStyles = readFileSync(new URL('../views/requirement-lifecycle/work-item-execution-v5/AcceptanceReportWorkspace.css', import.meta.url), 'utf8');
const taskPanelSource = readFileSync(new URL('../views/requirement-lifecycle/TaskManagementPanelV5.tsx', import.meta.url), 'utf8');

test('acceptance report API supports fixed PD task titles and PD tasks on the three acceptance nodes', () => {
	assert.match(source, /'PD验收', 'PD预发验收', 'PD线上验收'/);
	assert.match(source, /'测试验证', '预发验证', '生产发布'/);
	assert.match(source, /member\.roleKey.*=== 'PD'/);
    assert.match(source, /get<AcceptanceReport>\(`\/api\/acceptance-work-items\/\$\{encodeURIComponent\(workItemId\)\}\/report`\)/);
    assert.match(source, /function hasSubmittedAcceptanceReport\(report: Pick<AcceptanceReport, 'submissionCount' \| 'lastSubmittedAt'>\): boolean/);
    assert.match(source, /return report\.submissionCount > 0 && Boolean\(report\.lastSubmittedAt\)/);
    assert.match(source, /put<AcceptanceReport>\(`\/api\/acceptance-work-items\/\$\{encodeURIComponent\(workItemId\)\}\/report`/);
	assert.match(source, /get<\{ reports: AcceptanceReportDocument\[\] \}>\(\s*`\/api\/requirements\/\$\{encodeURIComponent\(requirementId\)\}\/acceptance-reports`/);
	assert.match(source, /documentType: 'ACCEPTANCE_REPORT'/);
});

test('acceptance tasks use their own view instead of the shared work-item drawer', () => {
    assert.doesNotMatch(taskViewSource, /AcceptanceReport/);
    assert.match(taskPageSource, /<AcceptanceReportView/);
	assert.match(taskPageSource, /isAcceptanceWorkItem\(workItemQuery\.data, requirementQuery\.data\)/);
    assert.doesNotMatch(acceptanceViewSource, /ActivityTimelinePanel|WorkItemExecutionSidebar|WorkItemExecutionDocumentsPanel/);
});

test('an acceptance task requires a submitted report unless the completion policy grants an exemption', () => {
    assert.match(taskPanelSource, /isAcceptanceWorkItem\(item, req\)/);
    assert.match(taskPanelSource, /report\.canCompleteWithoutReport === true \|\| hasSubmittedAcceptanceReport\(report\)/);
    assert.match(taskPanelSource, /setPendingAcceptanceReportWorkItem\(item\)/);
    assert.match(taskPanelSource, /description="请先完成验收报告"/);
    assert.match(taskPanelSource, /confirmText="去填写"/);
    assert.match(taskPanelSource, /onOpenCard\(itemCardId\(item\), item\.id\)/);
    assert.doesNotMatch(taskPanelSource, /if \(!hasAny && hasSubmittedReport\)/);
    assert.match(source, /invalidateQueries\(\{ queryKey: \['work-item', workItemId\] \}\)/);
});

test('acceptance report controls use Gate UI instead of Ant Design', () => {
    assert.match(acceptanceWorkspaceSource, /from '@gate\/gate-ui'/);
    assert.doesNotMatch(acceptanceWorkspaceSource, /from 'antd'/);
    assert.match(acceptanceWorkspaceSource, /showNotification/);
    assert.match(acceptanceViewSource, /from '@gate\/gate-ui'/);
    assert.doesNotMatch(acceptanceViewSource, /from 'antd'/);
});

test('acceptance report renders basic information and checklist as document tables', () => {
    assert.match(acceptanceWorkspaceSource, /function BasicInfoTable/);
    assert.match(acceptanceWorkspaceSource, /function ChecklistTable/);
    assert.match(acceptanceWorkspaceSource, /scope="rowgroup" rowSpan=\{group\.items\.length\}/);
    assert.match(acceptanceWorkspaceSource, /text-\[13px\] font-normal leading-5 text-\[var\(--color-text-text-primary,#202124\)\]">\{item\.text\}/);
    assert.match(acceptanceWorkspaceSource, /acceptance-basic-info-editor/);
    assert.match(acceptanceWorkspaceSource, /<ScopeTableEditor readOnly=\{readOnly\} title="2\.1 核心流程"/);
});

test('acceptance report uses rich text results and the requirement open Bug list', () => {
    assert.match(acceptanceWorkspaceSource, /<InlineRichTextField/);
    assert.match(acceptanceWorkspaceSource, /4\. 验收结果/);
    assert.match(acceptanceWorkspaceSource, /5\. 验收结论/);
    assert.doesNotMatch(acceptanceWorkspaceSource, /验收结果与结论/);
    assert.match(acceptanceWorkspaceSource, /本次报告不关联遗留问题/);
    assert.match(acceptanceWorkspaceSource, /<RequirementBugPanelV5/);
    assert.match(acceptanceWorkspaceSource, /presentation="table"/);
    assert.match(acceptanceWorkspaceSource, /selectedBugIds=\{linkedBugIds\}/);
    assert.match(acceptanceWorkspaceSource, /allowDelete=\{!readOnly\}/);
    assert.doesNotMatch(acceptanceWorkspaceSource, /excludedStatuses/);
    assert.doesNotMatch(acceptanceWorkspaceSource, /function OpenBugList/);
    assert.match(acceptanceWorkspaceSource, /content\.conclusion === 'conditional_passed'/);
    assert.match(acceptanceWorkspaceSource, /const bugIds = content\.conclusion === 'conditional_passed'/);
    assert.match(acceptanceWorkspaceSource, /linkedBugIds \?\? openBugs\.map/);
    assert.match(acceptanceWorkspaceSource, /function ChecklistRemarkEditor/);
    assert.match(acceptanceWorkspaceSource, /aria-label="备注"/);
    assert.match(acceptanceWorkspaceSource, /whitespace-pre-wrap break-words/);
    assert.match(acceptanceWorkspaceSource, /acceptance-checklist-table :is\(img, video\)/);
    assert.match(acceptanceWorkspaceSource, /max-width: min\(100%, 360px\)/);
    assert.match(acceptanceWorkspaceSource, /min-w-\[840px\] table-fixed/);
    assert.match(acceptanceWorkspaceSource, /aria-label=\{`调整\$\{title\}列宽`\}/);
    assert.match(acceptanceWorkspaceSource, /onPointerDown=\{\(event\) => startColumnResize\(index, event\)\}/);
});

test('acceptance scope tables support inline insertion and selected row or column deletion', () => {
    assert.match(acceptanceWorkspaceSource, /insertRow\(afterIndex: number\)/);
    assert.match(acceptanceWorkspaceSource, /在第\$\{rowIndex \+ 1\}行后插入行/);
    assert.match(acceptanceWorkspaceSource, /删除选中行/);
    assert.match(acceptanceWorkspaceSource, /删除选中列/);
    assert.match(acceptanceWorkspaceSource, /aria-label=\{`选择\$\{column\.title/);
    assert.match(acceptanceWorkspaceSource, /aria-pressed=\{selectedColumnId === column\.id\}/);
    assert.match(acceptanceWorkspaceSource, /aria-pressed=\{selectedRowId === row\.id\}/);
    assert.doesNotMatch(acceptanceWorkspaceSource, /rowSpan=\{2\}/);
    assert.match(acceptanceWorkspaceSource, /<PopupMenu.Content aria-label="列操作" size="sm" side="top" align="center"/);
    assert.match(acceptanceWorkspaceSource, /<PopupMenu.Content aria-label="行操作" size="sm" side="left" align="center"/);
    assert.match(acceptanceWorkspaceSource, /onPointerDown=\{\(event\) => \{ event\.stopPropagation\(\); selectRow\(row\.id\); \}\}/);
    assert.match(acceptanceWorkspaceSource, /onPointerDown=\{\(event\) => \{ event\.stopPropagation\(\); selectColumn\(column\.id\); \}\}/);
    assert.match(acceptanceWorkspaceSource, /onClick=\{\(event\) => \{ event\.preventDefault\(\); selectRow\(row\.id\); \}\}/);
    assert.match(acceptanceWorkspaceSource, /onClick=\{\(event\) => \{ event\.preventDefault\(\); selectColumn\(column\.id\); \}\}/);
    assert.match(acceptanceWorkspaceSource, /function selectRow\(rowId: string\)/);
    assert.match(acceptanceWorkspaceSource, /function selectColumn\(columnId: string\)/);
    assert.match(acceptanceWorkspaceSource, /handleRowOpenChange\(row\.id, open\)/);
    assert.match(acceptanceWorkspaceSource, /handleColumnOpenChange\(column\.id, open\)/);
    assert.match(acceptanceWorkspaceSource, /if \(open\) \{\s*selectRow\(rowId\);/);
    assert.match(acceptanceWorkspaceSource, /if \(open\) \{\s*selectColumn\(columnId\);/);
    assert.match(acceptanceWorkspaceSource, /<Trash2 size=\{16\} \/>/);
    assert.match(acceptanceWorkspaceSource, /!h-5 !min-h-5 !w-5 !min-w-5/);
    assert.doesNotMatch(acceptanceWorkspaceSource, /role="toolbar" aria-label="表格操作"/);
    assert.match(acceptanceWorkspaceSource, /acceptance-scope-handle acceptance-column-handle/);
    assert.match(acceptanceWorkspaceSource, /acceptance-scope-handle acceptance-row-handle/);
    assert.match(acceptanceWorkspaceSource, /border border-solid border-\[var\(--color-line-divider-strong/);
    assert.match(acceptanceWorkspaceSource, /function ScopeTableCellEditor/);
    assert.match(acceptanceWorkspaceSource, /contentEditable=\{!readOnly\}/);
    assert.match(acceptanceWorkspaceSource, /aria-multiline="true"/);
    assert.match(acceptanceWorkspaceSource, /whitespace-pre-wrap break-words/);
    assert.doesNotMatch(acceptanceWorkspaceSource, /shadow-\[inset_0_3px_0/);
    assert.doesNotMatch(acceptanceWorkspaceSource, /shadow-\[inset_3px_0_0/);
    assert.doesNotMatch(acceptanceWorkspaceSource, />增加行<|>增加列</);
});

test('acceptance report fixes the acceptor to the work-item assignee and supports read-only viewing', () => {
    assert.match(acceptanceWorkspaceSource, /<GateMultiSelect/);
    assert.match(acceptanceWorkspaceSource, /<GateAvatar size=\{20\}/);
    assert.match(acceptanceWorkspaceSource, /const readOnly = !report\.canEdit \|\| workItem\.status === 'completed'/);
    assert.match(acceptanceWorkspaceSource, /当前任务已完成，验收报告仅可查看/);
    assert.match(acceptanceWorkspaceSource, /仅当前任务责任人可编辑此验收报告/);
    assert.match(acceptanceWorkspaceSource, /next\.basicInfo\.acceptor = assigneeName/);
    assert.match(acceptanceWorkspaceSource, /next\.basicInfo\.acceptorUserId = assigneeID/);
    assert.match(acceptanceWorkspaceSource, /disabled=\{readOnly\}/);
    assert.match(acceptanceWorkspaceSource, /!readOnly && <ReportFooter/);
    assert.doesNotMatch(acceptanceWorkspaceSource, /<SidebarUserSelect/);
    assert.doesNotMatch(acceptanceWorkspaceSource, /useUsersQuery\(/);
    assert.match(acceptanceWorkspaceSource, /验收文档<\/h2><span[^>]*>PD验收/);
    assert.match(acceptanceWorkspaceSource, /text-\[14px\] font-semibold/);
    assert.match(acceptanceWorkspaceSource, /acceptance-basic-info-editor/);
    assert.match(acceptanceWorkspaceSource, /flex min-h-8 w-full items-center/);
    assert.match(acceptanceWorkspaceSource, /focus:!shadow-none/);
    assert.doesNotMatch(acceptanceWorkspaceSource, /text-\[var\(--color-text-brand/);
    assert.doesNotMatch(acceptanceWorkspaceSource, /field\.hint/);
});

test('acceptance report closes after submission and displays a post-submission draft marker', () => {
    assert.match(acceptanceWorkspaceSource, /if \(submit\) onSubmitted\?\.\(\);/);
    assert.match(acceptanceWorkspaceSource, /!readOnly && report\.hasDraftChanges/);
    assert.match(acceptanceViewSource, /onSubmitted=\{onBack\}/);
});

test('submitted acceptance reports complete without the artifact confirmation dialog', () => {
    assert.match(taskPanelSource, /if \(!isQuickOptimizationRequirement\(req\) && isAcceptanceWorkItem\(item, req\)\) \{[\s\S]*?if \(!canComplete\) \{[\s\S]*?return;[\s\S]*?\}[\s\S]*?await runCompleteTask/);
});

test('acceptance reports persist BUG associations without deleting BUG records', () => {
    assert.match(source, /bugIds: string\[\]/);
    assert.match(acceptanceWorkspaceSource, /linkedBugIds/);
    assert.match(acceptanceWorkspaceSource, /onRemoveSelectedBug=/);
    assert.match(acceptanceWorkspaceSource, /bugIds = content\.conclusion === 'conditional_passed'/);
});

test('acceptance scope table keeps its first column stable and allows long cells to wrap', () => {
    assert.match(acceptanceWorkspaceSource, /table-fixed border-collapse/);
    assert.match(acceptanceWorkspaceSource, /<colgroup><col className="w-12" \/>/);
});

test('acceptance time uses the Gate date picker and keeps the YYYY-MM-DD value contract', () => {
    assert.match(acceptanceWorkspaceSource, /import \{ DatePickerDesktop \} from '@gate\/date'/);
    assert.match(acceptanceWorkspaceSource, /field\.key === 'acceptanceDate' \? <DatePickerDesktop/);
    assert.match(acceptanceWorkspaceSource, /inputFormat="YYYY-MM-DD"/);
    assert.match(acceptanceWorkspaceSource, /zIndex=\{1300\}/);
    assert.match(acceptanceWorkspaceSource, /dropdownPosition="bottom-start"/);
    assert.match(acceptanceWorkspaceSource, /onChange=\{\(date\) => onChange\('acceptanceDate', date \? formatAcceptanceDate\(date\) : ''\)\}/);
});

test('acceptance report header keeps detail actions without a more menu', () => {
    assert.match(acceptanceViewSource, /onCopyLink\?: \(\) => void/);
    assert.match(acceptanceViewSource, /onToggleFullscreen\?: \(\) => void/);
    assert.match(acceptanceViewSource, /close=\{\{ label: '关闭验收文档', onClick: \(\) => requestClose\(onBack\) \}\}/);
    assert.match(acceptanceViewSource, /aria-label="返回需求详情"/);
    assert.match(acceptanceViewSource, /h-7 w-7/);
    assert.match(acceptanceViewSource, /width="14" height="14"/);
    assert.match(acceptanceViewSource, /viewBox="0 0 24 24"/);
    assert.match(acceptanceViewSource, /requirement-detail-header/);
    assert.match(acceptanceViewSource, /<DetailHeaderActions/);
    assert.match(acceptanceViewSource, /<DetailNumberCopy className="requirement-detail-number"/);
    assert.match(acceptanceViewSource, /expanded: fullscreen, onToggle: onToggleFullscreen/);
    assert.doesNotMatch(acceptanceViewSource, /Minimize2/);
    assert.doesNotMatch(acceptanceViewSource, /from 'lucide-react'/);
    assert.doesNotMatch(acceptanceViewSource, /更多/);
});

test('acceptance report uses semantic tokens for dark detail surfaces and rich text', () => {
    assert.match(acceptanceViewSource, /requirement-detail-surface acceptance-report-view/);
    assert.match(acceptanceViewSource, /--detail-drawer-bg,var\(--color-bg-primary\)/);
    assert.match(acceptanceWorkspaceSource, /acceptance-report-workspace/);
    assert.match(acceptanceWorkspaceStyles, /--color-cmpt-button-soft-active/);
    assert.match(acceptanceWorkspaceStyles, /--color-text-text-primary/);
    assert.match(acceptanceWorkspaceStyles, /background: var\(--color-bg-primary\)/);
    assert.match(acceptanceWorkspaceStyles, /box-shadow: 0 4px 18px color-mix/);
    assert.match(acceptanceWorkspaceStyles, /\.acceptance-basic-info-editor :is\(input, button\)/);
    assert.match(acceptanceWorkspaceSource, /targetComponent=\{\(\{ value \}\) => <span className="acceptance-basic-info-date-display"/);
    assert.match(acceptanceWorkspaceStyles, /\.acceptance-basic-info-date-display/);
    assert.match(acceptanceWorkspaceStyles, /\.classic-dark \.acceptance-report-workspace/);
    assert.match(acceptanceWorkspaceStyles, /background: var\(--color-cmpt-input\) !important/);
});
