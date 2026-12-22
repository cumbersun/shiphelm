import { PropertyTag } from '@/ui/PropertyTag';
import { CascaderOptionLabel } from '@/ui/CascaderOptionViews';
import { PropertySelectOption } from '@/ui/PropertySelectOption';
import { propertyMenuProps } from '@/ui/propertyPresentation';
import { PropertyValueTags } from '@/components/properties/PropertyValueTags';
/**
 * @file src/views/project-space/project-manage/detail/ProjectDetailSidebar.tsx
 * @module project-space/project-manage/detail
 * @description 项目详情右侧属性栏组装
 * @owner miquel-fe
 */
import { Form } from 'antd';
import { PropertySelectionFeedback } from '@/ui/PropertySelectionFooter';
import type { FormInstance } from 'antd/es/form';
import { useCallback, useState, type ReactNode } from 'react';
import { SidebarMultilineTextField } from '@/views/requirement-lifecycle/SidebarMultilineTextField';
import type { Project } from '@/api/requirementApi';
import { CollabChatField, usePendingSave } from '@/components/collab-chat';
import { getBusinessTreeCascaderOptions } from '@/api/parentBusinessApi';
import { sidebarFieldValueTextClass } from '@/views/requirement-lifecycle/requirementDetailSidebarRowLayout';
import {
    ProjectBusinessLineIcon,
    ProjectPriorityIcon,
    ProjectRequirementIcon,
    ProjectScheduleIcon,
    ProjectTypeIcon,
} from '../../detail-sidebar/icons';
import { valueOrPending } from './ProjectDetailDrawerModel';
import { ProjectTagEditor } from '../create/ProjectTagEditor';
import { ProjectStatusIcon } from '../create/projectCreateOptions';
import { ProjectDetailSidebarFieldRow } from './sidebar/ProjectDetailSidebarFieldRow';
import {
    ProjectSidebarBusinessLineSelectEditor,
    ProjectSidebarCollaborationBusinessEditor,
    ProjectSidebarFormDatePicker,
    ProjectSidebarFormSelect,
    ProjectSidebarLocalMultiSelectField,
    ProjectSidebarLocalSelectField,
    ProjectSidebarReadonlyValueRow,
} from './sidebar/projectSidebarFields';
import {
    ProjectSidebarFieldRow,
    ProjectSidebarGroup,
    PROJECT_SIDEBAR_DATE_FORM_ITEM_CLASS,
    PROJECT_SIDEBAR_FORM_ITEM_CLASS,
    PROJECT_SIDEBAR_TYPE_SELECT_POPOVER_WIDTH,
    ProjectSidebarPropertySaveStatus,
} from './sidebar/projectSidebarLayout';
import {
    projectBenefitLabel,
    resolveProjectBenefitValue,
    type ProjectSidebarSelectOption,
} from './sidebar/projectSidebarOptions';
import { ProjectBenefitIcon } from './sidebar/projectBenefitIcons';
import { ProjectHealthIcon, renderProjectHealthSelectOption } from './sidebar/projectHealthIcons';
import { ProjectCoreMemberEditor } from './sidebar/ProjectCoreMemberEditor';
import {
    formatDate,
    type ProjectDetailEditKey,
    type ProjectDetailFormValues,
} from './detailFormModel';

export interface ProjectDetailSidebarProps {
    saving?: boolean;
    saveError?: boolean;
    saveErrorField?: keyof ProjectDetailFormValues;
    onMilestoneChange: (value: string) => Promise<void>;
    detailForm: FormInstance<ProjectDetailFormValues>;
    projectForDisplay: Project;
    spaceId?: string;
    businessLineOptions: ReturnType<typeof getBusinessTreeCascaderOptions>;
    isBusinessesLoading: boolean;
    primaryBusinessLabel: string;
    collaborationBusinessLabels: string[];
    statusMeta: ReturnType<typeof import('./ProjectDetailDrawerModel').getProjectDetailStatusMeta>;
    statusOptions: ProjectSidebarSelectOption[];
    projectTypeOptions: ProjectSidebarSelectOption[];
    projectLevelOptions: ProjectSidebarSelectOption[];
    healthOptions: ProjectSidebarSelectOption[];
    benefitOptions: ProjectSidebarSelectOption[];
    requirementsTotal: number;
    detailTags: string[];
    onDetailTagsChange: (tags: string[]) => void | Promise<void>;
    healthValue: string | null;
    onHealthValueChange: (value: string | null) => void | Promise<void>;
    benefitValue: string | null;
    onBenefitValueChange: (value: string | null) => void | Promise<void>;
    relatedProjectIds: string[];
    onRelatedProjectIdsChange: (value: string[]) => void | Promise<void>;
    relatedProjectOptions: Array<{ value: string; label: string }>;
    canManageRelatedProjects?: boolean;
    canEditProjectFields?: boolean;
    canEditCoreMembers?: boolean;
    editingDetailField: ProjectDetailEditKey | null;
    editingDetailEditorRef: React.RefObject<HTMLDivElement | null>;
    onStartFieldEdit: (key: ProjectDetailEditKey, fieldNames: Array<keyof ProjectDetailFormValues>) => void;
    onCancelFieldEdit: () => void;
    onRetryFieldSave?: () => void;
    onSaveField: (fieldNames: Array<keyof ProjectDetailFormValues>) => void;
    onOpenRequirementsTab: () => void;
    optionLabel: (options: Array<{ value: string; label: string }>, value?: string) => string;
}


export function ProjectDetailSidebar({
    saving = false,
    saveError = false,
    saveErrorField,
    onMilestoneChange,
    detailForm,
    projectForDisplay,
    spaceId,
    businessLineOptions,
    isBusinessesLoading,
    primaryBusinessLabel,
    collaborationBusinessLabels,
    statusMeta,
    statusOptions,
    projectTypeOptions,
    projectLevelOptions,
    healthOptions,
    benefitOptions,
    requirementsTotal,
    detailTags,
    onDetailTagsChange,
    healthValue,
    onHealthValueChange,
    benefitValue,
    onBenefitValueChange,
    relatedProjectIds,
    onRelatedProjectIdsChange,
    relatedProjectOptions,
    canManageRelatedProjects = false,
    canEditProjectFields = false,
    canEditCoreMembers = false,
    editingDetailField,
    editingDetailEditorRef,
    onStartFieldEdit,
    onCancelFieldEdit,
    onSaveField,
    onRetryFieldSave,
    onOpenRequirementsTab,
    optionLabel,
}: ProjectDetailSidebarProps) {
    const [tagDraftSaveState, setTagDraftSaveState] = useState({ saving: false, error: false });
    const coreMemberSave = usePendingSave();
    const [relatedProjectsDraftSaveState, setRelatedProjectsDraftSaveState] = useState({ saving: false, error: false });
    const reportTagDraftSaveState = useCallback((state: { saving: boolean; error: boolean }) => {
        setTagDraftSaveState((previous) => (
            previous.saving === state.saving && previous.error === state.error ? previous : state
        ));
    }, []);
    const reportRelatedProjectsDraftSaveState = useCallback((state: { saving: boolean; error: boolean }) => {
        setRelatedProjectsDraftSaveState((previous) => (
            previous.saving === state.saving && previous.error === state.error ? previous : state
        ));
    }, []);
    const [milestoneSaving, setMilestoneSaving] = useState(false);
    const propertySaving = saving || milestoneSaving
        || tagDraftSaveState.saving
        || relatedProjectsDraftSaveState.saving;
    const tagPickerDisabled = propertySaving && !tagDraftSaveState.saving;

    const displayBenefitValue = benefitValue ?? resolveProjectBenefitValue(projectForDisplay?.benefitAchievement, benefitOptions);
    const benefitPlaceholder = displayBenefitValue != null
        ? projectBenefitLabel(displayBenefitValue, benefitOptions)
        : valueOrPending(projectForDisplay?.benefitAchievement, '请选择');

    const renderSidebarField = ({
        editKey,
        label,
        fieldNames,
        value,
        renderInteractiveValue,
        leading,
        muted,
        editor,
        multiline,
    }: {
        editKey: ProjectDetailEditKey;
        label: string;
        fieldNames: Array<keyof ProjectDetailFormValues>;
        value: ReactNode;
        renderInteractiveValue?: (onEdit: () => void, disabled: boolean, buttonRef: React.RefObject<HTMLButtonElement>) => ReactNode;
        leading?: ReactNode;
        muted?: boolean;
        editor: ReactNode;
        multiline?: boolean;
    }) => (
        <div>
        <ProjectDetailSidebarFieldRow
            label={label}
            value={value}
            renderInteractiveValue={renderInteractiveValue}
            leading={leading}
            muted={muted}
            multiline={multiline}
            readOnly={!canEditProjectFields}
            disabled={propertySaving}
            editing={editingDetailField === editKey}
            editorRef={editingDetailEditorRef}
            editor={editor}
            onStartEdit={() => onStartFieldEdit(editKey, fieldNames)}
            onCancelEdit={onCancelFieldEdit}
        />
        {saveError && saveErrorField && fieldNames.includes(saveErrorField) && onRetryFieldSave && canEditProjectFields && <PropertySelectionFeedback saving={saving} error="保存失败，修改已保留" onRetry={onRetryFieldSave} />}
        </div>
    );

    return (
        <Form<ProjectDetailFormValues>
            form={detailForm}
            layout="vertical"
            aria-busy={propertySaving}
            className="project-detail-properties relative m-0 flex w-full min-w-0 flex-col gap-6 border-0 p-0 [&_.project-tag-editor]:min-h-[28px] [&_.project-tag-editor]:py-0.5 [&_.project-tag-editor>div>button]:size-6 [&_.ant-form-item]:!mb-0"
        >
            <ProjectSidebarPropertySaveStatus
                saving={propertySaving}
                error={false}
            />

            <ProjectSidebarGroup title="属性">
                {renderSidebarField({
                    editKey: 'status',
                    label: '状态',
                    fieldNames: ['status'],
                    leading: <ProjectStatusIcon status={projectForDisplay.status ?? ''} />,
                    muted: !projectForDisplay.status,
                    value: statusMeta.label,
                    editor: (
                        <Form.Item name="status" className={PROJECT_SIDEBAR_FORM_ITEM_CLASS}>
                            <ProjectSidebarFormSelect
                                leading={<ProjectStatusIcon status={projectForDisplay.status ?? ''} />}
                                displayLabel={statusMeta.label}
                                muted={!projectForDisplay.status}
                                options={statusOptions}
                                renderOption={({ option, checked }) => {
                                    const optionValue = typeof option === 'string' ? option : option.value;
                                    const optionLabelText = typeof option === 'string' ? option : option.label ?? option.value;
                                    return (
                                        <PropertySelectOption checked={checked}><span className="flex min-w-0 items-center gap-2">
                                            <ProjectStatusIcon status={optionValue} />
                                            <CascaderOptionLabel text={optionLabelText}>{optionLabelText}</CascaderOptionLabel>
                                        </span></PropertySelectOption>
                                    );
                                }}
                                onDropdownClose={() => void onSaveField(['status'])}
                            />
                        </Form.Item>
                    ),
                })}
                {renderSidebarField({
                    editKey: 'projectType',
                    label: '类型',
                    fieldNames: ['projectType'],
                    leading: <ProjectTypeIcon />,
                    muted: !projectForDisplay.projectType,
                    value: optionLabel(projectTypeOptions, projectForDisplay.projectType),
                    editor: (
                        <Form.Item name="projectType" className={PROJECT_SIDEBAR_FORM_ITEM_CLASS}>
                            <ProjectSidebarFormSelect
                                leading={<ProjectTypeIcon />}
                                displayLabel="选择类型"
                                muted={!projectForDisplay.projectType}
                                options={projectTypeOptions}
                                popoverWidth={PROJECT_SIDEBAR_TYPE_SELECT_POPOVER_WIDTH}
                                onDropdownClose={() => void onSaveField(['projectType'])}
                            />
                        </Form.Item>
                    ),
                })}
                {renderSidebarField({
                    editKey: 'projectLevel',
                    label: '等级',
                    fieldNames: ['projectLevel'],
                    leading: <ProjectPriorityIcon />,
                    muted: !projectForDisplay.projectLevel,
                    value: optionLabel(projectLevelOptions, projectForDisplay.projectLevel),
                    editor: (
                        <Form.Item name="projectLevel" className={PROJECT_SIDEBAR_FORM_ITEM_CLASS}>
                            <ProjectSidebarFormSelect
                                leading={<ProjectPriorityIcon />}
                                displayLabel="选择等级"
                                muted={!projectForDisplay.projectLevel}
                                options={projectLevelOptions}
                                onDropdownClose={() => void onSaveField(['projectLevel'])}
                            />
                        </Form.Item>
                    ),
                })}
                <ProjectSidebarReadonlyValueRow
                    label="需求数"
                    ariaLabel="查看关联需求"
                    leading={<ProjectRequirementIcon />}
                    onClick={onOpenRequirementsTab}
                >
                    <span className={sidebarFieldValueTextClass(false)}>{requirementsTotal} 个</span>
                </ProjectSidebarReadonlyValueRow>
                <ProjectSidebarLocalSelectField
                    ariaLabel="编辑健康度"
                    fieldLabel="健康度"
                    value={healthValue}
                    options={healthOptions}
                    placeholder="请选择"
                    icon={<ProjectHealthIcon value={healthValue} />}
                    renderOption={renderProjectHealthSelectOption}
                    readOnly={!canEditProjectFields || propertySaving}
                    onChange={onHealthValueChange}
                />
                <ProjectSidebarLocalSelectField
                    ariaLabel="编辑收益达成"
                    fieldLabel="收益达成"
                    value={displayBenefitValue}
                    options={benefitOptions}
                    placeholder={benefitPlaceholder}
                    icon={<ProjectBenefitIcon />}
                    readOnly={!canEditProjectFields || propertySaving}
                    onChange={onBenefitValueChange}
                />
                <ProjectSidebarFieldRow label="标签" multiline>
                    <ProjectTagEditor
                        commitOnClose
                        spaceId={spaceId ?? ''}
                        value={detailTags}
                        readOnly={!canEditProjectFields}
                        pickerDisabled={tagPickerDisabled}
                        onChange={onDetailTagsChange}
                        onDraftSaveStateChange={reportTagDraftSaveState}
                    />
                </ProjectSidebarFieldRow>
            </ProjectSidebarGroup>

            <ProjectSidebarGroup title="时间计划">
                {renderSidebarField({
                    editKey: 'approvalDate',
                    label: '立项时间',
                    fieldNames: ['approvalDate'],
                    leading: <ProjectScheduleIcon />,
                    muted: !projectForDisplay.approvalDate,
                    value: formatDate(projectForDisplay.approvalDate),
                    editor: (
                        <Form.Item name="approvalDate" className={PROJECT_SIDEBAR_DATE_FORM_ITEM_CLASS}>
                            <ProjectSidebarFormDatePicker
                                displayLabel={formatDate(projectForDisplay.approvalDate)}
                                muted={!projectForDisplay.approvalDate}
                                onCommit={() => void onSaveField(['approvalDate'])}
                                onCancel={onCancelFieldEdit}
                            />
                        </Form.Item>
                    ),
                })}
                <SidebarMultilineTextField label="里程碑" value={projectForDisplay.milestone ?? ''}
                    resetKey={projectForDisplay.id} readOnly={!canEditProjectFields} saving={propertySaving}
                    placeholder="填写里程碑" hint="点击外部保存；Esc 取消本次编辑" saveOnDismiss onSave={async value => {
                        setMilestoneSaving(true);
                        try { await onMilestoneChange(value); }
                        finally { setMilestoneSaving(false); }
                    }} />
            </ProjectSidebarGroup>

            <ProjectSidebarGroup title="归属关联">
                {renderSidebarField({
                    editKey: 'leadBusinessId',
                    label: '主导业务线',
                    fieldNames: ['leadBusinessId'],
                    leading: undefined,
                    muted: !projectForDisplay.leadBusinessId,
                    value: primaryBusinessLabel ? (
                        <CascaderOptionLabel text={primaryBusinessLabel}><PropertyTag variant="mono" tone="brand" className="requirement-business-tag">{primaryBusinessLabel.split(' / ').pop() || primaryBusinessLabel}</PropertyTag></CascaderOptionLabel>
                    ) : primaryBusinessLabel,
                    editor: (
                        <Form.Item name="leadBusinessId" className={PROJECT_SIDEBAR_FORM_ITEM_CLASS}>
                            <ProjectSidebarBusinessLineSelectEditor
                                leading={<ProjectBusinessLineIcon />}
                                options={businessLineOptions}
                                loading={isBusinessesLoading}
                                displayLabel={projectForDisplay?.leadBusinessId ? primaryBusinessLabel : '选择主导业务线'}
                                muted={!primaryBusinessLabel || primaryBusinessLabel === '请选择'}
                                testId="project-detail-v5-lead-business"
                                onDropdownClose={() => void onSaveField(['leadBusinessId'])}
                            />
                        </Form.Item>
                    ),
                })}
                {renderSidebarField({
                    editKey: 'collaborationBusinessIds',
                    label: '协作业务线',
                    fieldNames: ['collaborationBusinessIds'],
                    leading: undefined,
                    muted: collaborationBusinessLabels.length === 0,
                    value: <PropertyValueTags label="协作业务线" values={collaborationBusinessLabels} readOnly />,
                    renderInteractiveValue: (onEdit, disabled, buttonRef) => <PropertyValueTags label="协作业务线" values={collaborationBusinessLabels} onEdit={onEdit} editButtonRef={buttonRef} readOnly={disabled} />,
                    editor: (
                        <Form.Item name="collaborationBusinessIds" className={PROJECT_SIDEBAR_FORM_ITEM_CLASS}>
                            <ProjectSidebarCollaborationBusinessEditor
                                leading={<ProjectBusinessLineIcon />}
                                options={businessLineOptions}
                                loading={isBusinessesLoading}
                                displayLabel={collaborationBusinessLabels.join('、') || '选择协作业务线'}
                                muted={collaborationBusinessLabels.length === 0}
                                onBlur={() => void onSaveField(['collaborationBusinessIds'])}
                                onDropdownClose={() => void onSaveField(['collaborationBusinessIds'])}
                            />
                        </Form.Item>
                    ),
                })}
                <ProjectSidebarLocalMultiSelectField
                    ariaLabel="编辑关联项目"
                    fieldLabel="关联项目"

                    value={relatedProjectIds}
                    options={relatedProjectOptions}
                    placeholder="请选择"
                    searchable
                    searchPlaceholder="搜索项目"
                    withinPortal
                    popoverWidth={propertyMenuProps('project').popoverWidth}

                    readOnly={!canManageRelatedProjects || propertySaving}
                    onChange={onRelatedProjectIdsChange}
                    onDraftSaveStateChange={reportRelatedProjectsDraftSaveState}
                />
            </ProjectSidebarGroup>

            <ProjectSidebarGroup title="核心成员">
                <ProjectCoreMemberEditor
                    projectId={projectForDisplay.id}
                    detailMembers={projectForDisplay.members}
                    readOnly={!canEditCoreMembers}
                    onSave={coreMemberSave.track}
                />
            </ProjectSidebarGroup>

            {projectForDisplay.id ? (
                <CollabChatField beforeMutate={coreMemberSave.wait} objectId={projectForDisplay.id} objectType="project" />
            ) : null}
        </Form>
    );
}
