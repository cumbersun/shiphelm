import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const viewSource = readFileSync(new URL('./WorkItemExecutionViewV5.tsx', import.meta.url), 'utf8');
const localToolsSource = readFileSync(new URL('./LocalToolsHeaderButton.tsx', import.meta.url), 'utf8');
const localToolsIconsSource = readFileSync(new URL('./LocalToolsMenuIcons.tsx', import.meta.url), 'utf8');
const sidebarSource = readFileSync(new URL('./WorkItemExecutionSidebarV5.tsx', import.meta.url), 'utf8');
const documentsPanelSource = readFileSync(new URL('./WorkItemExecutionDocumentsPanel.tsx', import.meta.url), 'utf8');
const reviewWorkspaceSource = readFileSync(new URL('./RequirementInfoReviewWorkspace.tsx', import.meta.url), 'utf8');
const businessLineMultiCascaderSource = readFileSync(
    new URL('../../../components/BusinessLineMultiCascader.tsx', import.meta.url),
    'utf8',
);
const qualityReviewWorkspaceSource = readFileSync(new URL('./RequirementQualityReviewWorkspace.tsx', import.meta.url), 'utf8');
const qualityReviewFindingIconsSource = readFileSync(new URL('./QualityReviewFindingIcons.tsx', import.meta.url), 'utf8');
const qualityReviewPendingIconSource = readFileSync(new URL('./QualityReviewPendingIcon.tsx', import.meta.url), 'utf8');
const boardPageSource = readFileSync(new URL('../BoardPageV5.tsx', import.meta.url), 'utf8');
const reviewApiSource = readFileSync(new URL('../../../api/requirementReviewApi.ts', import.meta.url), 'utf8');
const qualityReviewApiSource = readFileSync(new URL('../../../api/requirementQualityReviewApi.ts', import.meta.url), 'utf8');
const requirementApiSource = readFileSync(new URL('../../../api/requirementApi.ts', import.meta.url), 'utf8');
const executionSectionSource = readFileSync(new URL('./WorkItemExecutionSection.tsx', import.meta.url), 'utf8');
const sectionHeaderTitleSource = readFileSync(new URL('../../../ui/SectionHeaderTitle.tsx', import.meta.url), 'utf8');
const gatewayProxySource = readFileSync(new URL('../../../components/GatewayProxyPanel.tsx', import.meta.url), 'utf8');

test('AI review loading copy includes the estimate in the main message', () => {
    assert.match(reviewWorkspaceSource, /AI信息审查中，预计3-5分钟，请稍后/);
    assert.match(qualityReviewWorkspaceSource, /AI质量审查中，预计5-15分钟，请稍后/);
    assert.doesNotMatch(reviewWorkspaceSource, /estimatedDuration=/);
    assert.doesNotMatch(qualityReviewWorkspaceSource, /estimatedDuration=/);
});

test('quality review failures offer retry and direct skip actions', () => {
    assert.match(qualityReviewApiSource, /\/confirm-failure/);
    assert.match(qualityReviewWorkspaceSource, /canConfirmFailure/);
    assert.match(qualityReviewWorkspaceSource, />\s*重试\s*<\/GateButton>/);
    assert.match(qualityReviewWorkspaceSource, />\s*跳过\s*<\/GateButton>/);
    assert.match(qualityReviewWorkspaceSource, /onClick=\{\(\) => void skipFailedReview\(\)\}/);
    assert.match(qualityReviewWorkspaceSource, /PRD 质量审查已跳过/);
    assert.doesNotMatch(qualityReviewWorkspaceSource, /RequirementConfirmDialogV5|confirmFailureOpen/);
});

test('execution breadcrumb uses the project chevron icon instead of a text separator', () => {
    assert.match(viewSource, /function ExecutionBreadcrumbArrowIcon\(\)/);
    assert.match(viewSource, /<ExecutionBreadcrumbArrowIcon \/>/);
    assert.match(viewSource, /viewBox="0 0 7\.51667 13\.6829"/);
    assert.doesNotMatch(viewSource, /&gt;/);
});

test('local tools header button uses the 36px primary pill style', () => {
    assert.match(
        localToolsSource,
        /className=\{`inline-flex h-9[\s\S]*?bg-\[var\(--color-cmpt-button-primary,#303236\)\]/,
    );
    assert.match(
        localToolsSource,
        /bg-\[var\(--color-cmpt-button-primary,#303236\)\][^\n]+text-\[var\(--color-text-inverse-primary,#fff\)\]/,
    );
    assert.doesNotMatch(localToolsSource, /<IconSlot className="text-white">/);
    assert.doesNotMatch(
        localToolsSource,
        /className="inline-flex h-8 shrink-0 cursor-pointer items-center gap-1\.5 rounded-full/,
    );
    assert.doesNotMatch(localToolsSource, /\n\s+disabled=\{!effectiveExecuteState\.canExecute\}/);
    assert.match(localToolsSource, /cursor-not-allowed opacity-50/);
    assert.match(localToolsSource, /const suppressNextMenuOpenRef = useRef\(false\);/);
    assert.match(
        localToolsSource,
        /onClick=\{\(event\) => \{[\s\S]*?showNotification\(\{[\s\S]*?message: effectiveExecuteState\.reason \|\| '当前任务不可执行'/,
    );
});

test('local tools renders one renewed trigger inside the Multica controller', () => {
    assert.equal((localToolsSource.match(/zIndex=\{1400\}/g) ?? []).length, 1);
    assert.equal((localToolsSource.match(/<GatewaySetupModal/g) ?? []).length, 1);
    assert.doesNotMatch(localToolsSource, /<\/>\s*<MulticaToolController/);
    assert.match(
        localToolsSource,
        /return \(\s*<MulticaToolController[\s\S]*?content=\{buildContent\(menuItem, menuAction, panel\)\}/,
    );
});

test('local tools keeps the Mutica entry hidden behind a hard-coded frontend switch', () => {
    assert.match(localToolsSource, /const SHOW_MULTICA_PLATFORM = false;/);
    assert.match(localToolsSource, /enabled=\{SHOW_MULTICA_PLATFORM\}/);
});

test('review tasks keep the local tools button visible but disabled', () => {
    assert.match(
        viewSource,
        /\{workItem \? \([\s\S]*?<LocalToolsHeaderButton[\s\S]*?disabledReason=\{reviewReadOnly[\s\S]*?\) : null\}/,
    );
    assert.doesNotMatch(viewSource, /workItem && !reviewReadOnly/);
});

test('local tools menu follows the V5.1 Figma dimensions and typography', () => {
    assert.match(localToolsSource, /rounded-\[8px\][^'\n]+border border-solid/);
    assert.match(localToolsSource, /w-\[240px\] py-2/);
    assert.match(localToolsSource, /offset=\{4\}/);
    assert.match(localToolsSource, /flex h-10[^\n]+rounded-\[6px\] px-2/);
    assert.match(localToolsSource, /text-\[12px\] font-normal leading-4/);
    assert.equal((localToolsSource.match(/IconSlot\s+size=\{20\}/g) ?? []).length, 5);
    assert.equal((localToolsSource.match(/IconSlot\s+size=\{14\}/g) ?? []).length, 4);
    assert.match(localToolsSource, /\[&>button_svg\]:size-\[20px\]/);
    assert.match(localToolsSource, /text-\[14px\] font-medium leading-\[1\.3\]/);
});

test('local tools skill selector uses Gate UI checkboxes', () => {
    assert.match(localToolsSource, /Checkbox as GateCheckbox/);
    assert.equal((localToolsSource.match(/<GateCheckbox/g) ?? []).length, 2);
    assert.equal(
        (localToolsSource.match(/<GateCheckbox[\s\S]*?size=\{16\}/g) ?? []).length,
        2,
    );
    assert.equal(
        (localToolsSource.match(/inline-flex shrink-0 self-stretch items-center/g) ?? []).length,
        2,
    );
    assert.doesNotMatch(localToolsSource, /function CheckSquare\(/);
});

test('local tools skill selector labels an empty selection as none', () => {
    assert.match(localToolsSource, /selectedSkillIds\.length === 0\) return '无'/);
    assert.match(localToolsSource, /aria-label="不选择 Skill"/);
    assert.match(
        localToolsSource,
        /text-\[14px\] font-semibold leading-5[^>]+>\s*无\s*<\/span>/,
    );
});

test('local tools can launch a local coding tool with a selected AI assistant', () => {
    assert.match(localToolsSource, /useAgentsQuery\(\)/);
    assert.match(localToolsSource, /sidePanel === 'agent'/);
    assert.match(localToolsSource, /setSelectedAgentId/);
    assert.match(localToolsSource, /agentId: selectedAgentId/);
    assert.match(localToolsSource, /agentIds: selectedAgentId \? \[selectedAgentId\] : undefined/);
    assert.doesNotMatch(localToolsSource, /agentId: null/);
});

test('local tools skill subtitles use the secondary text color', () => {
    assert.match(
        localToolsSource,
        /mt-0\.5 block text-\[12px\] leading-4 text-\[var\(--color-text-text-secondary,#84888c\)\]">\s*AI工具自主选择可用的Skill/,
    );
    assert.match(
        localToolsSource,
        /mt-0\.5 line-clamp-2 block text-\[12px\] leading-4 text-\[var\(--color-text-text-secondary,#84888c\)\]/,
    );
});

test('local tools menu uses the supplied SVG geometry for all five icons', () => {
    assert.match(localToolsIconsSource, /width="16" height="16" viewBox="0 0 16 16"/);
    assert.match(localToolsIconsSource, /viewBox="-2\.584 -2\.584 20 20"/);
    assert.match(localToolsIconsSource, /viewBox="-2\.374 -1\.684 20 20"/);
    assert.match(localToolsIconsSource, /viewBox="-2\.756 -1\.75 20 20"/);
    assert.match(localToolsIconsSource, /viewBox="-2\.584 -3\.834 20 20"/);
    assert.match(localToolsIconsSource, /M13\.3994 11\.2669H2\.59993V12C2\.59993 12\.405/);
    assert.match(localToolsIconsSource, /M10\.7503 3\.33333C10\.9492 3\.33333/);
    assert.match(localToolsIconsSource, /M5\.99528 1\.82998C6\.3216 1\.83009/);
    assert.match(localToolsIconsSource, /M6\.95964 0\.0563981C7\.17284 -0\.0313353/);
    assert.match(localToolsIconsSource, /M4\.91699 0L5\.02686 0\.00813802/);
    assert.doesNotMatch(localToolsSource, /M7 1\.25L7\.85 5\.15L11\.75 6/);
    assert.match(localToolsSource, /<LocalToolsBriefcaseIcon \/>/);
    assert.match(localToolsSource, /<LocalToolsSparkIcon \/>/);
    assert.match(localToolsSource, /<LocalToolsSettingsIcon \/>/);
    assert.match(localToolsSource, /<LocalToolsFolderIcon \/>/);
});

test('execution sidebar uses the requirement detail label-value rows', () => {
    assert.match(sidebarSource, /import \{ SidebarGroup \} from '\.\.\/RequirementDetailSidebarV5'/);
    assert.match(sidebarSource, /<SidebarFieldTrigger label="所属需求" aria-label="打开所属需求" onClick=\{onOpenRequirement\}>/);
    assert.doesNotMatch(sidebarSource, /group-hover:font-bold/);
});

test('execution sidebar keeps priority read-only and lets users edit assignee and schedule', () => {
    assert.match(sidebarSource, /function PriorityField\(/);
    assert.doesNotMatch(sidebarSource, /aria-label="编辑优先级"/);
    assert.doesNotMatch(sidebarSource, /onPatchRequirement\?\.\(\{ priority:/);
    assert.match(sidebarSource, /function AssigneeEditableField\(/);
    assert.match(sidebarSource, /function ScheduleEditableField\(/);
    assert.match(sidebarSource, /aria-label="编辑负责人"/);
    assert.match(sidebarSource, /aria-label="编辑排期"/);
    assert.match(
        sidebarSource,
        /<AssigneeScheduleRangePicker[\s\S]*?assigneeUserId=\{workItem\.assigneeUserId\}[\s\S]*?currentRequirementId=\{currentRequirementId\}[\s\S]*?defaultOpen/,
    );
    assert.doesNotMatch(sidebarSource, /DateRangePickerDesktop/);
    assert.match(sidebarSource, /patch: \{ assignee_user_id: assigneeUserId \}/);
    assert.match(sidebarSource, /planned_start_at: plannedStartAt/);
    assert.match(sidebarSource, /planned_end_at: plannedEndAt/);
});

test('execution content and sidebar use the same divider treatment as requirement detail', () => {
    // 内容区与属性面板之间不留 gap，40px 挪进内容区的 pr，滚动条正好落在分界线上
    assert.match(viewSource, /flex min-h-0 flex-1 overflow-hidden/);
    assert.match(viewSource, /overflow-y-auto py-6 pl-6 pr-10 \[scrollbar-gutter:stable\]/);
    // 属性面板：只留左边框，内容 240 + 左右 16 padding + 边框 1 + 滚动条槽 11 = 284
    assert.match(
        viewSource,
        /box-border min-h-0 overflow-x-hidden overflow-y-auto border-y-0 border-r-0 border-l border-solid border-\[var\(--color-line-border-subtle,var\(--app-border\)\)\] px-4 py-6/,
    );
    assert.match(viewSource, /const sidebarWidthClass = 'w-\[284px\] shrink-0';/);
    assert.doesNotMatch(viewSource, /border-0 border-l border-solid border-\[var\(--color-line-divider-strong\)\]/);
});

test('execution view keeps one renewed content container and includes the Multica stage panel', () => {
    assert.equal((viewSource.match(/<main className="min-h-0 min-w-0 flex-1/g) ?? []).length, 1);
    assert.equal((viewSource.match(/<WorkItemRequirementStagePanel/g) ?? []).length, 1);
    assert.match(
        viewSource,
        /<RequirementQualityReviewWorkspace workItem=\{workItem\} \/>[\s\S]*?<WorkItemRequirementStagePanel[\s\S]*?<WorkItemExecutionDescriptionPanel/,
    );
});

test('review tasks keep ordinary detail sections and quality review adds its dedicated workspace', () => {
    assert.match(
        viewSource,
        /\{isInformationReview \? \([\s\S]*?<RequirementInfoReviewWorkspace[\s\S]*?\) : null\}[\s\S]*?<WorkItemExecutionDescriptionPanel[\s\S]*?<WorkItemExecutionDocumentsPanel/,
    );
    assert.match(
        viewSource,
        /const workItemAllowsAction = Boolean\(workItem\?\.canExecute \|\| \(workItem && workItemAssigneeMatch\)\);/,
    );
    assert.match(viewSource, /isQualityReview[\s\S]*?<RequirementQualityReviewWorkspace workItem=\{workItem\} \/>/);
    assert.match(
        viewSource,
        /<RequirementQualityReviewWorkspace workItem=\{workItem\} \/>[\s\S]*?<WorkItemExecutionDescriptionPanel[\s\S]*?<WorkItemExecutionDocumentsPanel/,
    );
    assert.doesNotMatch(viewSource, /\{!isQualityReview \? \(/);
    assert.doesNotMatch(viewSource, /AI 审查任务仅支持查看/);
    assert.doesNotMatch(viewSource, /onPatchRequirement=\{reviewReadOnly \? undefined : onPatchRequirement\}/);
});

test('quality review separates per-finding writeback from confirm-all rescoring and lazy-loads rounds', () => {
    assert.match(qualityReviewWorkspaceSource, /确认并写入/);
    assert.match(qualityReviewWorkspaceSource, /一键确认全部/);
    assert.doesNotMatch(qualityReviewWorkspaceSource, /确认全部并重新评分/);
    assert.match(qualityReviewWorkspaceSource, /requestedRoundId === selectedRoundId/);
    assert.match(qualityReviewWorkspaceSource, /历史轮次 · 只读快照/);
    assert.match(qualityReviewWorkspaceSource, /aria-expanded=\{expanded\}/);
    assert.doesNotMatch(qualityReviewWorkspaceSource, /score\.perspectives\.(PD|RD|QC)/);
    assert.equal(
        (qualityReviewWorkspaceSource.match(/!text-\[var\(--color-text-text-brand,#0068ff\)\]/g) ?? []).length,
        2,
    );
    assert.match(qualityReviewApiSource, /function shouldPollQualityReview[\s\S]*?status === 'passed'[\s\S]*?taskStatus !== 'completed'/);
    assert.match(qualityReviewApiSource, /refetchInterval:[\s\S]*?shouldPollQualityReview\(query\.state\.data\) \? 15_000 : false/);
    assert.match(qualityReviewWorkspaceSource, /useQueryClient\(\)/);
    assert.match(qualityReviewWorkspaceSource, /detail\?\.status !== 'passed' \|\| detail\.taskStatus !== 'completed'/);
    assert.match(qualityReviewWorkspaceSource, /invalidateQueries\(\{ queryKey: \['work-items'\] \}\)/);
    assert.match(qualityReviewWorkspaceSource, /invalidateQueries\(\{ queryKey: \['requirement', workItem\.requirementId\] \}\)/);
    assert.match(requirementApiSource, /export function invalidateRequirementCollectionQueries\(qc: QueryClient\)/);
    assert.match(qualityReviewWorkspaceSource, /invalidateRequirementCollectionQueries\(queryClient\)/);
    assert.match(qualityReviewApiSource, /\/manual-edit/);
    assert.doesNotMatch(qualityReviewApiSource, /\/manual-preview|\/manual-confirm/);
    assert.match(qualityReviewWorkspaceSource, /canApplyStructured = canAct && permissions\.canApplyStructured/);
    assert.match(qualityReviewWorkspaceSource, /permissions\.canEditManual/);
    assert.match(qualityReviewWorkspaceSource, />\s*去编辑\s*</);
    assert.match(qualityReviewWorkspaceSource, />\s*重新编辑\s*</);
    assert.match(qualityReviewWorkspaceSource, /setEditorLocationIndex\(0\)/);
    assert.doesNotMatch(qualityReviewWorkspaceSource, /manualItems\?\.\[0\]\?\.locationIndex/);
    assert.match(qualityReviewWorkspaceSource, /locateTargets=\{editorLocateTargets\}/);
    assert.match(qualityReviewWorkspaceSource, /activeLocateIndex=\{editorActiveLocateIndex\}/);
    assert.match(qualityReviewWorkspaceSource, /visibleLocateIndexes=\{editorVisibleLocateIndexes\}/);
    assert.match(qualityReviewWorkspaceSource, /getMappedLocations\(\)/);
    assert.match(qualityReviewWorkspaceSource, /locationOverrides: Array\.from\(groupedOverrides\.values\(\)\)/);
    assert.doesNotMatch(qualityReviewWorkspaceSource, /locateTexts=\{/);
    assert.match(qualityReviewWorkspaceSource, /\(resolved\?\.changes \?\? \[\]\)\s*\.map/);
    assert.match(qualityReviewWorkspaceSource, /canMarkNotApplicable = canAct && permissions\.canMarkNotApplicable/);
    assert.match(qualityReviewWorkspaceSource, /<ArtifactPreviewBody[\s\S]*?body=\{previewText\}[\s\S]*?format="markdown"/);
    assert.doesNotMatch(qualityReviewWorkspaceSource, /已重新发起 PRD 质量审查/);
    assert.match(qualityReviewApiSource, /useRetryQualityReviewMutation[\s\S]*?onMutate:[\s\S]*?status: 'waiting_ai'/);
    assert.match(qualityReviewApiSource, /useRetryQualityReviewMutation[\s\S]*?onError:[\s\S]*?setQueryData/);
    assert.match(qualityReviewApiSource, /useConfirmAllQualityFindingsMutation[\s\S]*?onMutate:[\s\S]*?status: 'waiting_ai'/);
    assert.match(qualityReviewWorkspaceSource, /actionLoading = retryMutation\.isPending[\s\S]*?confirmAllMutation\.isPending/);
    assert.match(qualityReviewWorkspaceSource, /actionFailedWithRound[\s\S]*?title="AI 评分失败"/);
    assert.match(qualityReviewWorkspaceSource, /max-w-\[400px\][\s\S]*?overflow-x-auto/);
    assert.match(qualityReviewWorkspaceSource, /className=\{`flex h-7 shrink-0/);
    assert.doesNotMatch(qualityReviewWorkspaceSource, /showScrollControls|scrollRounds|canScrollLeft|canScrollRight/);
    assert.doesNotMatch(qualityReviewWorkspaceSource, /aria-label="查看较早轮次"|aria-label="查看较新轮次"/);
    assert.doesNotMatch(qualityReviewWorkspaceSource, /w-\[312px\]|w-\[156px\]|snap-x snap-mandatory/);
    assert.doesNotMatch(qualityReviewWorkspaceSource, /共 \{rounds\.length\} 轮/);
    assert.match(qualityReviewWorkspaceSource, /roundIndex === rounds\.length - 1[\s\S]*?targetScrollLeft = maxScrollLeft/);
    assert.match(qualityReviewWorkspaceSource, /roundIndex > 0[\s\S]*?viewport\.getBoundingClientRect\(\)[\s\S]*?selectedButton\.getBoundingClientRect\(\)/);
    assert.match(qualityReviewWorkspaceSource, /selectedLeft - \(viewport\.clientWidth - selectedButton\.offsetWidth\) \/ 2/);
    assert.match(qualityReviewWorkspaceSource, /Math\.min\(maxScrollLeft, Math\.max\(0, targetScrollLeft\)\)/);
    assert.match(qualityReviewWorkspaceSource, /if \(selected\) scrollRoundIntoPosition\(round\.roundId\)/);
    assert.doesNotMatch(qualityReviewWorkspaceSource, /selectedButton\.offsetLeft/);
    assert.match(qualityReviewWorkspaceSource, /retryCurrentReview[\s\S]*?latest\.status === 'failed'[\s\S]*?buildRetryGuard/);
    assert.match(qualityReviewWorkspaceSource, /h-4 min-w-4[\s\S]*?whitespace-nowrap[\s\S]*?Math\.abs\(finding\.deduction\)/);
    assert.match(qualityReviewWorkspaceSource, /const previousRoundId = previousCurrentRoundId\.current/);
    assert.match(qualityReviewWorkspaceSource, /followCurrentRound\.current[\s\S]*?previousRoundId !== detail\.currentRoundId/);
    assert.match(qualityReviewWorkspaceSource, /followCurrentRound\.current = roundId === detail\?\.currentRoundId/);
    assert.match(qualityReviewWorkspaceSource, /const confirmAll = async \(\) => \{[\s\S]*?followCurrentRound\.current = true/);
    assert.doesNotMatch(qualityReviewWorkspaceSource, /已提交当前 PRD，AI 正在重新评分/);
    assert.doesNotMatch(qualityReviewWorkspaceSource, /showErrorToast\(error, '重新审查失败'\)/);
});

test('quality review follows the inspected spacing, adaptive height, and dark theme styles', () => {
    assert.doesNotMatch(qualityReviewWorkspaceSource, /InfoCircleOutlined/);
    assert.match(qualityReviewWorkspaceSource, /<article className=\{expanded \? 'mb-2' : undefined\}>/);
    assert.match(
        qualityReviewWorkspaceSource,
        /className="flex min-w-0 flex-1 items-center gap-2 border-0 bg-transparent p-0 text-left"/,
    );
    assert.match(qualityReviewWorkspaceSource, /activeReview\.findings\.length > 0[\s\S]*?flex flex-col gap-4/);
    assert.match(
        qualityReviewWorkspaceSource,
        /resolved\.action === 'applied'[\s\S]*?justify-between[\s\S]*?size="xxs"[\s\S]*?>重新编辑</,
    );
    assert.match(qualityReviewWorkspaceSource, /flex min-h-10 items-center rounded-\[6px\]/);
    assert.match(qualityReviewWorkspaceSource, /actionLoading \? 'min-h-\[180px\]' : ''/);
    assert.match(
        qualityReviewWorkspaceSource,
        /type="primary" size="md" loading=\{confirmAllMutation\.isPending\}[\s\S]*?一键确认全部/,
    );
    assert.doesNotMatch(qualityReviewWorkspaceSource, /min-h-\[520px\]/);
    assert.doesNotMatch(qualityReviewWorkspaceSource, /bg-white/);
    assert.match(
        qualityReviewWorkspaceSource,
        /bg-\[var\(--color-bg-primary,var\(--app-surface\)\)\][^"\n]*text-\[var\(--color-text-text-primary,var\(--app-text\)\)\]/,
    );
    assert.match(qualityReviewWorkspaceSource, /shadow-\[-8px_0_24px_var\(--app-shadow-pop\)\]/);
});

test('quality review pending state uses the Figma radio icon with its original whitespace', () => {
    assert.match(
        qualityReviewWorkspaceSource,
        /<QualityReviewPendingIcon className="size-5 shrink-0 text-\[var\(--color-line-border-strong,#c4c7ca\)\]" \/>/,
    );
    assert.doesNotMatch(qualityReviewWorkspaceSource, /size-5 shrink-0 rounded-full border-2/);
    assert.match(qualityReviewPendingIconSource, /viewBox="0 0 20 20"/);
    assert.match(qualityReviewPendingIconSource, /M16\.8328 9\.99984C16\.8327 6\.22604/);
    assert.match(qualityReviewPendingIconSource, /fill="currentColor"/);
});

test('quality review uses the supplied Figma icons for resolved, location, standard, and not-applicable states', () => {
    assert.equal((qualityReviewWorkspaceSource.match(/<QualityReviewSuccessIcon/g) ?? []).length, 4);
    assert.equal((qualityReviewWorkspaceSource.match(/<QualityReviewFailureIcon/g) ?? []).length, 1);
    assert.equal((qualityReviewWorkspaceSource.match(/<QualityReviewLocatePrdIcon/g) ?? []).length, 2);
    assert.equal((qualityReviewWorkspaceSource.match(/<QualityReviewForwardArrowIcon/g) ?? []).length, 1);
    assert.equal((qualityReviewWorkspaceSource.match(/<QualityReviewAlertIcon/g) ?? []).length, 1);
    assert.doesNotMatch(qualityReviewWorkspaceSource, /<FileTextOutlined/);
    assert.doesNotMatch(qualityReviewWorkspaceSource, />→</);
    assert.match(qualityReviewFindingIconsSource, /viewBox="0 0 20 20"/);
    assert.equal((qualityReviewFindingIconsSource.match(/viewBox="0 0 14 14"/g) ?? []).length, 2);
    assert.match(qualityReviewFindingIconsSource, /viewBox="0 0 16 16"/);
    assert.match(qualityReviewFindingIconsSource, /M10\.0003 1\.66663C14\.6027/);
    assert.match(qualityReviewFindingIconsSource, /viewBox="0 0 12 12"/);
    assert.match(qualityReviewFindingIconsSource, /M5\.83333 0C9\.055 0 11\.6667/);
    assert.match(qualityReviewFindingIconsSource, /M12\.0384 6\.62854C12\.1369/);
    assert.match(qualityReviewFindingIconsSource, /M8\.41178 1\.51945C8\.52872/);
    assert.match(qualityReviewFindingIconsSource, /M7\.99967 1\.33337C11\.6816/);
});

test('information review confirmation advances selection to solution design', () => {
    assert.match(viewSource, /onConfirmed=\{onInformationReviewConfirmed \?\? onBackToRequirement\}/);
    assert.match(boardPageSource, /handleInformationReviewConfirmed[\s\S]*?findRequirementNodeByCode\([\s\S]*?'research_1'/);
    assert.match(boardPageSource, /onInformationReviewConfirmed=\{handleInformationReviewConfirmed\}/);
});

test('node completion and rollback refresh review work item projections', () => {
    const completeMutationSource = requirementApiSource.match(
        /export function useCompleteCardMutation[\s\S]*?\nexport interface PatchCardDocumentTitleResponse/,
    )?.[0] ?? '';
    const rollbackMutationSource = requirementApiSource.match(
        /export function useRollbackCardMutation[\s\S]*?\nexport function useRollbackPreviewQuery/,
    )?.[0] ?? '';

    assert.match(completeMutationSource, /invalidateQueries\(\{ queryKey: \['work-items'\] \}\)/);
    assert.match(rollbackMutationSource, /invalidateQueries\(\{ queryKey: \['work-items'\] \}\)/);
});

test('information review exposes original AI values and keeps business selection above the drawer', () => {
    assert.match(reviewWorkspaceSource, /<Tooltip[\s\S]*?label=\{tooltipLabel\}[\s\S]*?<RequirementReviewAiIcon \/>/);
    assert.match(reviewWorkspaceSource, /resolveRequirementDetailSpaceId\(requirement\.spaceId, searchParams\.get\('spaceId'\)\)/);
    assert.match(reviewWorkspaceSource, /<BusinessLineMultiCascader[\s\S]*?zIndex=\{REQUIREMENT_REVIEW_DROPDOWN_Z_INDEX\}/);
    assert.match(reviewWorkspaceSource, /options=\{collaborationBusinessOptions\}/);
    assert.match(reviewWorkspaceSource, /updateBusinessIdentity\('initiatingBusinessId'/);
    assert.match(reviewWorkspaceSource, /updateBusinessIdentity\('leadBusinessId'/);
});

test('information review only accepts business values from a successfully loaded business tree', () => {
    assert.doesNotMatch(reviewWorkspaceSource, /mergeNamedBusinessOptions/);
    assert.doesNotMatch(reviewWorkspaceSource, /label="发起业务线"/);
    assert.match(reviewWorkspaceSource, /reconcileRequirementInfoReviewBusinessValues/);
    assert.match(reviewWorkspaceSource, /businessesQuery\.isSuccess/);
    assert.match(reviewWorkspaceSource, /businessesQuery\.isError/);
    assert.match(reviewWorkspaceSource, /部分已失效的业务线已自动移除，请确认后提交/);
    assert.match(reviewWorkspaceSource, /业务线加载失败，请重试/);
    assert.equal(
        (reviewWorkspaceSource.match(/matchTriggerWidth=\{false\}/g) ?? []).length,
        2,
        'lead and collaboration business cascaders should use content-sized panels',
    );
});

test('information review maps BE to 服务端 and explains the affected-client selection', () => {
    assert.match(reviewWorkspaceSource, /label="所属端"[\s\S]*?labelHint="请勾选需求发布受影响的具体端"/);
    assert.match(reviewWorkspaceSource, /displayValue=\{formatRequirementInfoReviewClientTypes\(values\.clientTypes\)\}/);
    assert.match(reviewWorkspaceSource, /label: formatRequirementInfoReviewClientType\(value\)/);
});

test('information review removes the single-step badge, right-aligns AI markers, and uses a 40px confirm button', () => {
    assert.doesNotMatch(reviewWorkspaceSource, /InfoCircleOutlined/);
    assert.doesNotMatch(reviewWorkspaceSource, /输入基本信息核对/);
    assert.match(
        reviewWorkspaceSource,
        /className="ml-auto inline-flex cursor-help items-center"/,
    );
    assert.match(
        reviewWorkspaceSource,
        /<GateButton[\s\S]*?type="primary"[\s\S]*?className="!h-10 !min-h-10"[\s\S]*?>\s*确认/,
    );
});

test('information review fields use plain display triggers and mount controls only while editing', () => {
    assert.match(reviewWorkspaceSource, /useState<ReviewEditingField \| null>\(null\)/);
    assert.match(reviewWorkspaceSource, /group\/review-field[\s\S]*?hover:bg-\[var\(--color-cmpt-input,#f5f6f7\)\]/);
    assert.match(reviewWorkspaceSource, /<SelectChevronIcon[\s\S]*?group-hover\/review-field:opacity-100/);
    assert.match(reviewWorkspaceSource, /editingField === 'title'[\s\S]*?displayValue=\{values\.title\}/);
    assert.match(reviewWorkspaceSource, /editingField === 'description'[\s\S]*?displayHtml=\{descriptionBlank \? '' : descriptionPreviewHtml\}/);
    assert.ok(
        (reviewWorkspaceSource.match(/defaultDropdownOpened/g) ?? []).length >= 7,
        'Gate UI dropdown editors should open on the first click',
    );
    assert.ok(
        (reviewWorkspaceSource.match(/defaultOpened/g) ?? []).length >= 2,
        'business cascader editors should open on the first click',
    );
});

test('information review orders collaboration before proposer and keeps followers last', () => {
    const proposerIndex = reviewWorkspaceSource.indexOf('label="需求实际提出人"');
    const followerIndex = reviewWorkspaceSource.indexOf('label="关注人"');
    const collaborationIndex = reviewWorkspaceSource.indexOf('label="协作业务线"');
    assert.ok(collaborationIndex >= 0 && proposerIndex > collaborationIndex && followerIndex > proposerIndex);
    const collaborationField = reviewWorkspaceSource.slice(collaborationIndex, proposerIndex);
    const followerField = reviewWorkspaceSource.slice(followerIndex);
    assert.doesNotMatch(collaborationField, /fullWidth/);
    assert.doesNotMatch(followerField, /fullWidth/);
});

test('information review follower picker uses avatar options and circular selected indicators', () => {
    assert.match(
        reviewWorkspaceSource,
        /const followerUsersQuery = useUsersQuery\([\s\S]*?page: 1, pageSize: 20/,
    );
    assert.match(reviewWorkspaceSource, /Avatar as GateAvatar/);
    assert.match(reviewWorkspaceSource, /SelectItemCheckIcon/);
    assert.match(
        reviewWorkspaceSource,
        /const FOLLOWER_MULTI_SELECT_CLASSES = \{[\s\S]*?--gui-select-item-checked-bg:var\(--app-status-inprogress-bg\)[\s\S]*?--gui-select-item-mih:40px/,
    );
    assert.match(
        reviewWorkspaceSource,
        /const visibleFollowerOptions = useMemo\([\s\S]*?avatarUrl: user\.avatarUrl \|\| undefined/,
    );
    assert.match(
        reviewWorkspaceSource,
        /<GateSearchMultiSelect[\s\S]*?classNames=\{FOLLOWER_MULTI_SELECT_CLASSES\}[\s\S]*?renderOption=\{\(\{ option, checked \}\)[\s\S]*?<GateAvatar[\s\S]*?<SelectItemCheckIcon/,
    );
    assert.match(
        reviewWorkspaceSource,
        /className=\{`\$\{FIELD_CONTROL_CLASS\} overflow-hidden \[&>input\]:min-w-0 \[&>input\]:truncate`\}/,
    );
});

test('information review keeps dropdown content readable at narrow content widths', () => {
    assert.match(
        reviewWorkspaceSource,
        /const FIELD_DROPDOWN_PROPS = \{[\s\S]*?popoverWidth: REQUIREMENT_REVIEW_DROPDOWN_WIDTH,[\s\S]*?popoverMaxWidth: REQUIREMENT_REVIEW_DROPDOWN_MAX_WIDTH,[\s\S]*?withinPortal: true/,
    );
    assert.ok(
        (reviewWorkspaceSource.match(/\{\.\.\.FIELD_DROPDOWN_PROPS\}/g) ?? []).length >= 7,
        'all Gate UI selects should share the viewport-safe dropdown props',
    );
    assert.doesNotMatch(reviewWorkspaceSource, /popoverWidth="target"/);
    assert.match(reviewWorkspaceSource, /option: '!min-w-0 !max-w-full !whitespace-nowrap'/);
    assert.match(
        reviewWorkspaceSource,
        /const TRUNCATED_SELECT_CLASSES = \{[\s\S]*?options: '!overflow-x-hidden'[\s\S]*?option: `\$\{FIELD_SELECT_CLASSES\.option\} !min-h-10 !shrink-0`/,
    );
    assert.ok(
        (reviewWorkspaceSource.match(/classNames=\{TRUNCATED_SELECT_CLASSES\}/g) ?? []).length >= 1,
        'project select should keep the truncated dropdown styles',
    );
    assert.match(reviewWorkspaceSource, /maxWidth=\{REQUIREMENT_REVIEW_DROPDOWN_MAX_WIDTH\}/);
    assert.match(
        reviewWorkspaceSource,
        /label="协作业务线"[\s\S]*?dropdownClassName="!max-w-\[calc\(100vw-32px\)\] !overflow-x-hidden"[\s\S]*?optionClassName="!min-h-10 !min-w-0 !max-w-full !shrink-0 !whitespace-nowrap \[&>span:first-child\]:!truncate \[&>\*:last-child\]:!shrink-0"/,
    );
    assert.match(
        businessLineMultiCascaderSource,
        /popoverMaxWidth\?: SelectProps\['popoverMaxWidth'\][\s\S]*?popoverMaxWidth,/,
    );
});

test('information review uses the requirement actual proposer text and live watcher fallback', () => {
    assert.match(
        reviewWorkspaceSource,
        /getRequirementWatcherMembers\(requirement\.members\)[\s\S]*?actualProposer: requirement\.actualProposer \?\? ''[\s\S]*?followerUserIds: currentWatchers\.map\(\(watcher\) => watcher\.userId\)/,
    );
    assert.match(
        reviewWorkspaceSource,
        /label="需求实际提出人"[\s\S]*?displayValue=\{values\.actualProposer\}[\s\S]*?<GateInput[\s\S]*?value=\{values\.actualProposer\}[\s\S]*?updateValue\('actualProposer'/,
    );
    assert.doesNotMatch(reviewWorkspaceSource, /proposerUserId|proposerUsersQuery|proposerOptions/);
});

test('information review manual fallback remains editable without exposing AI retry', () => {
    assert.match(reviewApiSource, /manualFallback: boolean/);
    assert.match(reviewWorkspaceSource, /detail\?\.currentRound\?\.manualFallback/);
    assert.match(reviewWorkspaceSource, /const failed = !manualFallback/);
    assert.match(reviewWorkspaceSource, /const INFORMATION_REVIEW_AI_RETRY_ENABLED = false/);
    assert.match(reviewWorkspaceSource, /INFORMATION_REVIEW_AI_RETRY_ENABLED && detail\?\.permissions\.canRetry/);
});

test('quality review auto-pass reasons use Chinese artifact copy', () => {
    assert.match(qualityReviewWorkspaceSource, /来源任务没有最终产物/);
    assert.match(qualityReviewWorkspaceSource, /最终产物不是 Markdown 格式文档/);
    assert.doesNotMatch(qualityReviewWorkspaceSource, /没有 FINAL 产物|FINAL 产物不是/);
});

test('folder upload entry stays hidden while preserving its implementation', () => {
    assert.match(documentsPanelSource, /const SHOW_FOLDER_UPLOAD = false;/);
    assert.match(documentsPanelSource, /\.\.\.\(SHOW_FOLDER_UPLOAD/);
    assert.match(documentsPanelSource, /webkitdirectory: 'true'/);
});

test('document action menu follows the reference style without exposing folder upload', () => {
    assert.match(documentsPanelSource, /w-\[220px\][^"\n]+p-2[^"\n]+after:content-\['资源挂在本任务上，由人手动添加'\]/);
    assert.match(documentsPanelSource, /after:mt-2[^"\n]+after:pt-4/);
    assert.doesNotMatch(documentsPanelSource, /w-\[220px\][^"\n]+after:mx-/);
    assert.match(documentsPanelSource, /item: 'flex h-10[^'\n]+text-\[14px\] font-medium/);
    assert.match(documentsPanelSource, /icon: '[^'\n]+size-5[^'\n]+\[&>svg\]:size-5'/);
    assert.match(documentsPanelSource, /\.\.\.\(SHOW_FOLDER_UPLOAD/);
    assert.match(documentsPanelSource, /const SHOW_FOLDER_UPLOAD = false;/);
});

test('execution section heading and document empty state match requirement detail', () => {
    // 块级标题已收敛到 @/ui 的 SectionHeaderTitle，执行页不再自己画蓝条
    assert.match(executionSectionSource, /import \{ SectionHeaderTitle \} from '@\/ui';/);
    assert.match(executionSectionSource, /<SectionHeaderTitle/);
    assert.doesNotMatch(executionSectionSource, /bg-\[#086AFD\]/);
    assert.match(
        sectionHeaderTitleSource,
        /h-4 w-\[3px\] shrink-0 rounded-l-\[3px\] rounded-r-\[1px\] bg-\[var\(--color-text-text-brand,#0068ff\)\]/,
    );
    assert.match(documentsPanelSource, /EmptyState/);
    assert.match(documentsPanelSource, /<EmptyState \/>/);
    assert.doesNotMatch(documentsPanelSource, /当前任务暂无文档/);
});

test('first-time local gateway setup title does not render a leading icon', () => {
    assert.match(
        gatewayProxySource,
        /<Modal[\s\S]*?title="首次配置代理"/,
    );
    assert.doesNotMatch(
        gatewayProxySource,
        /title=\{[\s\S]{0,200}<ApiOutlined[^>]*\/>[\s\S]{0,50}首次配置代理/,
    );
});

// T46：撤销 T39 的「工作项优先级」独立展示行。该字段没有产品定义、前端无设置入口、
// 几乎永远为空，显示出来只制造疑问；它存在的意义是让 Abee 有值可答（后端为空时自动回落
// 到需求优先级）。此处断言两件事：那一行确实不再渲染，且需求优先级仍带明确标签展示——
// 后者是不许退回 T39 之前「不加标注拿需求优先级冒充工作项优先级」老写法的护栏。
test('execution sidebar shows only the requirement priority, labelled (T46)', () => {
    assert.doesNotMatch(sidebarSource, /fieldName="工作项优先级"/);
    assert.match(sidebarSource, /const requirementPriority = requirement\.priority/);
    assert.match(sidebarSource, /fieldName="需求优先级"/);
});
