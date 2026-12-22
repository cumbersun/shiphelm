import { PropertyValueTags } from '@/components/properties/PropertyValueTags';
import { PropertyMembersPreview } from '@/ui/PropertyMembersPreview';
/**
 * @file src/views/project-space/project-manage/create/ProjectCreateDrawer.tsx
 * @module project-space/project-manage
 * @description 按 Figma 4488:416189 实现的新建项目双栏抽屉与前端交互。
 * @owner miquel-fe
 */
import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { Form } from 'antd';
import {
    Avatar as GateAvatar,
    Button as GateButton,
    Input as GateInput,
    Textarea as GateTextarea,
    showNotification,
    type InputProps as GateInputProps,
} from '@gate/gate-ui';
import { useDebounce } from 'ahooks';
import type { Dayjs } from 'dayjs';
import {
    getEditableBusinessTreeCascaderOptions,
    resolveBusinessLineOptionLabels,
    resolveBusinessLineOptionSelection,
    useBusinessTreeQuery,
} from '@/api/parentBusinessApi';
import { useProjectEnumsQuery } from '@/api/projectEnumApi';
import { useCreateProjectMutation, useProjectsQuery, useUsersQuery } from '@/api/requirementApi';
import { RichTextEditor } from '@/components/rich-text-editor';
import { MANAGEMENT_FORM_CLASS_NAME } from '@/components/advanced-entity/managementFormStyles';
import { FileUpload, RightDrawer, type FileUploadItem } from '@/ui';
import { pickAddedUserIds, useUserPickerOrder } from '@/ui/useUserPickerOrder';
import { REQUIREMENT_ATTACHMENT_SUPPORTED_DESCRIPTION } from '@/views/requirement-lifecycle/requirementAttachmentModel';
import { showErrorToast } from '@/utils/errorToast';
import { scrollToFirstFormError } from '@/utils/formScroll';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { isDesktopClient } from '@/components/WindowTopBar';
import { PropertyEmptyValue } from '@/ui/PropertyEmptyValue';
import { SidebarUserMultiSelect, SidebarUserOptionCheck, SidebarUserOptionRow, SidebarUserSelect } from '@/ui/SidebarUserSelect';
import {
    ProjectBusinessLineIcon,
    ProjectPriorityIcon,
    ProjectRelatedProjectIcon,
    ProjectScheduleIcon,
    ProjectTypeIcon,
} from '../../detail-sidebar/icons';
import { buildProjectCoreMemberRows, toSingleProjectPmoUserIds } from '../projectRoleCatalog';
import { ProjectTagEditor } from './ProjectTagEditor';
import {
    lookupProjectEnumLabel,
    toProjectEnumSelectOptions,
    toProjectLevelSelectOptions,
} from '../projectEnumModel';
import {
    buildProjectCreatePayload,
    canSubmitProjectCreate,
    formatProjectCreateApprovalDate,
    PROJECT_CREATE_DEFAULT_LEVEL,
    PROJECT_CREATE_DEFAULT_STATUS,
    PROJECT_CREATE_DEFAULT_TYPE,
    PROJECT_DESCRIPTION_TEMPLATE,
    type ProjectCreateFormValues,
} from './projectCreateModel';
import { ProjectStatusIcon } from './projectCreateOptions';
import { ProjectDetailSidebarFieldRow } from '../detail/sidebar/ProjectDetailSidebarFieldRow';
import {
    ProjectSidebarBusinessLineSelectEditor,
    ProjectSidebarCollaborationBusinessEditor,
    ProjectSidebarFormDatePicker,
    ProjectSidebarLocalMultiSelectField,
    ProjectSidebarLocalSelectField,
} from '../detail/sidebar/projectSidebarFields';
import {
    ProjectSidebarFieldRow,
    ProjectSidebarGroup,
    PROJECT_SIDEBAR_DATE_FORM_ITEM_CLASS,
    PROJECT_SIDEBAR_FIELD_LABEL_CLASS,
    PROJECT_SIDEBAR_FIELD_ROW_CLASS,
    PROJECT_SIDEBAR_FORM_ITEM_CLASS,
    PROJECT_SIDEBAR_TYPE_SELECT_POPOVER_WIDTH,
} from '../detail/sidebar/projectSidebarLayout';
import styles from '../../ProjectManagementPage.module.css';

type ProjectCoreMemberKey = keyof NonNullable<ProjectCreateFormValues['coreParticipants']>;
type ProjectCreateSidebarEditKey = 'approvalDate' | 'milestone' | 'leadBusinessId' | 'collaborationBusinessIds';

const PROJECT_NAME_LIMIT = 100;
const USERS_PAGE_SIZE = 20;
const PROJECT_CREATE_DROPDOWN_Z_INDEX = 1300;

function isNexusSyncError(error: unknown) {
    if (!error || typeof error !== 'object') return false;
    const candidate = error as { message?: unknown; apiCode?: unknown; apiData?: unknown };
    const values = [candidate.message, candidate.apiCode, JSON.stringify(candidate.apiData)];
    return values.some((value) => typeof value === 'string' && /nexus/i.test(value));
}

type ProjectMemberOption = {
    value: string;
    label: string;
    avatarUrl?: string;
};

type CountedInputProps = GateInputProps & { maxLength: number };

function CountedInput({ value, maxLength, ...props }: CountedInputProps) {
    const text = value == null ? '' : String(value);
    return (
        <GateInput
            {...props}
            value={value}
            maxLength={maxLength}
            rightSection={(
                <span className="pointer-events-none whitespace-nowrap text-[12px] leading-none text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                    {text.length} / {maxLength}
                </span>
            )}
        />
    );
}


const PROJECT_CREATE_SIDEBAR_POPUP_SELECTOR = [
    '.ant-select-dropdown',
    '.ant-picker-dropdown',
    '.ant-cascader-dropdown',
    '.ant-dropdown',
    '.ant-popover',
    '.ant-modal-root',
    '[role="listbox"]',
    '[data-cascader-panel]',
    '[data-testid$="-panel"]',
    '.mantine-Select-dropdown',
    '.mantine-Combobox-dropdown',
    '.mantine-Popover-dropdown',
    '[class*="gui_date"]',
    '[data-radix-popper-content-wrapper]',
    '[data-radix-portal]',
    '[data-floating-ui-portal]',
].join(', ');

export interface ProjectCreateDrawerProps {
    open: boolean;
    spaceId?: string;
    onClose: () => void;
    onCreated: () => void | Promise<void>;
}

function CoreMemberField({
    value,
    options,
    loading,
    multiple = true,
    ariaLabel,
    onSearch,
    onChange,
}: {
    value?: string[];
    options: ProjectMemberOption[];
    loading?: boolean;
    multiple?: boolean;
    ariaLabel: string;
    onSearch: (value: string) => void;
    onChange: (value: string[]) => void;
}) {
    const { orderOptions, rememberPicks } = useUserPickerOrder();
    const [searching, setSearching] = useState(false);
    const [dropdownOpened, setDropdownOpened] = useState(false);
    const selectedIds = multiple ? (value ?? []) : toSingleProjectPmoUserIds(value);
    const selectData = useMemo(
        () => orderOptions(options, { selectedIds, searching })
            .map(({ value: optionValue, label }) => ({ value: optionValue, label: label || optionValue })),
        [options, orderOptions, searching, selectedIds],
    );
    const selected = selectedIds.map((id) => options.find((option) => option.value === id)).filter(Boolean) as ProjectMemberOption[];
    const handleSearchChange = (keyword: string) => {
        setSearching(keyword.trim().length > 0);
        onSearch(keyword);
    };
    const handleDropdownClose = () => {
        setDropdownOpened(false);
        setSearching(false);
        onSearch('');
    };
    const renderOption = ({ option, checked }: { option: string | { value: string; label?: string }; checked?: boolean }) => {
        const optionValue = typeof option === 'string' ? option : option.value;
        const matched = options.find((item) => item.value === optionValue);
        const optionLabel = matched?.label ?? (typeof option === 'string' ? option : option.label) ?? optionValue;
        const isChecked = multiple ? checked : optionValue === selectedIds[0];
        return <SidebarUserOptionRow avatarUrl={matched?.avatarUrl} label={optionLabel} trailing={<SidebarUserOptionCheck checked={isChecked} />} />;
    };
    // Gate owns its search text internally; remount on open/close to reset it with the remote query.
    const selectorKey = dropdownOpened ? 'open' : 'closed';
    const targetComponent = () => (
        <PropertyMembersPreview users={selected.map(item => ({ userId: item.value, label: item.label, avatarUrl: item.avatarUrl }))} disabled={!multiple || Boolean(dropdownOpened)}>
        <button
            type="button"
            aria-label={ariaLabel}
            aria-expanded={Boolean(dropdownOpened)}
            className="flex h-6 w-full items-center justify-start rounded-full border-0 bg-transparent px-2 hover:bg-[var(--color-cmpt-button-soft,#f5f6f7)]"
            onClick={() => dropdownOpened ? handleDropdownClose() : setDropdownOpened(true)}
        >
            {selected.length ? (
                <span className="flex items-center -space-x-1.5">
                    {selected.slice(0, 3).map((item) => (
                        <GateAvatar key={item.value} size={20} src={item.avatarUrl} name={item.label} rounded autoContrast />
                    ))}
                    {selected.length > 3 ? <span className="pl-2 text-[12px]">+{selected.length - 3}</span> : null}
                </span>
            ) : (
                <span className="flex h-full items-center text-[var(--color-text-text-tertiary,#a0a3a7)]"><PropertyEmptyValue label={ariaLabel} /></span>
            )}
        </button>
        </PropertyMembersPreview>
    );
    return (
        <div className="w-full" onKeyDownCapture={(event) => {
            if (event.key !== 'Escape' || !dropdownOpened) return;
            // Only the active personnel menu owns this Escape; keep the form draft intact.
            event.preventDefault();
            event.stopPropagation();
            handleDropdownClose();
        }}>
            {!multiple ? <SidebarUserSelect
                key={selectorKey}
                className="w-full"
                size="xs"
                h={30}
                value={selectedIds[0] ?? null}
                data={selectData}
                withSearchBox
                triggerSearchBoxFocus
                searchPlaceholder="搜索成员"
                emptyLabel="暂无匹配成员"
                searchBoxLoading={loading}
                disableInternalSearch
                withinPortal
                dropdownOpened={dropdownOpened}
                onDropdownOpen={() => setDropdownOpened(true)}
                zIndex={PROJECT_CREATE_DROPDOWN_Z_INDEX}
                onSearchChange={handleSearchChange}
                onDropdownClose={handleDropdownClose}
                onChange={(next: string | null) => {
                    const userId = typeof next === 'string' ? next.trim() : '';
                    const nextIds = userId ? [userId] : [];
                    rememberPicks(pickAddedUserIds(selectedIds, nextIds), options);
                    onChange(nextIds);
                }}
                renderOption={renderOption}
                targetComponent={targetComponent}
            /> : <SidebarUserMultiSelect
                key={selectorKey}
                className="w-full"
                size="xs"
                h={30}
                value={selectedIds}
                data={selectData}
                withSearchBox
                triggerSearchBoxFocus
                searchPlaceholder="搜索成员"
                emptyLabel="暂无匹配成员"
                searchBoxLoading={loading}
                disableInternalSearch
                withinPortal
                dropdownOpened={dropdownOpened}
                onDropdownOpen={() => setDropdownOpened(true)}
                zIndex={PROJECT_CREATE_DROPDOWN_Z_INDEX}
                onSearchChange={handleSearchChange}
                onDropdownClose={handleDropdownClose}
                onChange={(next) => {
                    rememberPicks(pickAddedUserIds(selectedIds, next), options);
                    onChange(next);
                }}
                renderOption={renderOption}
                targetComponent={targetComponent}
            />}
        </div>
    );
}

export function ProjectCreateDrawer({ open, spaceId, onClose, onCreated }: ProjectCreateDrawerProps) {
    const [form] = Form.useForm<ProjectCreateFormValues>();
    const currentUser = useCurrentUserStore((state) => state.user);
    const createProject = useCreateProjectMutation();
    const [memberSearchInput, setMemberSearchInput] = useState('');
    const [tags, setTags] = useState<string[]>([]);
    const [attachments, setAttachments] = useState<FileUploadItem[]>([]);
    const [editingSidebarField, setEditingSidebarField] = useState<ProjectCreateSidebarEditKey | null>(null);
    const editingSidebarEditorRef = useRef<HTMLDivElement | null>(null);
    /** 侧栏可卸载字段用本地 state 回显，避免 DatePicker/Cascader/MultiSelect/文本域卸载时把 Form 值冲掉 */
    const [approvalDate, setApprovalDate] = useState<Dayjs | undefined>();
    const [milestone, setMilestone] = useState('');
    const [collaborationBusinessIds, setCollaborationBusinessIds] = useState<string[]>([]);
    const [relatedProjectIds, setRelatedProjectIds] = useState<string[]>([]);
    const submitInFlightRef = useRef(false);
    const loadedUsersRef = useRef(new Map<string, ProjectMemberOption>());
    const debouncedMemberSearch = useDebounce(memberSearchInput.trim(), { wait: 300 });
    const hasMemberKeyword = debouncedMemberSearch.length > 0;
    const coreMemberRows = useMemo(
        () => buildProjectCoreMemberRows().map((row) => ({ ...row, key: row.key as ProjectCoreMemberKey })),
        [],
    );
    const pagedUsers = useUsersQuery(
        { status: 'ACTIVE', spaceId, page: 1, pageSize: USERS_PAGE_SIZE },
        { enabled: open && !hasMemberKeyword },
    );
    const searchedUsers = useUsersQuery(
        { status: 'ACTIVE', spaceId, keyword: debouncedMemberSearch },
        { enabled: open && hasMemberKeyword },
    );
    const { data: projectEnums } = useProjectEnumsQuery({ enabled: open });
    const { data: businessesData, isLoading: isBusinessesLoading } = useBusinessTreeQuery(
        spaceId,
        { enabled: open && Boolean(spaceId) },
    );
    const relatedProjectsQuery = useProjectsQuery(
        { spaceId },
        { enabled: open && Boolean(spaceId) },
    );
    const createStatusOptions = useMemo(
        () => [{
            value: PROJECT_CREATE_DEFAULT_STATUS,
            label: lookupProjectEnumLabel(
                projectEnums?.status,
                PROJECT_CREATE_DEFAULT_STATUS,
                '待立项',
            ),
        }],
        [projectEnums?.status],
    );
    const projectTypeOptions = useMemo(
        () => toProjectEnumSelectOptions(projectEnums?.projectType),
        [projectEnums?.projectType],
    );
    const projectLevelOptions = useMemo(
        () => toProjectLevelSelectOptions(projectEnums?.projectLevel),
        [projectEnums?.projectLevel],
    );
    const businessLineOptions = useMemo(
        () => getEditableBusinessTreeCascaderOptions(businessesData?.list ?? []),
        [businessesData?.list],
    );
    const relatedProjectOptions = useMemo(
        () => (relatedProjectsQuery.data?.list ?? []).map((project) => ({
            value: project.id,
            label: project.name,
        })),
        [relatedProjectsQuery.data?.list],
    );
    const selectedCoreParticipants = Form.useWatch('coreParticipants', form);
    const name = Form.useWatch('name', form) ?? '';
    const projectType = Form.useWatch('projectType', form) ?? '';
    const projectLevel = Form.useWatch('projectLevel', form) ?? '';
    const leadBusinessId = Form.useWatch('leadBusinessId', form) ?? '';
    const primaryBusinessLabel = resolveBusinessLineOptionSelection(businessLineOptions, leadBusinessId)?.label
        ?? (leadBusinessId ? leadBusinessId : '请选择');
    const collaborationBusinessLabels = resolveBusinessLineOptionLabels(businessLineOptions, collaborationBusinessIds);

    const { orderOptions: orderUserPickerList } = useUserPickerOrder();
    const baseMemberOptions = useMemo(() => {
        const source = hasMemberKeyword ? searchedUsers.data?.list : pagedUsers.data?.list;
        const byValue = new Map<string, ProjectMemberOption>(
            (source ?? []).map((user) => [user.id, {
                value: user.id,
                label: user.username || user.userKey || user.id,
                avatarUrl: user.avatarUrl || undefined,
            }]),
        );
        if (currentUser?.userId && !byValue.has(currentUser.userId)) {
            byValue.set(currentUser.userId, {
                value: currentUser.userId,
                label: currentUser.username || currentUser.userId,
                avatarUrl: currentUser.avatarUrl,
            });
        }
        const next = orderUserPickerList([...byValue.values()], { searching: hasMemberKeyword });
        next.forEach((option) => loadedUsersRef.current.set(option.value, option));
        return next;
    }, [currentUser, hasMemberKeyword, orderUserPickerList, pagedUsers.data?.list, searchedUsers.data?.list]);

    const memberOptions = useMemo(() => {
        const byValue = new Map(baseMemberOptions.map((option) => [option.value, option]));
        Object.values(selectedCoreParticipants ?? {}).flat().forEach((userId) => {
            if (!userId || byValue.has(userId)) return;
            const cached = loadedUsersRef.current.get(userId);
            byValue.set(userId, cached ?? { value: userId, label: userId });
        });
        return [...byValue.values()];
    }, [baseMemberOptions, selectedCoreParticipants]);

    useEffect(() => {
        if (!open) return;
        form.setFieldsValue({
            name: '',
            description: PROJECT_DESCRIPTION_TEMPLATE,
            status: PROJECT_CREATE_DEFAULT_STATUS,
            projectType: PROJECT_CREATE_DEFAULT_TYPE,
            projectLevel: PROJECT_CREATE_DEFAULT_LEVEL,
            approvalDate: undefined,
            milestone: undefined,
            leadBusinessId: undefined,
            collaborationBusinessIds: [],
            relatedProjectIds: [],
            coreParticipants: currentUser?.userId ? { PMO: [currentUser.userId] } : {},
        });
        setApprovalDate(undefined);
        setMilestone('');
        setCollaborationBusinessIds([]);
        setRelatedProjectIds([]);
        setMemberSearchInput('');
        setTags([]);
        setAttachments([]);
        setEditingSidebarField(null);
    }, [currentUser?.userId, form, open]);

    useEffect(() => {
        if (!editingSidebarField) return;

        // 与详情侧栏一致：进入编辑后自动聚焦，否则文本域无法直接输入
        const focusTimer = window.setTimeout(() => {
            const focusable = editingSidebarEditorRef.current?.querySelector<HTMLElement>(
                'input, textarea, [role="textbox"], .ant-select-selector, .ant-picker, [tabindex]:not([tabindex="-1"])',
            );
            focusable?.focus();
        }, 0);

        return () => window.clearTimeout(focusTimer);
    }, [editingSidebarField]);

    useEffect(() => {
        if (!editingSidebarField) return;

        const isInsidePopupLayer = (target: EventTarget | null) => (
            target instanceof Element && Boolean(target.closest(PROJECT_CREATE_SIDEBAR_POPUP_SELECTOR))
        );
        const isInsideEditor = (target: EventTarget | null) => (
            target instanceof Node && Boolean(editingSidebarEditorRef.current?.contains(target))
        );
        // 延后挂载外部关闭监听，避免「点击进入编辑」的同一次 click/mousedown 立刻退出。
        // 对 portal 内选项：命中弹层则不关，让 onChange 先写入本地 state。
        let removeListener: (() => void) | undefined;
        const attachTimer = window.setTimeout(() => {
            const handleMouseDown = (event: MouseEvent) => {
                if (isInsideEditor(event.target) || isInsidePopupLayer(event.target)) return;
                setEditingSidebarField(null);
            };
            document.addEventListener('mousedown', handleMouseDown, true);
            removeListener = () => document.removeEventListener('mousedown', handleMouseDown, true);
        }, 0);

        return () => {
            window.clearTimeout(attachTimer);
            removeListener?.();
        };
    }, [editingSidebarField]);

    const resetCreateForm = () => {
        form.resetFields();
        setApprovalDate(undefined);
        setMilestone('');
        setCollaborationBusinessIds([]);
        setRelatedProjectIds([]);
        setMemberSearchInput('');
        setTags([]);
        setAttachments([]);
        setEditingSidebarField(null);
    };

    const handleClose = (force = false) => {
        if (createProject.isPending && !force) return;
        resetCreateForm();
        onClose();
    };

    const handleSubmit = async (values: ProjectCreateFormValues) => {
        if (submitInFlightRef.current || createProject.isPending) return;
        if (!canSubmitProjectCreate(values)) {
            showNotification({ type: 'error', message: '请至少选择 1 位 PMO 核心成员' });
            return;
        }
        submitInFlightRef.current = true;
        try {
            await createProject.mutateAsync(buildProjectCreatePayload({
                ...values,
                approvalDate,
                milestone,
                collaborationBusinessIds,
                relatedProjectIds,
                tags,
                attachments: attachments.map((item) => ({ id: item.id })),
            }, spaceId));
            showNotification({ type: 'success', message: '项目创建成功' });
            handleClose(true);
            await onCreated();
        } catch (error: unknown) {
            if (isNexusSyncError(error)) handleClose(true);
            showErrorToast(error, '项目创建失败，请重试');
        } finally {
            submitInFlightRef.current = false;
        }
    };

    const renderSidebarField = ({
        editKey,
        label,
        value,
        renderInteractiveValue,
        leading,
        muted,
        editor,
        multiline,
    }: {
        editKey: ProjectCreateSidebarEditKey;
        label: string;
        value: ReactNode;
        renderInteractiveValue?: (onEdit: () => void, disabled: boolean, buttonRef: React.RefObject<HTMLButtonElement>) => ReactNode;
        leading?: ReactNode;
        muted?: boolean;
        editor: ReactNode;
        multiline?: boolean;
    }) => (
        <ProjectDetailSidebarFieldRow
            label={label}
            value={value}
            renderInteractiveValue={renderInteractiveValue}
            leading={leading}
            muted={muted}
            multiline={multiline}
            editing={editingSidebarField === editKey}
            editorRef={editingSidebarEditorRef}
            editor={editor}
            onStartEdit={() => setEditingSidebarField(editKey)}
            onCancelEdit={() => setEditingSidebarField(null)}
        />
    );

    return (
        <RightDrawer
            open={open}
            onOpenChange={(nextOpen) => { if (!nextOpen) handleClose(); }}
            width="min(1248px, calc(100vw - 48px))"
            dataNodeId="4488:416189"
            zIndex={110}
        >
            <Form
                form={form}
                layout="vertical"
                className={`${styles.createContent} flex h-full min-h-0 flex-col bg-[var(--color-bg-primary,var(--app-surface))]`}
                data-desktop={isDesktopClient()}
                aria-labelledby="project-create-title"
                onFinish={handleSubmit}
                onFinishFailed={(errorInfo) => scrollToFirstFormError(form, errorInfo)}
            >
                <header className={`${styles.createHeader} flex h-[48px] w-full shrink-0 items-center gap-4 border-0 border-b border-solid border-[var(--color-line-border-subtle,#f2f3f4)] px-8`}>
                    <h2 id="project-create-title" className={`${styles.createTitle} m-0 min-w-0 flex-1 text-[16px] font-medium leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]`}>
                        新建项目
                    </h2>
                    <button
                        type="button"
                        aria-label="关闭新建项目"
                        disabled={createProject.isPending}
                        onClick={() => handleClose()}
                        className="ml-auto flex h-9 w-9 shrink-0 cursor-pointer items-center justify-center rounded-full border-0 bg-transparent p-0 text-[var(--color-icon-icon-secondary,#85888e)] transition-colors hover:text-[var(--color-text-text-primary,#070808)]"
                    >
                        <svg width="16" height="16" viewBox="0 0 20 20" fill="none" aria-hidden focusable="false">
                            <path d="M10.0058 8.94238L15.6593 3.2889L16.7205 4.3501L11.067 10.0036L16.7205 15.6571L15.6593 16.7183L10.0058 11.0648L4.3466 16.724L3.2854 15.6636L8.94458 10.0036L3.2854 4.3444L4.3466 3.2832L10.0058 8.94238Z" fill="currentColor" />
                        </svg>
                    </button>
                </header>

                <div className="min-h-0 flex-1 overflow-hidden bg-[var(--color-bg-primary,var(--app-surface))] px-6">
                    <div className="flex h-full min-h-0">
                        <section className="flex h-full min-h-0 min-w-0 flex-1 flex-col overflow-hidden pt-6">
                            <div className={`min-h-0 flex-1 overflow-y-auto overflow-x-hidden pr-6 ${MANAGEMENT_FORM_CLASS_NAME}`}>
                                <Form.Item
                                    name="name"
                                    label="项目名称"
                                    className="!mb-6"
                                    rules={[
                                        { required: true, message: '请输入项目名称' },
                                        { max: PROJECT_NAME_LIMIT, message: `项目名称不能超过 ${PROJECT_NAME_LIMIT} 字符` },
                                    ]}
                                >
                                    <CountedInput maxLength={PROJECT_NAME_LIMIT} placeholder="请输入项目名称" />
                                </Form.Item>
                                <Form.Item
                                    name="description"
                                    label={(
                                        <span>
                                            项目描述
                                            <span className="ml-2 font-normal text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                                                请填写项目的背景和目标
                                            </span>
                                        </span>
                                    )}
                                    className="!mb-4"
                                >
                                    <RichTextEditor minHeight={320} placeholder="请输入项目描述" />
                                </Form.Item>
                                <div className="px-3">
                                    <FileUpload
                                        compact
                                        className="flex min-h-5 flex-col gap-2"
                                        value={attachments}
                                        onChange={setAttachments}
                                        disabled={createProject.isPending}
                                        tooltip={`上传附件（${REQUIREMENT_ATTACHMENT_SUPPORTED_DESCRIPTION}）`}
                                    />
                                </div>
                            </div>
                            <footer className={`${styles.createFooter} flex w-full shrink-0 items-center justify-end gap-3 bg-[var(--color-bg-primary,var(--app-surface))] pb-8 pr-6 pt-4`}>
                                <GateButton type="secondary" size="md" h={40} disabled={createProject.isPending} onClick={() => handleClose()}>
                                    取消
                                </GateButton>
                                <GateButton
                                    type="primary"
                                    size="md"
                                    h={40}
                                    htmlType="submit"
                                    loading={createProject.isPending}
                                    disabled={!canSubmitProjectCreate({
                                        name,
                                        projectType,
                                        projectLevel,
                                        coreParticipants: selectedCoreParticipants,
                                    })}
                                >
                                    创建
                                </GateButton>
                            </footer>
                        </section>

                        <aside data-property-sidebar className="box-border h-full min-h-0 w-[284px] shrink-0 overflow-x-hidden overflow-y-auto border-0 border-l [border-left-style:solid] [border-left-color:var(--color-line-border-subtle,var(--app-border))] p-4 [scrollbar-gutter:stable] [&_.ant-form-item-control-input]:!min-h-[28px]">
                            <div className="flex flex-col items-start gap-6">
                                <ProjectSidebarGroup title="属性" variant="create">
                                    <Form.Item name="status" hidden>
                                        <input type="hidden" />
                                    </Form.Item>
                                    <ProjectSidebarLocalSelectField
                                        readOnly
                                        ariaLabel="项目状态"
                                        fieldLabel="状态"
                                        icon={<ProjectStatusIcon status={PROJECT_CREATE_DEFAULT_STATUS} />}
                                        value={PROJECT_CREATE_DEFAULT_STATUS}
                                        options={createStatusOptions}
                                        placeholder="待立项"
                                    />
                                    <Form.Item name="projectType" className="!mb-0">
                                        <ProjectSidebarLocalSelectField
                                            ariaLabel="选择类型"
                                            fieldLabel="类型"
                                            icon={<ProjectTypeIcon />}
                                            value={projectType}
                                            options={projectTypeOptions}
                                            placeholder="选择类型"
                                            popoverWidth={PROJECT_SIDEBAR_TYPE_SELECT_POPOVER_WIDTH}
                                            onChange={(value) => form.setFieldValue('projectType', value)}
                                        />
                                    </Form.Item>
                                    <Form.Item name="projectLevel" className="!mb-0">
                                        <ProjectSidebarLocalSelectField
                                            ariaLabel="选择等级"
                                            fieldLabel="等级"
                                            icon={<ProjectPriorityIcon />}
                                            value={projectLevel}
                                            options={projectLevelOptions}
                                            placeholder="选择等级"
                                            onChange={(value) => form.setFieldValue('projectLevel', value)}
                                        />
                                    </Form.Item>
                                    <ProjectSidebarFieldRow label="标签" multiline>
                                        <ProjectTagEditor spaceId={spaceId ?? ''} value={tags} onChange={setTags} flush />
                                    </ProjectSidebarFieldRow>
                                </ProjectSidebarGroup>

                                <ProjectSidebarGroup title="时间计划" variant="create">
                                    {renderSidebarField({
                                        editKey: 'approvalDate',
                                        label: '立项时间',
                                        leading: <ProjectScheduleIcon />,
                                        muted: formatProjectCreateApprovalDate(approvalDate) === '待填',
                                        value: formatProjectCreateApprovalDate(approvalDate),
                                        editor: (
                                            <div className={PROJECT_SIDEBAR_DATE_FORM_ITEM_CLASS}>
                                                <ProjectSidebarFormDatePicker
                                                    value={approvalDate}
                                                    displayLabel={formatProjectCreateApprovalDate(approvalDate)}
                                                    muted={formatProjectCreateApprovalDate(approvalDate) === '待填'}
                                                    onCancel={() => setEditingSidebarField(null)}
                                                    onChange={(next) => {
                                                        if (!next) return;
                                                        setApprovalDate(next);
                                                        form.setFieldValue('approvalDate', next);
                                                        setEditingSidebarField(null);
                                                    }}
                                                />
                                            </div>
                                        ),
                                    })}
                                    {renderSidebarField({
                                        editKey: 'milestone',
                                        label: '里程碑',
                                        multiline: true,
                                        muted: !milestone.trim(),
                                        value: milestone.trim() || '待填写',
                                        editor: (
                                            <div className={PROJECT_SIDEBAR_FORM_ITEM_CLASS}>
                                                <GateTextarea
                                                    aria-label="编辑里程碑"
                                                    value={milestone}
                                                    autosize
                                                    minRows={1}
                                                    resize="none"
                                                    placeholder="请输入里程碑"
                                                    classNames={{
                                                        container: 'w-full [--gui-textarea-bg:transparent] [--gui-textarea-hover-bg:transparent] [--gui-textarea-active-bg:transparent] [--gui-textarea-border-w:0px] [--gui-textarea-border-c:transparent] [--gui-textarea-hover-border-c:transparent] [--gui-textarea-active-border-c:transparent] [--gui-textarea-px:8px]',
                                                        wrapper: 'w-full',
                                                        input: '!min-h-[24px] !border-0 !bg-transparent !px-0 !py-0 !text-[12px] !leading-6 !shadow-none focus:!border-0 focus:!shadow-none',
                                                    }}
                                                    styles={{ input: { minHeight: 24, padding: 0, lineHeight: '24px' } }}
                                                    onChange={(event) => {
                                                        const next = event.currentTarget.value;
                                                        setMilestone(next);
                                                        form.setFieldValue('milestone', next);
                                                    }}
                                                    onBlur={() => setEditingSidebarField(null)}
                                                />
                                            </div>
                                        ),
                                    })}
                                </ProjectSidebarGroup>

                                <ProjectSidebarGroup title="归属关联" variant="create">
                                    <Form.Item name="leadBusinessId" hidden>
                                        <input type="hidden" />
                                    </Form.Item>
                                    {renderSidebarField({
                                        editKey: 'leadBusinessId',
                                        label: '主导业务线',
                                        leading: <ProjectBusinessLineIcon />,
                                        muted: !leadBusinessId || primaryBusinessLabel === '请选择',
                                        value: primaryBusinessLabel && primaryBusinessLabel !== '请选择' ? (
                                            <span className="block min-w-0 truncate" title={primaryBusinessLabel}>
                                                {primaryBusinessLabel.split(' / ').pop() || primaryBusinessLabel}
                                            </span>
                                        ) : primaryBusinessLabel,
                                        editor: (
                                            <div className={PROJECT_SIDEBAR_FORM_ITEM_CLASS}>
                                                <ProjectSidebarBusinessLineSelectEditor
                                                    value={leadBusinessId || undefined}
                                                    leading={<ProjectBusinessLineIcon />}
                                                    options={businessLineOptions}
                                                    loading={isBusinessesLoading}
                                                    displayLabel={leadBusinessId ? primaryBusinessLabel : '选择主导业务线'}
                                                    muted={!leadBusinessId || primaryBusinessLabel === '请选择'}
                                                    testId="project-create-lead-business"
                                                    onChange={(next) => form.setFieldValue('leadBusinessId', next)}
                                                    onDropdownClose={() => setEditingSidebarField(null)}
                                                />
                                            </div>
                                        ),
                                    })}
                                    {renderSidebarField({
                                        editKey: 'collaborationBusinessIds',
                                        label: '协作业务线',
                                        leading: <ProjectBusinessLineIcon />,
                                        muted: collaborationBusinessLabels.length === 0,
                                        value: <PropertyValueTags label="协作业务线" values={collaborationBusinessLabels} readOnly />,
                    renderInteractiveValue: (onEdit, disabled, buttonRef) => <PropertyValueTags label="协作业务线" values={collaborationBusinessLabels} onEdit={onEdit} editButtonRef={buttonRef} readOnly={disabled} />,
                                        editor: (
                                            <div className={PROJECT_SIDEBAR_FORM_ITEM_CLASS}>
                                                <ProjectSidebarCollaborationBusinessEditor
                                                    value={collaborationBusinessIds}
                                                    leading={<ProjectBusinessLineIcon />}
                                                    options={businessLineOptions}
                                                    loading={isBusinessesLoading}
                                                    displayLabel={collaborationBusinessLabels.join('、') || '选择协作业务线'}
                                                    muted={collaborationBusinessLabels.length === 0}
                                                    onChange={(next) => {
                                                        if (next == null) return;
                                                        setCollaborationBusinessIds(next);
                                                        form.setFieldValue('collaborationBusinessIds', next);
                                                    }}
                                                />
                                            </div>
                                        ),
                                    })}
                                    <ProjectSidebarLocalMultiSelectField
                                        ariaLabel="编辑关联项目"
                                        fieldLabel="关联项目"
                                        icon={<ProjectRelatedProjectIcon />}
                                        value={relatedProjectIds}
                                        options={relatedProjectOptions}
                                        placeholder="请选择"
                                        searchable
                                        searchPlaceholder="搜索项目"
                                        withinPortal
                                        popoverWidth={284}
                                        optionClassName="!whitespace-nowrap !overflow-hidden !text-ellipsis"
                                        onChange={(nextIds) => {
                                            setRelatedProjectIds(nextIds);
                                            form.setFieldValue('relatedProjectIds', nextIds);
                                        }}
                                    />
                                </ProjectSidebarGroup>

                                <ProjectSidebarGroup title="核心成员" variant="create">
                                    {coreMemberRows.map((row) => (
                                        <div key={row.key} className={PROJECT_SIDEBAR_FIELD_ROW_CLASS}>
                                            <span className={PROJECT_SIDEBAR_FIELD_LABEL_CLASS}>
                                                {row.label}
                                            </span>
                                            <Form.Item name={['coreParticipants', row.key]} className="!mb-0 min-w-0">
                                                <CoreMemberField
                                                    multiple={row.key !== 'PMO'}
                                                    ariaLabel={row.key === 'PMO' ? '选择 PMO' : `选择${row.label}`}
                                                    value={selectedCoreParticipants?.[row.key]}
                                                    options={memberOptions}
                                                    loading={hasMemberKeyword ? searchedUsers.isFetching : pagedUsers.isLoading}
                                                    onSearch={setMemberSearchInput}
                                                    onChange={(value) => form.setFieldValue(['coreParticipants', row.key], value)}
                                                />
                                            </Form.Item>
                                        </div>
                                    ))}
                                </ProjectSidebarGroup>
                            </div>
                        </aside>
                    </div>
                </div>
            </Form>
        </RightDrawer>
    );
}
