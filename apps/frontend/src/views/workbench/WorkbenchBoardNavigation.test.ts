import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const workbenchSource = readFileSync(new URL('./WorkbenchBoardPage.tsx', import.meta.url), 'utf8')
    + readFileSync(new URL('./board/WorkbenchPageFrame.tsx', import.meta.url), 'utf8');
const previewDrawerSource = readFileSync(
    new URL('../requirement-lifecycle/RequirementDetailPreviewDrawer.tsx', import.meta.url),
    'utf8',
);
const boardPageSource = readFileSync(
    new URL('../requirement-lifecycle/BoardPageV5.tsx', import.meta.url),
    'utf8',
);
const workbenchCardSource = readFileSync(new URL('./board/WorkbenchCard.tsx', import.meta.url), 'utf8');
const workbenchStyles = readFileSync(new URL('./workbenchBoard.css', import.meta.url), 'utf8');

test('closing the directly opened workbench task closes the drawer instead of showing requirement detail', () => {
    assert.match(workbenchSource, /<RequirementDetailPreviewDrawer[\s\S]*?closeInitialWorkItemOnExit/);
    assert.match(
        previewDrawerSource,
        /onExitInitialWorkItemPreview=\{closeInitialWorkItemOnExit \? handleClosePreview : undefined\}/,
    );
    assert.match(
        boardPageSource,
        /executionWorkItemId === normalizedInitialWorkItemId/,
    );
    assert.match(
        boardPageSource,
        /!embeddedExecutionDismissed/,
    );
    assert.match(
        boardPageSource,
        /const closeExecutionView = \(\) => \{[\s\S]*?onExitInitialWorkItemPreview[\s\S]*?!embeddedExecutionDismissed[\s\S]*?executionWorkItemId === normalizedInitialWorkItemId[\s\S]*?onExitInitialWorkItemPreview\(\);[\s\S]*?return;[\s\S]*?leaveEmbeddedExecutionView\(\);/,
    );
});

test('clicking the requirement breadcrumb from a workbench task returns to requirement detail', () => {
    assert.match(
        boardPageSource,
        /onBackToRequirement=\{backToRequirementDetail\}/,
    );
    assert.match(workbenchSource, /onInitialWorkItemBackToRequirement=\{showRequirementDetail\}/);
    const breadcrumbAction = workbenchSource.match(/const showRequirementDetail = \(\) => \{([\s\S]*?)\n    \};/)?.[1];
    assert.ok(breadcrumbAction, 'breadcrumb action remains wired');
    for (const key of ['workItem', 'comment', 'parentComment']) {
        assert.match(breadcrumbAction, new RegExp(`${key}:\\s*undefined`));
    }
    assert.doesNotMatch(breadcrumbAction, /requirement:\s*undefined/);
    assert.match(
        previewDrawerSource,
        /onBackInitialWorkItemToRequirement=\{onInitialWorkItemBackToRequirement\}/,
    );
});

test('drawer state is derived from URL params so browser back and forward stay synchronized', () => {
    assert.match(workbenchSource, /const requirementId = searchParams\.get\('requirement'\)/);
    assert.match(workbenchSource, /const bugDetailId = searchParams\.get\('bug'\)/);
    assert.match(workbenchSource, /const projectDetailId = searchParams\.get\('project'\)/);
    assert.doesNotMatch(workbenchSource, /useState[^\n]*searchParams\.get\('(requirement|bug|project)'\)/);
    assert.doesNotMatch(workbenchSource, /onClosePreview=\{closeDetail\}/);
});

test('clicking outside the workbench bug preview closes the half-screen drawer', () => {
    assert.match(
        workbenchSource,
        /<BugDetailPreviewDrawer[\s\S]*?width="70vw"[\s\S]*?closeOnClickOutside[\s\S]*?withOverlay[\s\S]*?overlayStyle=\{\{ background: 'transparent' \}\}[\s\S]*?onOpenChange=/,
    );
});

test('clicking outside a workbench task preview closes the half-screen drawer', () => {
    assert.match(
        workbenchSource,
        /<RequirementDetailPreviewDrawer[\s\S]*?width="70vw"[\s\S]*?closeOnClickOutside[\s\S]*?withOverlay[\s\S]*?overlayStyle=\{\{ background: 'transparent' \}\}[\s\S]*?onOpenChange=/,
    );
    assert.match(
        previewDrawerSource,
        /closeOnClickOutside = false[\s\S]*?closeOnClickOutside=\{closeOnClickOutside && !previewModalBlocking\}/,
    );
});

test('closing task detail silently refreshes the board so status changes move the card', () => {
    const closeAction = workbenchSource.match(/const closeDetail = \(\) => \{([\s\S]*?)\n    \};/)?.[1];
    assert.ok(closeAction, 'close action remains wired');
    assert.match(closeAction, /refreshBoardMembership\(\)/);
    const refreshAction = workbenchSource.split('const refreshBoardMembership = useCallback(')[1]?.split('const refreshCurrentTab = useCallback(')[0];
    assert.ok(refreshAction);
    assert.match(refreshAction, /resetPagination\(\)[\s\S]*invalidateQueries/);
    assert.match(refreshAction, /queryKey:\s*\['workbench', 'board'\]/);
    for (const key of ['requirement', 'workItem', 'comment', 'parentComment']) {
        assert.match(closeAction, new RegExp(`${key}:\\s*undefined`));
    }
    assert.doesNotMatch(closeAction, /showNotification/);
});

test('pointer dragging explicitly activates at 6px and keeps keyboard dragging enabled', () => {
    assert.match(workbenchSource, /new PointerActivationConstraints\.Distance\(\{ value: 6 \}\)/);
    assert.match(workbenchSource, /const WORKBENCH_DND_SENSORS = \[[\s\S]*?PointerSensor\.configure[\s\S]*?KeyboardSensor[\s\S]*?\]/);
    assert.match(workbenchSource, /<DragDropProvider sensors=\{WORKBENCH_DND_SENSORS\}/);
    assert.match(workbenchSource, /isDragging \? '' : 'focus-visible:ring-2 focus-visible:ring-\[var\(--color-text-text-brand,var\(--app-accent\)\)\]/);
    assert.match(workbenchSource, /isDragging \? 'cursor-grabbing' : 'cursor-grab active:cursor-grabbing'/);
    assert.match(
        workbenchCardSource,
        /viewBox="0 0 12 12"[\s\S]*?M7\.5 10\.25V8\.75H9V10\.25H7\.5Z[\s\S]*?M3 3\.25V1\.75H4\.5V3\.25H3Z/,
    );
    assert.doesNotMatch(workbenchCardSource, /<circle cx="4" cy="2" r="1"/);
});

test('forbidden drop lanes use the Figma dimmed state without a dashed error border', () => {
    assert.match(
        workbenchSource,
        /isInvalidTarget[\s\S]*?cursor-not-allowed border-transparent/,
    );
    assert.match(workbenchSource, /const laneContentStateClass = isInvalidTarget \? 'opacity-30' : 'opacity-100'/);
    assert.match(workbenchSource, /bg-\[var\(--workbench-lane-background\)\] transition-\[border-color,background-color,box-shadow\]/);
    assert.match(workbenchSource, /<header className=\{`[^`]+transition-opacity duration-150 \$\{laneContentStateClass\}`\}>/);
    assert.match(workbenchSource, /<div ref=\{scrollRef\} className=\{`[^`]+transition-opacity duration-150 \$\{laneContentStateClass\}`\}>/);
    assert.doesNotMatch(workbenchSource, /after:bg-\[var\(--color-bg-primary\)\]/);
    assert.doesNotMatch(
        workbenchSource,
        /isInvalidTarget[^\n]+border-dashed/,
    );
    assert.match(
        workbenchSource,
        /const laneDragStateClass = isInvalidTarget[\s\S]*?: 'border-transparent'/,
    );
    assert.doesNotMatch(workbenchSource, /isOver && isAllowed/);
});

test('lane cards keep 8px side padding while the measured scrollbar gutter adapts to zoom', () => {
    assert.match(workbenchSource, /Math\.max\(0, root\.offsetWidth - root\.clientWidth\)/);
    assert.match(workbenchSource, /--workbench-scrollbar-gutter/);
    assert.match(workbenchSource, /<div ref=\{scrollRef\} className=\{`workbench-lane-scroll min-h-0 flex-1[^`]*?p-2/);
    assert.match(workbenchStyles, /width: calc\(100% \+ var\(--workbench-scrollbar-gutter, 0px\)\)/);
    assert.doesNotMatch(workbenchSource, /w-\[calc\(100%\+11px\)\]/);
});

test('dropping over a card still resolves its lane status', () => {
    assert.match(
        workbenchSource,
        /const targetCard = event\.operation\.target\?\.data\.card as BoardCard \| undefined;[\s\S]*?targetCard\?\.status \?\? overStatus/,
    );
});

test('moved cards use measured layout and temporary tail space for an unambiguous centered location', () => {
    assert.match(workbenchSource, /const \[locationTailSpace, setLocationTailSpace\] = useState\(0\)/);
    assert.match(workbenchSource, /Math\.ceil\(\(root\.clientHeight - 76\) \/ 2\)/);
    assert.match(workbenchSource, /data-workbench-location-spacer/);
    assert.doesNotMatch(workbenchSource, /\[contain-intrinsic-size:auto_120px\] \[content-visibility:auto\]/);
    assert.match(
        workbenchSource,
        /locatedCardTimerRef\.current = window\.setTimeout\(\(\) => \{[\s\S]*?setCardLocationRequest\(\(current\) => current\?\.cardId === cardId \? null : current\)/,
    );
});

test('saving a schedule reconciles the current filter then refreshes server membership', () => {
    // Visible membership after saving is covered by WorkbenchBoardPage.test.tsx.
    const scheduleAction = workbenchSource.split('const scheduleMutation = useMutation(')[1]?.split('const assigneeMutation = useMutation(')[0];
    assert.ok(scheduleAction, 'schedule mutation remains available');
    assert.match(scheduleAction, /updateOptimisticWorkbenchCardSchedule/);
    assert.match(scheduleAction, /workbenchBoardQueryKey\(request\.quickFilter\)/);
    assert.match(scheduleAction, /refreshBoardMembership\(\)/);
    assert.doesNotMatch(scheduleAction, /refetchType:\s*'none'/);
});

test('task close returns to its parent requirement without dismissing the requirement preview', () => {
    assert.match(boardPageSource, /onBackToRequirement=\{backToRequirementDetail\}/);
    assert.match(
        boardPageSource,
        /<WorkItemDrawerActions[\s\S]*?onClose=\{closeExecutionView\}/,
    );
});

test('workbench no longer mounts the legacy message tab or its query', () => {
    assert.doesNotMatch(workbenchSource, /useWorkbenchMentionsQuery|<WorkbenchMessages|<Tabs/);
    assert.match(workbenchSource, /aria-label="工作台视图"[\s\S]*?<ManagementTabs/);
});

test('workbench retries reset board pagination and refetch board data', () => {
    const refreshAction = workbenchSource.split('const refreshBoard = useCallback(')[1]?.split('const [transitionFeedback')[0];
    assert.ok(refreshAction);
    assert.match(refreshAction, /resetPagination\(\)[\s\S]*boardQuery\.refetch\(\)/);
});

test('the workbench board keeps the count badge and panel spacing', () => {
    const nav = workbenchSource.match(/<nav\b[^>]*aria-label="工作台视图"[^>]*>/)?.[0];
    assert.ok(nav);
    for (const token of ['flex', 'h-10', 'shrink-0']) assert.ok(nav.includes(token));
    assert.match(workbenchSource, /inline-flex h-4 items-center rounded-\[2px\] border border-solid[^>]+px-1 text-\[12px\]/);
    assert.match(workbenchSource, /<main className="min-h-0 flex-1 overflow-x-auto overflow-y-hidden px-4 pb-\[14px\]">/);
    assert.match(workbenchSource, /workbench-lane-scroll[^`]*overflow-y-auto/);
    assert.doesNotMatch(workbenchSource, /\[scrollbar-gutter:stable\]/);
    assert.match(workbenchSource, /grid min-h-0 flex-1 grid-cols-4 gap-3 pt-3/);
    assert.match(workbenchSource, /bg-\[var\(--workbench-lane-background\)\]/);
    assert.match(workbenchSource, /flex h-8 items-center gap-1\.5 rounded-full bg-\[var\(--color-bg-secondary\)\] px-4 text-\[14px\] font-medium/);
    assert.match(workbenchSource, /border-\[var\(--app-border\)\] px-4 pb-3 pt-4/);
    assert.match(workbenchSource, /title=\{group\.requirementTitle\}/);
    assert.match(workbenchSource, /aria-expanded=\{expanded\}/);
    assert.match(workbenchSource, /space-y-4/);
    assert.match(workbenchSource, /space-y-2/);
});

test('the card schedule picker preserves an incomplete range before saving the full range', () => {
    assert.match(
        workbenchCardSource,
        /viewBox="0 0 14 14"[\s\S]*?M5\.19189 2\.39152H8\.80811[\s\S]*?fill="currentColor"/,
    );
    assert.match(
        workbenchCardSource,
        /const \[scheduleDraft, setScheduleDraft\] = useState<\[Date \| null, Date \| null\]>/,
    );
    assert.match(
        workbenchCardSource,
        /<DateRangePickerDesktop[\s\S]*?\{\.\.\.schedulePickerProps\}[\s\S]*?value=\{scheduleDraft\}/,
    );
    assert.match(
        workbenchCardSource,
        /onDropdownOpen: \(\) => \{[\s\S]*?setScheduleDraft\(savedScheduleValue\)/,
    );
    assert.match(
        workbenchCardSource,
        /onChange=\{\(dates\) => \{\s*setScheduleDraft\(dates\);\s*if \(dates\[0\] && dates\[1\]\) void persistSchedule\(dates\);/,
    );
});

test('schedule panels align left except in the rightmost board lane', () => {
    assert.match(
        workbenchSource,
        /scheduleDropdownPosition=\{column\.status === 'completed' \? 'bottom-end' : 'bottom-start'\}/,
    );
    assert.match(workbenchCardSource, /dropdownPosition: scheduleDropdownPosition/);
});
