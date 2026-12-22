/**
 * @file src/views/project-space/managementFormRenewal.test.ts
 * @module project-space
 * @description 项目、需求与 BUG 管理表单焕新的一致性回归测试。
 * @owner Steve-Tools-FE, black-fe, jory, jory-ai, miquel-fe, wick-fe
 */
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const projectSource = readFileSync(new URL('./project-manage/table/ProjectSpaceProjectsPage.tsx', import.meta.url), 'utf8');
const projectCreateSource = readFileSync(new URL('./project-manage/create/ProjectCreateDrawer.tsx', import.meta.url), 'utf8');
const projectManagementStylesSource = readFileSync(new URL('./ProjectManagementPage.module.css', import.meta.url), 'utf8');
const requirementSource = readFileSync(new URL('../requirement-create/CreateRequirementPage.tsx', import.meta.url), 'utf8');
const bugSource = readFileSync(new URL('./bugs/BugCreateModal.tsx', import.meta.url), 'utf8');
// REQ-4156：新建 BUG 改为左主内容 + 右属性侧栏，属性字段挪到侧栏、附件规则抽到独立模块。
const bugSidebarSource = readFileSync(new URL('./bugs/BugCreateSidebar.tsx', import.meta.url), 'utf8');
const bugAttachmentRulesSource = readFileSync(new URL('./bugs/bugAttachmentRules.ts', import.meta.url), 'utf8');
const stylesSource = readFileSync(
    new URL('../../components/advanced-entity/managementFormStyles.ts', import.meta.url),
    'utf8',
);
const datePickerSource = readFileSync(
    new URL('../../components/advanced-entity/ManagementDatePicker.tsx', import.meta.url),
    'utf8',
);
const cascaderSource = readFileSync(new URL('../../ui/CascaderSelect.tsx', import.meta.url), 'utf8');
const mainSource = readFileSync(new URL('../../main.tsx', import.meta.url), 'utf8');

test('loads Gate UI H5 tokens before responsive component styles', () => {
    const h5GlobalIndex = mainSource.indexOf("import '@gate/gate-ui/styles/h5-global.css';");
    const componentStylesIndex = mainSource.indexOf("import '@gate/gate-ui/styles.css';");

    assert.ok(h5GlobalIndex >= 0);
    assert.ok(componentStylesIndex > h5GlobalIndex);
});

test('keeps project and requirement drawers on their annotated form geometry', () => {
    assert.match(projectSource, /<ProjectCreateDrawer/);
    assert.match(projectCreateSource, /h-\[58px\]/);
    assert.match(projectCreateSource, /w-\[272px\]/);
    assert.match(projectCreateSource, /<footer className="flex w-full shrink-0 items-center justify-end gap-3/);

    assert.match(requirementSource, /MANAGEMENT_FORM_CLASS_NAME/);
    assert.match(requirementSource, /ManagementFormSectionTitle/);
    assert.doesNotMatch(requirementSource, /MANAGEMENT_FORM_HEADER_CLASS_NAME|MANAGEMENT_FORM_TITLE_CLASS_NAME|MANAGEMENT_FORM_BODY_CLASS_NAME|MANAGEMENT_FORM_FOOTER_CLASS_NAME/);

    assert.match(stylesSource, /\[&_\.ant-form-item\]:mb-6/);
    assert.match(stylesSource, /\[&_\.ant-form-item-label\]:!pb-1/);
    assert.match(stylesSource, /text-\[14px\]/);
    assert.match(stylesSource, /font-normal/);
    assert.match(stylesSource, /MANAGEMENT_FORM_COUNTED_INPUT_STYLES/);
    assert.match(stylesSource, /--gui-input-suffix-px': '36px'/);
    assert.match(requirementSource, /styles=\{MANAGEMENT_FORM_COUNTED_INPUT_STYLES\}/);
    assert.match(stylesSource, /h-16 shrink-0 items-center px-8/);
    assert.match(stylesSource, /text-\[20px\] font-semibold/);
    assert.match(stylesSource, /overflow-y-auto overflow-x-hidden px-8 py-6/);
});

test('aligns the project create header and close button with requirement creation', () => {
    assert.match(
        projectCreateSource,
        /flex h-\[48px\][^"\n]*border-b[^"\n]*px-8/,
    );
    assert.match(
        projectCreateSource,
        /aria-label="关闭新建项目"[\s\S]*?className="ml-auto flex h-9 w-9[\s\S]*?<svg width="16" height="16" viewBox="0 0 20 20"/,
    );
    assert.match(projectCreateSource, /M10\.0058 8\.94238L15\.6593 3\.2889/);
    assert.doesNotMatch(projectCreateSource, /<DrawerClose ariaLabel="关闭新建项目"/);
    assert.match(projectManagementStylesSource, /\.createHeader \{[\s\S]*?height: 48px;/);
    assert.match(
        projectManagementStylesSource,
        /\.createHeader button \{[\s\S]*?background: var\(--color-cmpt-button-soft, var\(--app-surface-alt\)\);/,
    );
    assert.match(
        projectManagementStylesSource,
        /\.createHeader button:hover \{[\s\S]*?background: var\(--color-cmpt-button-soft-active, var\(--app-surface-alt\)\);/,
    );
});

test('prevents duplicate project creation and only closes the drawer for Nexus sync errors', () => {
    assert.match(projectCreateSource, /submitInFlightRef = useRef\(false\)/);
    assert.match(projectCreateSource, /if \(submitInFlightRef\.current \|\| createProject\.isPending\) return;/);
    assert.match(projectCreateSource, /submitInFlightRef\.current = true;/);
    assert.match(projectCreateSource, /showNotification\(\{ type: 'success', message: '项目创建成功' \}\);\s*handleClose\(true\);\s*await onCreated\(\);/);
    assert.match(projectCreateSource, /function isNexusSyncError\(error: unknown\)/);
    assert.match(projectCreateSource, /catch \(error: unknown\) \{\s*if \(isNexusSyncError\(error\)\) handleClose\(true\);\s*showErrorToast/);
    assert.match(projectCreateSource, /finally \{\s*submitInFlightRef\.current = false;\s*\}/);
});

test('aligns every BUG create sidebar dropdown to the right edge of its field', () => {
    // 属性行、关联需求、经办人在侧栏局部覆盖为 bottom-end；主导业务线组件自身已是 bottom-end
    assert.match(bugSidebarSource, /const SIDEBAR_DROPDOWN_POSITION = 'bottom-end'/);
    const overrides = bugSidebarSource.match(/dropdownPosition=\{SIDEBAR_DROPDOWN_POSITION\}/g) ?? [];
    assert.strictEqual(overrides.length, 4);
    assert.doesNotMatch(bugSidebarSource, /dropdownPosition="bottom-start"/);
});

test('renders the bug create drawer as left main content plus right property sidebar (REQ-4156)', () => {
    assert.match(bugSource, /h-\[58px\][\s\S]*?border-b[\s\S]*?px-8/);
    assert.match(bugSource, />\s*新建BUG\s*</);
    assert.match(bugSource, /<DrawerClose[\s\S]*?ariaLabel="关闭新建 BUG"[\s\S]*?disabled=\{submitting\}[\s\S]*?onClick=\{handleClose\}/);
    // 与 CreateRequirementPage 同构：主体 px-6，左侧滚动区 + 右侧 272px 侧栏
    assert.match(bugSource, /BUG_CREATE_BODY_CLASS_NAME = 'min-h-0 flex-1 overflow-hidden[\s\S]*?px-6'/);
    assert.match(bugSource, /BUG_CREATE_LEFT_SCROLL_CLASS_NAME = 'min-h-0 flex-1 overflow-y-auto overflow-x-hidden'/);
    assert.match(bugSidebarSource, /w-\[272px\] shrink-0/);
    assert.doesNotMatch(bugSource, /grid w-full grid-cols-2/);
    // 左侧：标题 → 描述 → 附件 → 连续创建 → 底栏；右侧：属性 / 归属关联 / 参与人员
    assert.match(bugSource, /name="title"[\s\S]*?name="description"[\s\S]*?<FileUpload[\s\S]*?<GateCheckbox[\s\S]*?\{formFooter\}[\s\S]*?<BugCreateSidebar/);
    assert.match(bugSidebarSource, /name="severity"[\s\S]*?name="bugType"[\s\S]*?name="clientType"[\s\S]*?name="discoveryMethod"[\s\S]*?name="discoveryPhase"[\s\S]*?name="reproducible"[\s\S]*?name="autoSource"[\s\S]*?name="primaryBusinessId"[\s\S]*?name="requirementId"[\s\S]*?name="assigneeUserIds"/);
    assert.match(bugSidebarSource, /<SidebarSection title="属性">[\s\S]*?<SidebarSection title="归属关联">[\s\S]*?<SidebarSection title="参与人员">/);
    assert.match(bugSource, /Form\.useWatch\('title', form\)/);
    assert.match(bugSource, /\{watchedTitle\.length\} \/ \{BUG_TITLE_MAX_LENGTH\}/);
    assert.match(bugSource, /BUG_TITLE_MAX_LENGTH = 120/);
    assert.match(bugSource, /BUG_CREATE_FOOTER_CLASS_NAME = 'flex w-full shrink-0 items-center justify-end gap-3[\s\S]*?pt-4 pr-6 pb-8'/);
    assert.match(bugSource, /<GateButton type="secondary" size="md"/);
    assert.match(bugSource, /<GateButton type="primary" size="md"/);
    assert.doesNotMatch(bugSource, /ManagementFormSectionTitle/);
});

test('only offers active business lines when creating projects and bugs', () => {
    assert.match(projectSource, /getSelectableBusinessTreeCascaderOptions\(businessesData\?\.list \?\? \[\]\)/);
    assert.match(bugSource, /getSelectableBusinessTreeCascaderOptions\(businessTreeData\?\.list \?\? \[\]\)/);
    assert.match(bugSource, /原选择的业务线已停用或不可用，请重新选择/);
    assert.match(bugSource, /resolveBusinessLineOptionSelection\(businessOptions, values\.primaryBusinessId\)/);
});

test('removes the iteration field while preserving bug creation behavior', () => {
    for (const removed of [
        'iterationId',
        'useIterationsQuery',
        'formatIterationOptionLabel',
        'IterationType',
        'selectedIterationId',
        '所属迭代',
    ]) {
        assert.equal(bugSource.includes(removed), false, `expected ${removed} to be removed`);
    }

    assert.match(bugSource, /severity: 'major'/);
    assert.match(bugSource, /reproducible: 'consistent'/);
    assert.match(bugSource, /assigneeUserIds: \[\]/);
    assert.match(bugSource, /description: DESCRIPTION_TEMPLATE_HTML/);
    assert.match(bugSource, /requirementFixed=\{Boolean\(fixedRequirement\)\}/);
    assert.match(bugSidebarSource, /readOnly=\{fixed\}/);
    // REQ-4156 附件：最多 50 份，单份 50MB，支持 MOV 与压缩包
    assert.match(bugAttachmentRulesSource, /BUG_ATTACHMENT_MAX_COUNT = 50/);
    assert.match(bugAttachmentRulesSource, /BUG_ATTACHMENT_MAX_BYTES = 50 \* 1024 \* 1024/);
    assert.match(bugSource, /showNotification\(\{ type: 'success', message: 'BUG 已创建' \}\)/);
    assert.match(bugSource, /queryKey: \['bugs'\]/);
    assert.match(bugSource, /queryKey: \['bugs-tab-counts'\]/);
    assert.match(bugSource, /queryKey: \['bug-summary'\]/);
    for (const validationMessage of [
        '请输入 BUG 标题',
        '请选择缺陷类型',
        '请选择所属端',
        '请选择发现手段',
        '请选择发现阶段',
        '请选择是否必现',
        '请选择经办人',
        '请输入 BUG 描述',
    ]) {
        assert.equal(`${bugSource}\n${bugSidebarSource}`.includes(validationMessage), true, `expected ${validationMessage} to remain`);
    }
    // 页面手动建单业务线必填（产品 2026-09-20 要求改回）；后端 F11 仍允许留空，只约束前端表单。
    assert.match(bugSidebarSource, /name="primaryBusinessId"[^>]*rules=\{\[\{ required: true, message: '请选择主导业务线' \}\]\}/);
    // 业务线留空时，Bug 只能靠空间归属被列表查到，提交必须带上 spaceId，
    // 否则后端推不出归属会直接拒绝创建。
    assert.match(bugSource, /spaceId: spaceId \?\? undefined/);
});
test('removes collaboration business line from bug creation', () => {
    assert.doesNotMatch(bugSource, /协作业务线|collaborationBusinessIds|BusinessLineMultiCascader/);
});

test('locks requirement-detail bug creation to a locally constructed current requirement option', () => {
    assert.match(
        bugSource,
        /function buildFixedBugRequirementOption[\s\S]*?value: requirement\.id[\s\S]*?requirement\.requirementNo[\s\S]*?requirement\.title/,
    );
    assert.match(bugSource, /if \(fixedRequirementOption\) return \[fixedRequirementOption\]/);
    assert.match(bugSource, /requirementId: fixedRequirement\?\.id/);
    assert.match(bugSource, /initialValues=\{initialFormValues\}/);
    assert.match(bugSource, /requirementFixed=\{Boolean\(fixedRequirement\)\}/);
    assert.match(bugSource, /requirementId: fixedRequirement\?\.id \|\| values\.requirementId/);
});

test('uses the shared Gate date picker and preserves date payload formats', () => {
    assert.match(datePickerSource, /DatePickerDesktop/);
    assert.match(datePickerSource, /allowSingleDateInRange = true/);
    assert.match(datePickerSource, /allowSingleDateInRange=\{allowSingleDateInRange\}/);
    assert.match(datePickerSource, /locale="zh"/);
    assert.match(datePickerSource, /h="40px"/);
    assert.match(datePickerSource, /r="6px"/);
    assert.match(datePickerSource, /px="8px"/);
    assert.match(datePickerSource, /fz="14px"/);
    assert.doesNotMatch(datePickerSource, /h=\{40\}/);
    assert.match(datePickerSource, /withinPortal=\{false\}/);
    assert.equal((projectCreateSource.match(/<ManagementDatePicker/g) ?? []).length, 0);
    assert.equal((requirementSource.match(/<ManagementDatePicker/g) ?? []).length, 1);
    assert.doesNotMatch(projectCreateSource, /getTime\(\) \/ 1000/);
    assert.match(requirementSource, /dayjs\(values\.date\)\.format\('YYYY-MM-DD'\)/);
});

test('keeps cascader clear actions together with a visible dropdown arrow', () => {
    assert.match(cascaderSource, /<SelectClearButton/);
    assert.match(cascaderSource, /testId=\{dataTestId \? `\$\{dataTestId\}-clear` : undefined\}/);
    assert.match(cascaderSource, /<SelectChevronIcon[\s\S]*?opened=\{popoverOpened\}/);
    assert.match(cascaderSource, /width: clearable \? 52 : 32/);
    // REQ-4156：清除按钮 + 箭头位于侧栏行编辑器内（关联需求 / 创建来源）
    assert.match(bugSidebarSource, /<SelectClearButton[\s\S]*?ariaLabel="清除关联需求"[\s\S]*?<SelectChevronIcon opened=\{opened\} \/>/);
    assert.match(bugSidebarSource, /clearLabel="清除自动化创建来源"/);
    assert.match(bugSidebarSource, /styles=\{\{ section: \{ width: 52 \} \}\}/);
    assert.match(bugSidebarSource, /placeholder="请选择\(可多选\)"/);
});

test('forwards BUG requirement input to the remote requirement search', () => {
    assert.match(bugSource, /const debouncedRequirementKeyword = useDebounce\(requirementSearchInput, \{ wait: 300 \}\)\.trim\(\)/);
    assert.match(bugSource, /title: debouncedRequirementKeyword \|\| undefined/);
    assert.match(bugSource, /onRequirementSearch=\{setRequirementSearchInput\}/);
    assert.match(
        bugSidebarSource,
        /name="requirementId"[\s\S]*?<RequirementRow[\s\S]*?onSearch=\{onRequirementSearch\}/,
    );
    assert.match(bugSidebarSource, /onInput=\{\(event\) => onSearch\(event\.currentTarget\.value\)\}/);
});

test('keeps footer actions at the annotated 40px height without divider classes', () => {
    assert.match(stylesSource, /MANAGEMENT_FORM_FOOTER_CLASS_NAME/);
    assert.doesNotMatch(stylesSource, /MANAGEMENT_FORM_FOOTER_CLASS_NAME[\s\S]*?border-t/);
    for (const source of [projectCreateSource, requirementSource]) {
        assert.match(source, /h=\{40\}/);
    }
});
