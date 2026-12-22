/**
 * @file src/views/project-space/requiredBusinessLineDetail.test.ts
 * @module project-space
 * @description 项目、需求与缺陷详情业务线编辑约束回归测试。
 * @owner miquel-fe
 */
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const projectDetailSource = readFileSync(new URL('./project-manage/detail/ProjectDetailSidebar.tsx', import.meta.url), 'utf8');
const bugDetailSource = readFileSync(new URL('./bugs/ProjectSpaceBugDetailPage.tsx', import.meta.url), 'utf8');
const requirementDetailV5Source = readFileSync(new URL('../requirement-lifecycle/BoardPageV5.tsx', import.meta.url), 'utf8');
const requirementInfoReviewSource = readFileSync(
    new URL('../requirement-lifecycle/work-item-execution-v5/RequirementInfoReviewWorkspace.tsx', import.meta.url),
    'utf8',
);
const requirementApiSource = readFileSync(new URL('../../api/requirementApi.ts', import.meta.url), 'utf8');
const businessLineMultiCascaderSource = readFileSync(
    new URL('../../components/BusinessLineMultiCascader.tsx', import.meta.url),
    'utf8',
);

function getFirstComponentAfter(source: string, marker: string, component: string) {
    const markerIndex = source.indexOf(marker);
    assert.notEqual(markerIndex, -1, `missing marker: ${marker}`);

    const componentMatch = source
        .slice(markerIndex)
        .match(new RegExp(`<${component}\\b[\\s\\S]*?\\/>`));
    assert.ok(componentMatch, `missing ${component} after ${marker}`);
    return componentMatch[0];
}

test('keeps required primary business line selections explicitly non-clearable in every detail view', () => {
    const projectPrimaryBusiness = getFirstComponentAfter(
        projectDetailSource,
        'editKey: \'leadBusinessId\'',
        'ProjectSidebarBusinessLineSelectEditor',
    );
    const bugPrimaryBusiness = getFirstComponentAfter(
        bugDetailSource,
        'label="主导业务线"',
        'BusinessLineCascader',
    );

    assert.doesNotMatch(projectPrimaryBusiness, /allowClear/);
    assert.match(bugPrimaryBusiness, /allowClear=\{false\}/);
});

test('keeps historical inactive business lines visible but disabled in detail editors', () => {
    assert.match(projectDetailSource, /getEditableBusinessTreeCascaderOptions\(businessesData\?\.list \?\? \[\]\)/);
    assert.match(bugDetailSource, /getEditableBusinessTreeCascaderOptions\(businessTreeData\?\.list \?\? \[\]\)/);
    assert.match(requirementDetailV5Source, /getEditableBusinessTreeCascaderOptions\(businessesData\?\.list \?\? \[\]\)/);
    assert.match(requirementDetailV5Source, /getEditableBusinessTreeCascaderOptions\(sidebarBusinessesData\?\.list \?\? \[\]\)/);
    assert.match(requirementInfoReviewSource, /getEditableBusinessTreeCascaderOptions\(businessesData\?\.list \?\? \[\]\)/);
    assert.match(bugDetailSource, /disabled: true/);
});

test('opens the Bug primary business selector immediately so outside blur restores the display field', () => {
    const bugPrimaryBusiness = getFirstComponentAfter(
        bugDetailSource,
        '<SidebarSection title="业务线">',
        'BusinessLineCascader',
    );

    assert.match(bugPrimaryBusiness, /defaultOpened/);
    assert.match(bugPrimaryBusiness, /onDropdownClose=\{\(\) => void saveSelectDraft\(/);
});

test('saves collaboration business lines when clicking outside the Gate UI field or closing its dropdown', () => {
    const projectCollaborationBusiness = getFirstComponentAfter(
        projectDetailSource,
        'editKey: \'collaborationBusinessIds\'',
        'BusinessLineMultiCascader',
    );
    assert.match(
        projectCollaborationBusiness,
        /onBlur=\{\(\) => void handleSaveDetailField\(\['collaborationBusinessIds'\]\)\}/,
    );
    assert.match(businessLineMultiCascaderSource, /onBlur\?: \(\) => void/);
    assert.match(businessLineMultiCascaderSource, /document\.addEventListener\('pointerdown', handleOutsidePointerDown, true\)/);
    assert.match(businessLineMultiCascaderSource, /fieldRef\.current\?\.contains\(event\.target\)/);
    assert.match(businessLineMultiCascaderSource, /onBlur\(\)/);
    assert.doesNotMatch(businessLineMultiCascaderSource, /<MultiSelect[\s\S]*?onBlur=\{onBlur\}/);
    assert.match(businessLineMultiCascaderSource, /onDropdownClose\?: \(\) => void/);
    assert.match(businessLineMultiCascaderSource, /onDropdownClose=\{onDropdownClose\}/);
});

test('keeps the collaboration business selector focused while removing a selected pill', () => {
    assert.match(
        businessLineMultiCascaderSource,
        /onMouseDownCapture=\{keepPillRemoveMouseDownFocused\}/,
    );
    assert.match(
        businessLineMultiCascaderSource,
        /pill\?\.lastElementChild\?\.contains\(event\.target\)[\s\S]*?event\.preventDefault\(\)/,
    );
});

test('treats a missing initiating business in the project detail response as empty', () => {
    assert.match(
        requirementApiSource,
        /fetchProjectDetail[\s\S]*?businessId: data\.businessId\?\.trim\(\) \|\| undefined/,
    );
});

test('saves project detail selectors when their dropdown closes instead of on value change', () => {
    const projectTypeSelect = getFirstComponentAfter(
        projectDetailSource,
        'editKey: \'projectType\'',
        'GateSelect',
    );
    const projectCollaborationBusiness = getFirstComponentAfter(
        projectDetailSource,
        'editKey: \'collaborationBusinessIds\'',
        'BusinessLineMultiCascader',
    );

    assert.match(projectTypeSelect, /onDropdownClose=\{\(\) => void handleSaveDetailField\(\['projectType'\]\)\}/);
    assert.doesNotMatch(projectTypeSelect, /onChange=/);
    assert.match(
        projectCollaborationBusiness,
        /onDropdownClose=\{\(\) => void handleSaveDetailField\(\['collaborationBusinessIds'\]\)\}/,
    );
    assert.match(projectDetailSource, /if \(!open\) void handleSaveDetailField\(\['approvalDate'\]\)/);
});

test('saves Bug detail multi-select drafts when their dropdown closes', () => {
    const bugClientTypeSelect = getFirstComponentAfter(
        bugDetailSource,
        'label="缺陷所属端"',
        'Select',
    );

    assert.match(bugClientTypeSelect, /clientTypeDraftRef\.current = next/);
    assert.match(bugClientTypeSelect, /onDropdownVisibleChange=\{\(open\) =>/);
    assert.match(bugClientTypeSelect, /saveClientTypeDraft\(close\)/);
    assert.match(bugDetailSource, /assigneeDraftRef\.current = next/);
    assert.match(bugDetailSource, /if \(!open\) void handleSaveAssignee\(\)/);
    assert.match(bugDetailSource, /if \(!open\) void saveDraft\(\)/);
});

test('keeps Bug detail single-select changes local until their dropdown closes', () => {
    const bugTypeSelect = getFirstComponentAfter(
        bugDetailSource,
        'label="缺陷类型"',
        'Select',
    );
    const discoveryMethodSelect = getFirstComponentAfter(
        bugDetailSource,
        'label="发现手段"',
        'Select',
    );

    assert.match(bugTypeSelect, /selectDraftRef\.current\.bugType = value/);
    assert.match(bugTypeSelect, /onDropdownVisibleChange=\{\(open\) =>/);
    assert.doesNotMatch(bugTypeSelect, /onPatch\(/);
    assert.match(discoveryMethodSelect, /selectDraftRef\.current\.discoveryMethod = value/);
    assert.match(discoveryMethodSelect, /onDropdownVisibleChange=\{\(open\) =>/);
    assert.doesNotMatch(discoveryMethodSelect, /onPatch\(/);
});

test('keeps optional Bug auto source clear isolated to the detail editor', () => {
    const bugAutoSourceSelect = getFirstComponentAfter(
        bugDetailSource,
        'label="自动化创建来源"',
        'Select',
    );

    assert.match(bugAutoSourceSelect, /allowClear/);
    assert.match(bugDetailSource, /const \[autoSourceDraft, setAutoSourceDraft\] = useState<string \| undefined>\(bug\.autoSource \|\| undefined\)/);
    assert.match(bugAutoSourceSelect, /value=\{autoSourceDraft\}/);
    assert.match(bugAutoSourceSelect, /setAutoSourceDraft\(nextAutoSource\)/);
    assert.match(bugAutoSourceSelect, /setAutoSourceDraft\(undefined\)/);
    assert.match(bugAutoSourceSelect, /autoSourceDraftRef\.current = undefined/);
    assert.match(bugAutoSourceSelect, /onDropdownVisibleChange=\{\(open\) =>/);
    assert.match(bugAutoSourceSelect, /\{ autoSource: autoSourceDraftRef\.current \|\| '' \}/);
    assert.doesNotMatch(bugAutoSourceSelect, /onPatch\(/);
});
