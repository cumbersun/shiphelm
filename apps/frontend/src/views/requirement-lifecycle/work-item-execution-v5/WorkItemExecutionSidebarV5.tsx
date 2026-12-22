import { ExecutionSurface } from '@/lib/analytics/executionUsage';
import { useUsageExposure } from '@/lib/analytics/usage';
import { buildWorkItemSchedulePatchPayload } from '../taskManagementDraft';
import { parseWorkItemScheduleDate as parseScheduleDate } from '../workItemScheduleDate';
import { useContext, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { useDebounce } from 'ahooks';
import dayjs, { type Dayjs } from 'dayjs';
import { Avatar as GateAvatar, Textarea as GateTextarea, showNotification } from '@gate/gate-ui';
import { SidebarUserOptionRow, SidebarUserSelect } from '@/ui';
import { useUserPickerOrder } from '@/ui/useUserPickerOrder';
import { CascaderOptionLabel } from '@/ui/CascaderOptionViews';
import { PropertyCalendarIcon } from '@/ui/PropertyIcons';
import { PropertyEmptyValue } from '@/ui/PropertyEmptyValue';
import { PropertySelect } from '@/ui/PropertySelect';
import { PropertySelectOption } from '@/ui/PropertySelectOption';
import { propertyPersonName } from '@/ui/propertyPresentation';
import { usePropertyEditFocus } from '@/ui/usePropertyEditFocus';
import { usePatchWorkItemMutation } from '@/api/workItemsApi';
import { useUsersQuery } from '@/api/requirementApi';
import type { Priority, Requirement, WorkItem, WorkItemStatus } from '@/types/requirementWorkflow';
import { showErrorToast } from '@/utils/errorToast';
import { PRIORITY_MAP } from '../constants';
import { isReviewWorkItem } from '../requirementReviewFlow';
import { AssigneeScheduleRangePicker } from '../TaskManagementPanelV5';
import { RequirementConfirmDialogV5 } from '../RequirementConfirmDialogV5';
import { SidebarGroup } from '../RequirementDetailSidebarV5';
import { RequirementPriorityValue } from '../RequirementFieldValue';
import {
    SIDEBAR_FIELD_LEADING_CLASS,
    SIDEBAR_SELECT_SEARCH_DROPDOWN_CLASS,
    SIDEBAR_SELECT_TRANSPARENT_INPUT_CLASS,
    SidebarFieldEditor,
    SidebarFieldSelectSlot,
    SidebarFieldTrigger,
    sidebarFieldValueTextClass,
} from '../requirementDetailSidebarRowLayout';
import { WorkItemStatusIcon, WORK_ITEM_STATUS_LABELS, WORK_ITEM_STATUS_OPTIONS } from './workItemStatusPresentation';
import { EmptyState } from '@/ui/EmptyState';
import { OverflowTooltipText } from '@/ui/OverflowTooltipText';
import { TaskRemindButton } from '../TaskRemindButton';
import { useTaskUrges } from '@/api/taskUrgeApi';

// 与需求详情属性栏同一套下拉宽度与方向
const SIDEBAR_USER_SELECT_DROPDOWN_PROPS = {
    popoverWidth: 240,
    dropdownPosition: 'bottom-start' as const,
};

// 排期编辑沿用任务排期选择器，只把它压进属性行的 24px 编辑底板
const SIDEBAR_SCHEDULE_EDITOR_CLASS = 'min-w-0 flex-1 [&_.ant-picker]:!h-6 [&_.ant-picker]:!w-full [&_.ant-picker]:!bg-transparent [&_.ant-picker]:!px-0';

function DocumentIcon() {
    return (
        <svg width="16" height="16" viewBox="0 0 20 20" fill="none" xmlns="http://www.w3.org/2000/svg" aria-hidden>
            <path
                d="M12.0168 2.17008C12.1838 2.18623 12.3414 2.25805 12.4635 2.37516L14.4077 4.23877L16.3527 6.10319C16.5001 6.24462 16.5838 6.44007 16.5838 6.64437V17.083C16.5838 17.4972 16.2477 17.8333 15.8335 17.8333H4.16683C3.75262 17.8333 3.4165 17.4972 3.4165 17.083V2.91634C3.4165 2.50213 3.75262 2.16602 4.16683 2.16602H11.9443L12.0168 2.17008ZM4.91715 16.3327H15.0832V6.96338L13.3701 5.32194L11.644 3.66667H4.91715V16.3327ZM11.3047 12.0789H6.66683V10.5783H11.3047V12.0789ZM13.1593 8.81803H6.66683V7.31738H13.1593V8.81803Z"
                fill="currentColor"
            />
        </svg>
    );
}

function formatScheduleRange(workItem: WorkItem): string {
    const start = parseScheduleDate(workItem.plannedStartAt);
    const end = parseScheduleDate(workItem.plannedEndAt);
    if (start && end) return `${start.format('MM/DD')}-${end.format('MM/DD')}`;
    if (start) return start.format('MM/DD');
    if (end) return end.format('MM/DD');
    return '';
}

function userInitial(name: string): string {
    const trimmed = name.trim();
    return (trimmed[0] ?? '?').toUpperCase();
}

/** 只读原因挂在外层：属性行只读时按钮是 disabled，自身收不到悬停 */
function ReadOnlyHint({ reason, children }: { reason?: string; children: ReactNode }) {
    return reason ? <span className="block w-full" title={reason}>{children}</span> : <>{children}</>;
}

function StatusEditableField({
    status,
    readOnly,
    readOnlyReason,
    saving,
    onChange,
}: {
    status: WorkItemStatus | string;
    readOnly?: boolean;
    readOnlyReason?: string;
    saving?: boolean;
    onChange?: (status: WorkItemStatus) => void;
}) {
    const [editing, setEditing] = useState(false);
    const triggerRef = usePropertyEditFocus(editing);
    const statusLabel = WORK_ITEM_STATUS_LABELS[status] || status || (readOnly ? '未设置状态' : '选择状态');
    const selectValue = WORK_ITEM_STATUS_OPTIONS.some((item) => item.value === status)
        ? status
        : undefined;
    const statusLeading = (
        <span className={SIDEBAR_FIELD_LEADING_CLASS}>
            <WorkItemStatusIcon status={status} />
        </span>
    );

    useEffect(() => {
        if (readOnly) setEditing(false);
    }, [readOnly]);

    if (editing && !readOnly) {
        return (
            <SidebarFieldEditor onCancel={() => setEditing(false)} label="状态">
                <SidebarFieldSelectSlot leading={statusLeading} label={statusLabel}>
                    <PropertySelect
                        menuKind="enum"
                        h={24}
                        value={selectValue}
                        data={WORK_ITEM_STATUS_OPTIONS}
                        defaultDropdownOpened
                        disabled={saving}
                        className="h-full w-full"
                        classNames={{
                            input: SIDEBAR_SELECT_TRANSPARENT_INPUT_CLASS,
                            section: '!hidden',
                        }}
                        renderOption={({ option, checked }) => {
                            const value = typeof option === 'string' ? option : option.value;
                            const label = typeof option === 'string' ? option : option.label ?? option.value;
                            return (
                                <PropertySelectOption checked={checked}>
                                    <span className="flex min-w-0 items-center gap-1">
                                        <span className={SIDEBAR_FIELD_LEADING_CLASS}><WorkItemStatusIcon status={value} /></span>
                                        <OverflowTooltipText className="min-w-0 truncate">{label}</OverflowTooltipText>
                                    </span>
                                </PropertySelectOption>
                            );
                        }}
                        onChange={(value: string | null) => {
                            if (value && value !== status) {
                                onChange?.(value as WorkItemStatus);
                            }
                            setEditing(false);
                        }}
                        onDropdownClose={() => setEditing(false)}
                    />
                </SidebarFieldSelectSlot>
            </SidebarFieldEditor>
        );
    }

    return (
        <ReadOnlyHint reason={readOnly ? (readOnlyReason || '当前状态不可修改') : undefined}>
            <SidebarFieldTrigger
                buttonRef={triggerRef}
                label="状态"
                aria-label="编辑状态"
                readOnly={readOnly || saving}
                onClick={() => setEditing(true)}
            >
                {statusLeading}
                <span className={sidebarFieldValueTextClass(!WORK_ITEM_STATUS_LABELS[status])}>{statusLabel}</span>
            </SidebarFieldTrigger>
        </ReadOnlyHint>
    );
}

function PriorityField({
    priority,
    label,
    fieldName,
}: {
    priority?: Priority;
    label: string;
    /** 字段名（T39：区分「工作项优先级」与「需求优先级」），作为属性行标题 */
    fieldName?: string;
}) {
    const title = fieldName || '优先级';
    return (
        <SidebarFieldTrigger label={title} readOnly>
            {priority
                ? <RequirementPriorityValue priority={priority} label={label} />
                : <PropertyEmptyValue field={title} readOnly />}
        </SidebarFieldTrigger>
    );
}

function AssigneeEditableField({
    workItem,
    readOnly,
    readOnlyReason,
    saving,
    onChange,
}: {
    workItem: WorkItem;
    readOnly?: boolean;
    readOnlyReason?: string;
    saving?: boolean;
    onChange: (assigneeUserId: string) => void;
}) {
    const [editing, setEditing] = useState(false);
    const triggerRef = usePropertyEditFocus(editing);
    const [searchKeyword, setSearchKeyword] = useState('');
    const debouncedKeyword = useDebounce(searchKeyword, { wait: 300 });
    const rawAssigneeName = workItem.assigneeName?.trim() || '';
    const assigneeName = rawAssigneeName || '未分配';
    const assigneeAvatarUrl = workItem.assigneeAvatarUrl?.trim() || '';
    const { orderOptions, rememberPicks } = useUserPickerOrder();
    const { data: usersData, isLoading } = useUsersQuery(
        { status: 'ACTIVE', keyword: debouncedKeyword || undefined, page: 1, pageSize: 20 },
        { enabled: editing },
    );
    const userOptions = useMemo(() => {
        const list = usersData?.list ?? [];
        const options = list.map((user) => ({
            value: user.id,
            label: user.username || user.userKey || user.id,
            avatarUrl: user.avatarUrl || undefined,
        }));
        if (workItem.assigneeUserId && !options.some((option) => option.value === workItem.assigneeUserId)) {
            options.unshift({
                value: workItem.assigneeUserId,
                label: assigneeName,
                avatarUrl: assigneeAvatarUrl || undefined,
            });
        }
        return orderOptions(options, {
            selectedIds: workItem.assigneeUserId ? [workItem.assigneeUserId] : [],
            searching: Boolean(debouncedKeyword),
        });
    }, [assigneeAvatarUrl, assigneeName, debouncedKeyword, orderOptions, usersData?.list, workItem.assigneeUserId]);
    const assigneeAvatar = (
        <GateAvatar size={16} src={assigneeAvatarUrl || null} name={assigneeName} rounded autoContrast className="shrink-0">
            {!assigneeAvatarUrl ? userInitial(assigneeName) : null}
        </GateAvatar>
    );

    useEffect(() => {
        if (readOnly) {
            setEditing(false);
            setSearchKeyword('');
        }
    }, [readOnly]);

    if (editing && !readOnly) {
        return (
            <SidebarFieldEditor
                onCancel={() => {
                    setEditing(false);
                    setSearchKeyword('');
                }}
                label="负责人"
            >
                <SidebarFieldSelectSlot
                    leading={assigneeAvatar}
                    label={propertyPersonName(rawAssigneeName) || '负责人'}
                    labelClassName={sidebarFieldValueTextClass(!rawAssigneeName)}
                >
                    <SidebarUserSelect
                        {...SIDEBAR_USER_SELECT_DROPDOWN_PROPS}
                        appearance="mirror"
                        value={workItem.assigneeUserId || null}
                        data={userOptions.map(({ value, label }) => ({ value, label }))}
                        defaultDropdownOpened
                        loading={isLoading}
                        searchBoxLoading={isLoading}
                        searchPlaceholder="搜索负责人"
                        placeholder="搜索负责人"
                        nothingFound={<EmptyState label="暂无匹配负责人" className="px-2 py-3" />}
                        disabled={saving}
                        className="h-full w-full"
                        classNames={{ dropdown: SIDEBAR_SELECT_SEARCH_DROPDOWN_CLASS }}
                        renderOption={({ option }) => {
                            const value = typeof option === 'string' ? option : option.value;
                            const optionLabel = typeof option === 'string' ? option : option.label ?? option.value;
                            const user = userOptions.find((item) => item.value === value);
                            return (
                                <SidebarUserOptionRow avatarUrl={user?.avatarUrl} label={user?.label || optionLabel} />
                            );
                        }}
                        onSearchChange={setSearchKeyword}
                        onChange={(value: string | null) => {
                            if (value && value !== workItem.assigneeUserId) {
                                rememberPicks([value], userOptions);
                                onChange(value);
                            }
                            setEditing(false);
                            setSearchKeyword('');
                        }}
                        onDropdownClose={() => {
                            setEditing(false);
                            setSearchKeyword('');
                        }}
                    />
                </SidebarFieldSelectSlot>
            </SidebarFieldEditor>
        );
    }

    return (
        <ReadOnlyHint reason={readOnly ? readOnlyReason : undefined}>
            <SidebarFieldTrigger
                buttonRef={triggerRef}
                label="负责人"
                aria-label="编辑负责人"
                readOnly={readOnly || saving}
                onClick={() => {
                    setSearchKeyword('');
                    setEditing(true);
                }}
            >
                {rawAssigneeName || workItem.assigneeUserId ? <>
                    {assigneeAvatar}
                    <CascaderOptionLabel
                        text={rawAssigneeName}
                        disabled={!rawAssigneeName}
                        alwaysShow={Boolean(rawAssigneeName && propertyPersonName(rawAssigneeName) !== rawAssigneeName)}
                        zIndex={1400}
                        className={sidebarFieldValueTextClass(!rawAssigneeName)}
                    >
                        {propertyPersonName(rawAssigneeName) || '名称不可用'}
                    </CascaderOptionLabel>
                </> : <PropertyEmptyValue label="未分配" />}
            </SidebarFieldTrigger>
        </ReadOnlyHint>
    );
}

function ScheduleEditableField({
    workItem,
    currentRequirementId,
    readOnly,
    readOnlyReason,
    saving,
    onChange,
    onOpenRequirement,
}: {
    workItem: WorkItem;
    currentRequirementId: string;
    readOnly?: boolean;
    readOnlyReason?: string;
    saving?: boolean;
    onChange: (start: string | null, end: string | null) => void;
    onOpenRequirement: (requirementId: string) => void;
}) {
    const serverRange = (): [Date | null, Date | null] => [
        parseScheduleDate(workItem.plannedStartAt)?.toDate() ?? null,
        parseScheduleDate(workItem.plannedEndAt)?.toDate() ?? null,
    ];
    const [editing, setEditing] = useState(false);
    const triggerRef = usePropertyEditFocus(editing);
    const [draft, setDraft] = useState<[Date | null, Date | null]>(serverRange);
    const draftRef = useRef<[Date | null, Date | null]>(serverRange());
    const scheduleText = formatScheduleRange(workItem);

    useEffect(() => {
        if (readOnly) setEditing(false);
    }, [readOnly]);

    useEffect(() => {
        if (editing) return;
        const next = serverRange();
        setDraft(next);
        draftRef.current = next;
    }, [editing, workItem.plannedEndAt, workItem.plannedStartAt]);

    const commit = () => {
        const [startDate, endDate] = draftRef.current;
        if (Boolean(startDate) !== Boolean(endDate)) {
            setEditing(false);
            return;
        }
        const start = startDate ? dayjs(startDate).format('YYYY-MM-DD') : null;
        const end = endDate ? dayjs(endDate).format('YYYY-MM-DD') : null;
        const currentStart = parseScheduleDate(workItem.plannedStartAt)?.format('YYYY-MM-DD') ?? null;
        const currentEnd = parseScheduleDate(workItem.plannedEndAt)?.format('YYYY-MM-DD') ?? null;
        if (start !== currentStart || end !== currentEnd) onChange(start, end);
        setEditing(false);
    };

    // Keep the controlled range stable while the picker holds a half-selected range.
    const pickerValue = useMemo<[Dayjs, Dayjs] | null>(() => (
        draft[0] && draft[1] ? [dayjs(draft[0]), dayjs(draft[1])] : null
    ), [draft]);

    if (editing && !readOnly) {
        return (
            <SidebarFieldEditor label="排期">
                <div className={SIDEBAR_SCHEDULE_EDITOR_CLASS}>
                    <AssigneeScheduleRangePicker
                        assigneeUserId={workItem.assigneeUserId}
                        assigneeName={workItem.assigneeName}
                        assigneeAvatarUrl={workItem.assigneeAvatarUrl}
                        currentRequirementId={currentRequirementId}
                        value={pickerValue}
                        className="w-full"
                        defaultOpen
                        disabled={saving}
                        onOpenRequirement={onOpenRequirement}
                        onChange={(range) => {
                            const next: [Date | null, Date | null] = [
                                range?.[0]?.toDate() ?? null,
                                range?.[1]?.toDate() ?? null,
                            ];
                            setDraft(next);
                            draftRef.current = next;
                        }}
                        onClose={commit}
                    />
                </div>
            </SidebarFieldEditor>
        );
    }

    return (
        <ReadOnlyHint reason={readOnly ? readOnlyReason : undefined}>
            <SidebarFieldTrigger
                buttonRef={triggerRef}
                label="排期"
                aria-label="编辑排期"
                readOnly={readOnly || saving}
                onClick={() => {
                    const next = serverRange();
                    setDraft(next);
                    draftRef.current = next;
                    setEditing(true);
                }}
            >
                <PropertyCalendarIcon />
                <span className={sidebarFieldValueTextClass(!scheduleText)}>
                    {scheduleText || <PropertyEmptyValue label="未排期" />}
                </span>
            </SidebarFieldTrigger>
        </ReadOnlyHint>
    );
}

export interface WorkItemExecutionSidebarV5Props {
    requirement: Requirement;
    workItem: WorkItem;
    onOpenRequirement: () => void;
    onOpenRelatedRequirement?: (requirementId: string) => void;
    onPatchRequirement?: (patch: Partial<Requirement> | Record<string, unknown>) => void;
    /** 状态字段是否可编辑：已完成需求仍可补完遗留任务，但不能重新打开已完成任务。 */
    statusEditable?: boolean;
    /** 状态字段专属只读原因；有值且状态只读时优先展示在状态字段 title */
    statusReadOnlyReason?: string;
    /** 其余字段只读原因；有值表示禁止操作，title 展示该文案 */
    readOnlyReason?: string;
}

export function WorkItemExecutionSidebarV5({
    requirement,
    workItem,
    onOpenRequirement,
    onOpenRelatedRequirement,
    statusEditable = false,
    statusReadOnlyReason,
    readOnlyReason,
}: WorkItemExecutionSidebarV5Props) {
    const patchWorkItem = usePatchWorkItemMutation();
    const [confirmCompleteOpen, setConfirmCompleteOpen] = useState(false);
    const [securityAcceptanceRequired, setSecurityAcceptanceRequired] = useState(false);
    const [securityAcceptanceInfo, setSecurityAcceptanceInfo] = useState('');
    const reviewReadOnly = isReviewWorkItem(workItem);
    const fieldReadOnly = Boolean(readOnlyReason) || reviewReadOnly;
    const statusReadOnly = !statusEditable || reviewReadOnly;
    // 侧栏只展示所属需求的优先级，且标签明写「需求优先级」——标清来源，不是拿它冒充工作项优先级
    //（T39 之前正是不加标注地拿 requirement.priority 当工作项优先级渲染，误导过人，不能退回那种写法）。
    //
    // T46：工作项自身的优先级字段**刻意不在这里展示**。它没有产品需求支撑、前端也没有设置入口，
    // 存在的唯一理由是让 Abee 被问到工作项优先级时有值可答（后端读路径在该值为空时会自动
    // 回落到所属需求的优先级，见 agent_mcp_read_logic.go）。用户心智里工作项优先级就等于
    // 需求优先级，把一个用户既设不了、又几乎永远为空的字段显示出来只会制造疑问
    //（上线后测试同学当天就在群里问这是什么功能）。要加回来，先补产品定义和设置入口。
    const requirementPriority = requirement.priority as Priority | undefined;
    const requirementPriorityLabel = requirementPriority
        ? (PRIORITY_MAP[requirementPriority]?.label || requirementPriority)
        : '';
    const requirementTitle = requirement.title?.trim() || '查看需求';
    const surface = useContext(ExecutionSurface);
    const taskUrges = useTaskUrges(requirement.id, surface);
    useUsageExposure('urge_available', !reviewReadOnly && workItem.status !== 'completed' && workItem.assigneeUserId ? workItem.id : undefined, { surface });

    const isTestVerificationTask = workItem.nodeCode?.toLowerCase().startsWith('test') || workItem.nodeTitle?.trim() === '测试验证';
    const hasSecurityAcceptanceTag = requirement.tags?.some((tag) => tag.code === 'security_acceptance' || tag.name === '安全验收') ?? false;

    const patchStatus = async (status: WorkItemStatus) => {
        if (statusReadOnly) return;
        try {
            await patchWorkItem.mutateAsync({
                id: workItem.id,
                patch: {
                    status,
                    ...(status === 'completed' && isTestVerificationTask ? {
                        security_acceptance_required: securityAcceptanceRequired,
                        security_acceptance_info: securityAcceptanceInfo,
                    } : {}),
                },
            });
            showNotification({ type: 'success', message: '状态已更新' });
            if (status === 'completed') setConfirmCompleteOpen(false);
        } catch (error) {
            showErrorToast(error, '状态更新失败');
        }
    };

    const handleStatusChange = (status: WorkItemStatus) => {
        if (statusReadOnly) return;
        if (status === 'completed' && workItem.status !== 'completed') {
            setSecurityAcceptanceRequired(hasSecurityAcceptanceTag);
            setSecurityAcceptanceInfo(hasSecurityAcceptanceTag ? (requirement.securityAcceptanceInfo?.trim() ?? '') : '');
            setConfirmCompleteOpen(true);
            return;
        }
        void patchStatus(status);
    };

    const handleAssigneeChange = async (assigneeUserId: string) => {
        if (fieldReadOnly) return;
        try {
            await patchWorkItem.mutateAsync({
                id: workItem.id,
                patch: { assignee_user_id: assigneeUserId },
            });
            showNotification({ type: 'success', message: '负责人已更新' });
        } catch (error) {
            showErrorToast(error, '负责人更新失败');
        }
    };

    const handleScheduleChange = async (plannedStartAt: string | null, plannedEndAt: string | null) => {
        if (fieldReadOnly) return;
        const patch = buildWorkItemSchedulePatchPayload({ plannedStartAt, plannedEndAt, estimateDays: workItem.estimateDays });
        if (!('planned_start_at' in patch)) return;
        try {
            await patchWorkItem.mutateAsync({
                id: workItem.id,
                patch,
            });
            showNotification({ type: 'success', message: '排期已更新' });
        } catch (error) {
            showErrorToast(error, '排期更新失败');
        }
    };

    return (
        <div className="flex w-full flex-col gap-6">
            <SidebarGroup title="属性">
                <StatusEditableField
                    status={workItem.status}
                    readOnly={statusReadOnly}
                    readOnlyReason={statusReadOnlyReason ?? readOnlyReason}
                    saving={patchWorkItem.isPending}
                    onChange={handleStatusChange}
                />
                <PriorityField
                    priority={requirementPriority}
                    label={requirementPriorityLabel}
                    fieldName="需求优先级"
                />
                <div className="task-remind-host flex min-w-0 items-center">
                    <div className="min-w-0 flex-1">
                        <AssigneeEditableField
                            workItem={workItem}
                            readOnly={fieldReadOnly}
                            readOnlyReason={readOnlyReason}
                            saving={patchWorkItem.isPending}
                            onChange={(assigneeUserId) => void handleAssigneeChange(assigneeUserId)}
                        />
                    </div>
                    {!reviewReadOnly && workItem.status !== 'completed' && workItem.assigneeUserId ? (
                        <TaskRemindButton
                            reminded={taskUrges.ids.has(workItem.id)}
                            pending={taskUrges.pendingId === workItem.id}
                            onUrge={() => taskUrges.urge(workItem.id)}
                        />
                    ) : null}
                </div>
                <ScheduleEditableField
                    workItem={workItem}
                    currentRequirementId={requirement.id}
                    readOnly={fieldReadOnly}
                    readOnlyReason={readOnlyReason}
                    saving={patchWorkItem.isPending}
                    onChange={(start, end) => void handleScheduleChange(start, end)}
                    onOpenRequirement={onOpenRelatedRequirement ?? (() => undefined)}
                />
                <SidebarFieldTrigger label="所属需求" aria-label="打开所属需求" onClick={onOpenRequirement}>
                    <span className={SIDEBAR_FIELD_LEADING_CLASS}><DocumentIcon /></span>
                    <CascaderOptionLabel text={requirementTitle} zIndex={1400} className={sidebarFieldValueTextClass(false)}>
                        {requirementTitle}
                    </CascaderOptionLabel>
                </SidebarFieldTrigger>
            </SidebarGroup>

            <RequirementConfirmDialogV5
                open={confirmCompleteOpen}
                onOpenChange={(open) => {
                    if (!open && !patchWorkItem.isPending) setConfirmCompleteOpen(false);
                }}
                title="确认完成任务"
                description={isTestVerificationTask ? (
                    <div className="flex flex-col gap-4">
                        <p className="m-0 text-[14px] leading-5 text-[var(--color-text-text-primary,var(--app-text))]">是否确认完成任务？</p>
                        <div className="flex flex-wrap items-center gap-x-5 gap-y-2 text-[14px]">
                            <span className="font-medium">是否需要安全验收 <span className="text-[var(--color-function-error,#f04438)]">*</span></span>
                            <div className="flex items-center gap-5">
                                <label className="flex cursor-pointer items-center gap-2"><input type="radio" checked={securityAcceptanceRequired} onChange={() => setSecurityAcceptanceRequired(true)} />是</label>
                                <label className="flex cursor-pointer items-center gap-2"><input type="radio" checked={!securityAcceptanceRequired} onChange={() => setSecurityAcceptanceRequired(false)} />否</label>
                            </div>
                            {hasSecurityAcceptanceTag && !securityAcceptanceRequired ? <span className="text-[12px] leading-4 text-[var(--color-text-text-secondary,var(--app-text-muted))]">当前需求原本需要安全验收，选择否后将同步去除安全验收标签</span> : null}
                        </div>
                        {securityAcceptanceRequired ? <div className="flex flex-col gap-2"><label htmlFor="task-detail-security-acceptance-info" className="text-[14px] font-medium">安全验收信息</label><GateTextarea id="task-detail-security-acceptance-info" value={securityAcceptanceInfo} onChange={(event) => setSecurityAcceptanceInfo(event.currentTarget.value)} placeholder="填写测试地址、账号、仓库分支、接口文档等验收所需信息" minRows={5} resize="vertical" /></div> : null}
                    </div>
                ) : '是否确认完成任务？'}
                confirmText="确认完成"
                cancelText="取消"
                loading={patchWorkItem.isPending}
                confirmDisabled={isTestVerificationTask && securityAcceptanceRequired && !securityAcceptanceInfo.trim()}
                onConfirm={() => void patchStatus('completed')}
                zIndex={1500}
            />
        </div>
    );
}
