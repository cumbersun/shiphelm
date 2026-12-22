/**
 * @file src/views/requirement-create/requirementCreateRenewal.test.ts
 * @module requirement-create
 * @description 新建需求焕新表单与共享组件契约回归测试。
 * @owner miquel-fe
 */
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const source = readFileSync(new URL('./CreateRequirementPage.tsx', import.meta.url), 'utf8');
const requirementApiSource = readFileSync(new URL('../../api/requirementApi.ts', import.meta.url), 'utf8');
const cascaderSource = readFileSync(new URL('../../ui/CascaderSelect.tsx', import.meta.url), 'utf8');
const selectClearButtonSource = readFileSync(new URL('../../ui/SelectClearButton.tsx', import.meta.url), 'utf8');
const businessLineCascaderSource = readFileSync(
    new URL('../../components/BusinessLineCascader.tsx', import.meta.url),
    'utf8',
);
const businessLineMultiCascaderSource = readFileSync(
    new URL('../../components/BusinessLineMultiCascader.tsx', import.meta.url),
    'utf8',
);
const managementFormStylesSource = readFileSync(
    new URL('../../components/advanced-entity/managementFormStyles.ts', import.meta.url),
    'utf8',
);
const managementDatePickerSource = readFileSync(
    new URL('../../components/advanced-entity/ManagementDatePicker.tsx', import.meta.url),
    'utf8',
);
const userSelectSource = readFileSync(new URL('../../ui/UserSelect.tsx', import.meta.url), 'utf8');

test('uses Gate UI controls and the Figma-aligned requirement sections', () => {
    assert.match(source, /Button as GateButton/);
    assert.match(source, /Input as GateInput/);
    assert.match(source, /UserSelect, type UserSelectProps/);
    assert.match(source, /Select as GateSelect/);
    assert.match(source, /<ManagementFormSectionTitle>项目信息<\/ManagementFormSectionTitle>/);
    assert.match(source, /<ManagementFormSectionTitle>需求参与人员<\/ManagementFormSectionTitle>/);
    assert.match(source, /grid-cols-\[104px_minmax\(0,1fr\)_32px\]/);
    assert.match(source, /MANAGEMENT_FORM_CLASS_NAME/);
    assert.match(source, /MANAGEMENT_FORM_HEADER_CLASS_NAME/);
    assert.match(managementFormStylesSource, /\[&_\.ant-form-item\]:mb-6/);
    assert.match(managementFormStylesSource, /text-\[20px\] font-semibold/);
    assert.match(managementFormStylesSource, /px-8/);
    assert.doesNotMatch(source, /REQUIREMENT_FIELD_STYLES/);
    assert.doesNotMatch(source, /RequirementUserMultiSelect/);
});

test('reuses the project form interaction pattern for requirement inputs', () => {
    assert.match(source, /<CountedInput maxLength=\{100\} placeholder="请输入需求名称" \/>/);
    assert.match(source, /type="primary"[\s\S]*?withinPortal=\{false\}[\s\S]*?zIndex=\{REQUIREMENT_DROPDOWN_Z_INDEX\}/);
    assert.equal((source.match(/<FormUserSelect/g) ?? []).length, 2);
    assert.equal((source.match(/valuePropName="selectedIds"/g) ?? []).length, 3);
    assert.equal((source.match(/trigger="onSelectedIdsChange"/g) ?? []).length, 3);
    assert.match(source, /loading=\{participantSelectLoading\}/);
    assert.match(userSelectSource, /<SelectChevronIcon[\s\S]*?opened=\{dropdownOpened\}/);
    assert.match(userSelectSource, /searchBoxLoading=\{loading\}/);
    assert.match(userSelectSource, /zIndex=\{zIndex\}/);
    assert.match(source, /name="watcherIds"[\s\S]*?label="关注人"[\s\S]*?valuePropName="selectedIds"/);
    assert.match(source, /placeholder="请选择关注人"[\s\S]*?withinPortal=\{false\}/);
    assert.match(source, /radius=\{4\}/);
    assert.match(source, /const hasFormNotices =/);
    assert.doesNotMatch(source, /validateTrigger="onBlur"/);
});
test('marks requirement description as required like the title field', () => {
    assert.match(source, /name="description"[\s\S]*?label=\{<span>需求描述/);
    assert.match(source, /name="description"[\s\S]*?rules=\[\{[\s\S]*?required: true/);
});

test('keeps the default PD value present in Gate UI MultiSelect data before users finish loading', () => {
    assert.match(source, /if \(creatorId && !byValue\.has\(creatorId\)\)/);
    assert.match(source, /label: creatorName \|\| creatorId/);
    assert.match(source, /INITIAL_REQUIREMENT_CREATE_PARTICIPANT_ROLES\.map\(\(\{ role \}\) => \[role, \[\]\]\)/);
    assert.match(source, /const addableRoleOptions = useMemo\(\(\) =>/);
    assert.match(source, /return roleOptions\.filter\(\(option\) =>/);
});

test('keeps existing creation data and watcher persistence intact', () => {
    assert.match(source, /templateId: values\.templateId/);
    assert.match(source, /expectedGoLive: values\.date \? dayjs\(values\.date\)\.format\('YYYY-MM-DD'\) : null/);
    assert.match(source, /addRequirementMembers\(createdRequirement\.id/);
    assert.match(source, /memberType: 'WATCHER'/);
});

test('sends relatedRequirementIds on create and searches across spaces', () => {
    assert.match(source, /name="relatedRequirementIds"/);
    assert.match(source, /label="关联需求"/);
    assert.match(source, /name="relatedRequirementIds"[\s\S]*name="date"/);
    assert.match(source, /relatedRequirementIds: \(values\.relatedRequirementIds as string\[\] \| undefined\)\?\.filter\(Boolean\) \|\| undefined/);
    assert.match(source, /useSearchRequirementsForRelatedQuery/);
    assert.match(source, /toRelatedRequirementOption/);
    assert.match(source, /mergeRelatedRequirementOptions/);
    assert.match(source, /isRelatedRequirementSearchOptionVisible\(search, option\)/);
    assert.match(source, /targetComponent=/);
    assert.match(source, /rounded-full border border-solid border-\[var\(--color-line-border-subtle/);
    assert.doesNotMatch(source, /<ManagementFormSectionTitle>其他信息<\/ManagementFormSectionTitle>[\s\S]*name="relatedRequirementIds"/);
    assert.doesNotMatch(source, /usePatchRequirementRelatedMutation/);
    assert.doesNotMatch(source, /patchReq\.mutateAsync/);
});

test('defaults lead business and project from the current user recent-selection endpoint', () => {
    // 「最近使用」不再各自 setFieldValue，而是作为初值仲裁里 defaults 那一档的取值来源。
    // 复制需求 / 有草稿时这一档用不上，连请求都不会发。
    assert.match(source, /useRecentRequirementSelectionQuery\(currentSpaceId, \{ enabled: needsDefaultValueSources \}\)/);
    assert.match(source, /const seedDefaults = useMemo\(/);
    assert.match(source, /recentLeadBusiness\?\.leadBusinessId\?\.trim\(\)/);
    assert.match(source, /resolveBusinessLineSelection\(businessLines, recentBusinessId\)/);
    assert.match(source, /leadBusinessId: formInitialValues\.leadBusinessId \?\? fallbackBusinessId/);
    assert.match(requirementApiSource, /useRecentRequirementSelectionQuery/);
    assert.match(requirementApiSource, /\/api\/user\/recent-selections/);
    assert.match(source, /recentLeadBusiness\?\.projectId\?\.trim\(\)/);
    assert.match(source, /project: formInitialValues\.project \?\? fallbackProjectId/);
});

test('only offers active business lines and rejects a stale restored selection', () => {
    assert.match(source, /getSelectableBusinessTreeCascaderOptions\(businessTreeData\?\.list \?\? \[\]\)/);
    assert.match(source, /const leadBusinessSelection = resolveBusinessLineOptionSelection\(businessLineOptions, values\.leadBusinessId\)/);
    assert.match(source, /if \(!leadBusinessSelection\)/);
    assert.match(source, /原选择的业务线已停用或不可用，请重新选择/);
    assert.match(source, /name: 'leadBusinessId', value: undefined/);
});

test('creates and copies requirements into the lead business line space', () => {
    assert.match(source, /resolveRequirementCreateSpaceId/);
    assert.match(source, /resolveLeadBusinessSpaceId/);
    assert.match(source, /findBusinessSpaceIdInTree/);
    assert.match(source, /optionSpaceId: leadBusinessSelection\.spaceId/);
    assert.match(source, /fallbackSpaceId: currentSpaceId/);
    assert.match(source, /spaceId: requirementSpaceId/);
    assert.match(source, /useProjectsQuery\(\s*targetSpaceId/);
    assert.match(source, /所属项目不属于主导业务线所在空间，请重新选择项目/);
    assert.doesNotMatch(source, /spaceId: currentSpaceId \|\| undefined/);
    assert.match(
        source,
        /detailSpaceId = createdRequirement\.spaceId \?\? spaceId \?\? detailSearchParams\.get\('spaceId'\) \?\? currentSpaceId/,
    );
});

test('keeps requirement template selection in embedded creation forms', () => {
    const projectInfoSection = source.slice(
        source.indexOf('<ManagementFormSectionTitle>项目信息</ManagementFormSectionTitle>'),
        source.indexOf('<ManagementFormSectionTitle>需求参与人员</ManagementFormSectionTitle>'),
    );
    const fieldOrder = ['title', 'project', 'priority', 'templateId', 'leadBusinessId']
        .map((fieldName) => projectInfoSection.indexOf(`name="${fieldName}"`));

    assert.match(
        source,
        /<ManagementFormSectionTitle>项目信息<\/ManagementFormSectionTitle>[\s\S]*?<Form\.Item\s+name="templateId"[\s\S]*?label="需求模板"/,
    );
    assert.doesNotMatch(source, /\{!embedded \? \([\s\S]*?name="templateId"/);
    assert.ok(fieldOrder.every((position) => position >= 0));
    assert.deepEqual(fieldOrder, [...fieldOrder].sort((a, b) => a - b));
});

test('keeps optional cascader clearing inside the requirement drawer', () => {
    assert.match(source, /withinPortal=\{false\}/);
    assert.match(cascaderSource, /visible=\{Boolean\(terminalValue\)\}/);
    assert.match(selectClearButtonSource, /aria-hidden=\{!visible\}/);
    assert.match(selectClearButtonSource, /visible \? 'pointer-events-auto visible' : 'pointer-events-none invisible'/);
    assert.match(businessLineCascaderSource, /clearable: allowClear/);
    assert.match(cascaderSource, /<SelectClearButton/);
    assert.match(selectClearButtonSource, /viewBox="0 0 20 20"/);
    assert.match(selectClearButtonSource, /M10\.0003 18\.3334/);
});

test('renders collaboration business lines as the annotated Gate UI pills', () => {
    assert.match(businessLineMultiCascaderSource, /<div[\s\S]*?dir="ltr"[\s\S]*?<MultiSelect/);
    assert.match(businessLineMultiCascaderSource, /<MultiSelect/);
    assert.match(businessLineMultiCascaderSource, /enablePill/);
    assert.match(businessLineMultiCascaderSource, /defaultArrowType: 'line'/);
    assert.match(businessLineMultiCascaderSource, /--gui-multiSelect-pill-bg:var\(--color-bg-primary,#fff\)/);
    assert.match(businessLineMultiCascaderSource, /--gui-multiSelect-pill-fz:14px/);
    assert.match(businessLineMultiCascaderSource, /--gui-multiSelect-pill-fw:400/);
    assert.match(businessLineMultiCascaderSource, /--gui-multiSelect-pill-h:28px/);
    assert.match(businessLineMultiCascaderSource, /--gui-multiSelect-pill-r:999px/);
    assert.match(businessLineMultiCascaderSource, /isShowClearButton: false/);
    assert.match(businessLineMultiCascaderSource, /pill: \[pillClassName, allowClear \? undefined : '\[&>div\]:!hidden'\]/);
});

test('keeps every requirement form popup inside the right drawer', () => {
    const gateSelectTags = source.match(/<(?:GateSelect|FormUserSelect)\b[\s\S]*?\/>/g) ?? [];
    assert.ok(gateSelectTags.length > 0);
    gateSelectTags.forEach((tag) => assert.match(tag, /withinPortal=\{false\}/));
    assert.match(source, /<ManagementDatePicker zIndex=\{REQUIREMENT_DROPDOWN_Z_INDEX\} \/>/);
    assert.match(managementDatePickerSource, /from '@gate\/date'/);
    assert.match(managementDatePickerSource, /withinPortal=\{false\}/);
});
test('scrolls the attachment section into the visible form area after upload', () => {
    assert.match(source, /const attachmentSectionRef = useRef<HTMLDivElement>\(null\)/);
    assert.match(source, /const formScrollRef = useRef<HTMLDivElement>\(null\)/);
    assert.match(source, /attachmentRect\.bottom > visibleBottom/);
    assert.match(source, /scrollContainer\.scrollTop \+= attachmentRect\.bottom - visibleBottom/);
    assert.match(source, /ref=\{formScrollRef\}/);
    assert.match(source, /ref=\{attachmentSectionRef\}/);
});
