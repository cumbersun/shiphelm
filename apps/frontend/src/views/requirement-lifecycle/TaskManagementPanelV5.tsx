import { useUsageExposure } from '@/lib/analytics/usage';
import { useQueryUsage } from '@/lib/analytics/queryUsage';
import { TaskScheduleEscapeBoundary } from './TaskScheduleEscapeBoundary';
import { requiresWorkflowCompletion, type TaskEntryOptions } from '../requirement-workflow/taskCompletionEntry';
import { taskStatusAfterCancellingCompletion } from '../requirement-workflow/cancelTaskCompletion';
import { TaskCalendarIcon } from './TaskCalendarIcon';
import { isRegionalSingleDateNode } from './regionalRequirementModel';
import { getWorkItemInteractionType, getNodeTaskCreationType, type WorkItemInteractionType } from './workItemInteractionType';
import { TaskReleaseFields, ReleaseTaskInputs } from './TaskReleaseFields';
import { parseWorkItemScheduleDate } from './workItemScheduleDate';
import { TaskEstimateCell } from './TaskEstimateCell';
import { TaskRemindButton } from './TaskRemindButton';
import { resolveTaskRemindIntent } from './taskRemindLink';
import { useTaskUrges } from '@/api/taskUrgeApi';
import { TaskRowsSkeleton, GanttSkeleton } from '@/ui/ContentSkeletons';
import { CollapsibleSectionBody } from '@/ui/CollapsibleSectionBody';
import { PopupMenu } from '@/ui/PopupMenu';
import './requirementScheduleDrawer.css';
import { cloneElement, isValidElement, lazy, Suspense, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type MouseEvent as ReactMouseEvent, type ReactNode } from 'react';
import { useDebounce } from 'ahooks';
import dayjs, { type Dayjs } from 'dayjs';
import { DatePicker, Popover } from 'antd';
import * as CompletionPopover from '@radix-ui/react-popover';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { Avatar as GateAvatar, Button, Input as GateInput, SearchSelect as GateSearchSelect, Tabs, Textarea as GateTextarea, showNotification, Tooltip } from '@gate/gate-ui';
import { CheckCircleOutlined, CheckOutlined, CloseOutlined, FileTextOutlined, RollbackOutlined } from '@ant-design/icons';
import taskCompletedIconUrl from '@/assets/icon_circlefilled_success.svg';
import taskInactiveIconUrl from '@/assets/icon_radio_inactive.svg';
import {
    fetchRequirementArtifacts,
    useCardDetailQuery,
    useFinalizeRequirementArtifactMutation,
    useUsersQuery,
} from '@/api/requirementApi';
import {
    fetchAcceptanceReport,
    hasSubmittedAcceptanceReport,
    isAcceptanceWorkItem,
    isQuickOptimizationDirectCompletionWorkItem,
    isQuickOptimizationRequirement,
    isQuickOptimizationAcceptanceCompletionWorkItem,
} from '@/api/acceptanceReportApi';
import {
    useCreateWorkItemMutation,
    useDeleteWorkItemMutation,
    usePatchWorkItemMutation,
    useWorkItemsQuery,
} from '@/api/workItemsApi';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import type {
    Requirement,
    RequirementReviewType,
    WorkItem,
} from '@/types/requirementWorkflow';
import {
    buildWorkItemAssigneePatchPayload,
    buildWorkItemSchedulePatchPayload,
    buildWorkItemTitlePatchPayload,
    buildInlineTaskCreatePayload,
    createInlineTaskDraft,
    fromInlineTaskDraftSnapshot,
    hasInlineTaskDraftContent,
    isInlineTaskDraftSnapshot,
    resolveInlineTaskNodeId,
    resolveSelectedRequirementNodeId,
    shouldPromptCurrentUserTaskCreation,
    toInlineTaskDraftSnapshot,
    type InlineTaskDraft,
    type InlineTaskDraftSnapshot,
} from './taskManagementDraft';
import {
    buildAssigneeSchedulePickerValue,
    expandOccupiedRangesToDateSet,
    mapOccupiedRequirementsByDate,
    occupiedRequirementLabel,
    resolveAssigneeScheduleAnchorDate,
    type AssigneeOccupiedRange,
    type AssigneeOccupiedRequirement,
} from './assigneeSchedule';
import { fetchAssigneeSchedule, getAssigneeScheduleErrorMessage } from '@/api/assigneeScheduleApi';
import { InlineLoading, RightDrawer, SectionHeaderTitle } from '@/ui';
import { SIDEBAR_USER_SELECT_DROPDOWN_CLASS, SidebarUserOptionRow, SidebarUserSelect, useSearchBoxAutoFocusClass } from '@/ui/SidebarUserSelect';
import { useUserPickerOrder } from '@/ui/useUserPickerOrder';
import { notifyRequirementDetailEditStart, useRequirementDetailEditReset } from './requirementDetailEditSession';
import { buildFormDraftKey, clearFormDraft, readFormDraft, saveOrClearFormDraft } from '@/utils/formDraft';
import { RequirementConfirmDialogV5 } from './RequirementConfirmDialogV5';
import { QualityReviewMaterialSelectDialog } from './QualityReviewMaterialSelectDialog';
import {
    isQualityReviewWorkItem,
    type QualityReviewMaterialCandidate,
} from './qualityReviewMaterialSelect';
import {
    fetchRequirementQualityReview,
    requirementQualityReviewQueryKey,
    startRequirementQualityReview,
} from '@/api/requirementQualityReviewApi';
import { useQueryClient } from '@tanstack/react-query';
import { RequirementDeleteIcon } from './RequirementDeleteIcon';
import { EmptyState } from '@/ui/EmptyState';
import { RequirementExpandAllIcon } from './RequirementExpandAllIcon';
import { RequirementMoreActionsIcon } from './RequirementMoreActionsIcon';
import { RequirementScheduleGanttIcon } from './RequirementScheduleGanttIcon';
import { RequirementSectionActionButton } from './RequirementSectionActionButton';
import { TaskTitleEditIcon } from './TaskTitleEditIcon';
import { buildRequirementDetailFullPagePath, buildRequirementWorkItemExecutionPath } from './requirementDetailPreview';
import type { ScheduleGanttScale } from './RequirementScheduleGantt';
import {
    filterWorkItemsForFlowSelection,
    isReviewWorkItem,
    mergeRequirementAndReviewWorkItems,
    resolveWorkItemFlowNodeId,
} from './requirementReviewFlow';
import './AssigneeScheduleRangePicker.css';
import { RequirementTaskGroups, type TaskGroupNode } from './RequirementTaskGroups';
import { RequirementTaskTransition } from './RequirementTaskTransition';
import { filterSkippedStageTasks } from './flowSkipControls';
import './requirementDetailSchedule.css';
import { OverflowTooltipText } from '@/ui/OverflowTooltipText';

const RequirementSchedulePanel = lazy(() => import('./RequirementSchedulePanel').then((module) => ({
    default: module.RequirementSchedulePanel,
})));

const REQUIREMENT_DETAIL_MODAL_Z_INDEX = 1100;

type PendingCompleteTask = {
    item: WorkItem;
    description: string;
    anchorToStatus?: boolean;
    needAutoFinalize: boolean;
    latestArtifactId: string;
    cardId: string;
    shouldCompleteNode: boolean;
};

type PendingQualityMaterialSelect = {
    reviewWorkItemId: string;
    candidates: QualityReviewMaterialCandidate[];
};

interface TaskManagementPanelProps {
    req: Requirement;
    reqId: string;
    requirementStatus?: string;
    selectedCardId?: string;
    selectionPending?: boolean;
    selectedNodeId?: string;
    selectedReviewType?: RequirementReviewType;
    compact?: boolean;
    flow?: (showAll: boolean) => ReactNode;
    titleExtra?: ReactNode;
    flowNodes?: TaskGroupNode[];
    canDeleteAnyTask?: boolean;
    initialCompleteWorkItemId?: string;
    openAllTasksRequestKey?: string;
    promptCreateForCurrentUser?: boolean;
    onOpenCard: (cardId: string, workItemId?: string, options?: TaskEntryOptions) => void;
    onOpenRequirement?: (requirementId: string) => void;
    onCompleteNode?: (cardId: string) => void | Promise<void>;
    onRollbackNode?: (cardId: string) => void;
}

interface AssigneeSelectOption {
    value: string;
    label: string;
    username: string;
    userKey?: string;
    avatarUrl?: string;
}

interface ScheduleDraft {
    plannedStartAt: string | null;
    plannedEndAt: string | null;
}

interface TitleDraft {
    title: string;
}

interface AssigneeDraft {
    assigneeUserId?: string;
    assigneeName?: string;
    assigneeUserKey?: string;
}

const taskNotification = {
    info: (message: ReactNode) => showNotification({ type: 'information', message }),
    success: (message: ReactNode) => showNotification({ type: 'success', message }),
    warning: (message: ReactNode) => showNotification({ type: 'warning', message }),
    error: (message: ReactNode) => showNotification({ type: 'error', message }),
};

const SCHEDULE_PICKER_POPUP_CLASS = 'assignee-schedule-range-picker-dropdown';

function stopSchedulePickerBackgroundScroll(event: Event) {
    const target = event.target;
    if (!(target instanceof Element)) return;
    if (!target.closest(`.${SCHEDULE_PICKER_POPUP_CLASS}`)) return;
    event.preventDefault();
    event.stopPropagation();
}

const SCHEDULE_RANGE_PICKER_CLASS = [
    'requirement-task-date',
    '!h-[28px]',
    '!rounded-full',
    '!border-0',
    '!bg-[var(--color-cmpt-button-soft,#f5f6f7)]',
    '!px-2',
    '!shadow-none',
    'hover:!bg-[var(--color-cmpt-button-soft-active,#dfe0e2)]',
    '[&.ant-picker-focused]:!rounded-full',
    '[&.ant-picker-focused]:!bg-[var(--color-cmpt-button-soft-active,#dfe0e2)]',
    '[&_.ant-picker-input>input]:!text-[12px]',
    '[&_.ant-picker-input>input]:!font-normal',
    '[&_.ant-picker-separator]:!text-[var(--app-text-muted)]',
].join(' ');

function userInitial(name: string): string {
    return name.trim().charAt(0).toUpperCase() || '?';
}

const OCCUPIED_REQUIREMENT_COLORS = ['#1456f0', '#f5a623', '#e548a5', '#23a97b', '#7a5af8'];

function getOccupiedRequirementColor(requirementId: string): string {
    let hash = 0;
    for (const character of requirementId) {
        hash = ((hash << 5) - hash + character.charCodeAt(0)) | 0;
    }
    return OCCUPIED_REQUIREMENT_COLORS[Math.abs(hash) % OCCUPIED_REQUIREMENT_COLORS.length];
}

function OccupiedRequirementDiamond({ color }: { color: string }) {
    return (
        <svg
            className="assignee-schedule-occupied-diamond"
            viewBox="0 0 4 4"
            aria-hidden="true"
            focusable="false"
        >
            <path d="M2 0L4 2L2 4L0 2Z" fill={color} />
        </svg>
    );
}

function renderScheduleDateNumber(originNode: ReactNode, day: number): ReactNode {
    if (!isValidElement<{ children?: ReactNode }>(originNode)) return originNode;
    return cloneElement(
        originNode,
        undefined,
        <span className="assignee-schedule-date-number">{day}</span>,
    );
}

function OccupiedAssigneePopover({
    assigneeName,
    assigneeAvatarUrl,
    currentRequirementId,
    requirements,
    onOpenRequirement,
    children,
}: {
    assigneeName?: string;
    assigneeAvatarUrl?: string;
    currentRequirementId?: string;
    requirements: AssigneeOccupiedRequirement[];
    onOpenRequirement: (requirementId: string) => void;
    children: ReactNode;
}) {
    const name = assigneeName?.trim() || '该人员';
    return (
        <Popover
            trigger="hover"
            placement="top"
            zIndex={1200}
            mouseLeaveDelay={0.15}
            getPopupContainer={() => document.body}
            styles={{
                root: {
                    maxWidth: 280,
                    pointerEvents: 'auto',
                },
                container: {
                    padding: 0,
                    overflow: 'hidden',
                    border: '1px solid var(--color-line-divider-strong, var(--app-border))',
                    borderBottom: 0,
                    borderRadius: 12,
                    boxShadow: '0 4px 14px rgba(0, 0, 0, 0.08)',
                },
            }}
            content={(
                <div
                    className="w-[240px] bg-[var(--app-surface)] px-3 py-2.5"
                    onMouseDown={(event) => {
                        event.preventDefault();
                        event.stopPropagation();
                    }}
                >
                    <div className="flex items-center gap-1.5">
                        <GateAvatar size={20} src={assigneeAvatarUrl || null} name={name} rounded autoContrast className="shrink-0">
                            {!assigneeAvatarUrl && userInitial(name)}
                        </GateAvatar>
                        <span className="min-w-0 truncate text-[13px] font-medium leading-5 text-[var(--color-text-text-primary,#070808)]">
                            {name}
                        </span>
                    </div>
                    <div className="mt-2 flex flex-col gap-1">
                        {requirements.map((requirement) => {
                            const isCurrentRequirement = requirement.requirementId === currentRequirementId;
                            const label = occupiedRequirementLabel(requirement);
                            return (
                                <button
                                    key={requirement.requirementId}
                                    type="button"
                                    disabled={isCurrentRequirement || !requirement.canView}
                                    className="flex min-w-0 w-full cursor-pointer items-center gap-1.5 rounded border-0 bg-transparent p-0 text-left hover:text-[var(--color-link-default,var(--app-accent))] disabled:cursor-not-allowed disabled:opacity-50"
                                    title={requirement.canView ? (isCurrentRequirement ? `${label}（当前需求）` : label) : undefined}
                                    onMouseDown={(event) => {
                                        event.preventDefault();
                                        event.stopPropagation();
                                    }}
                                    onClick={(event) => {
                                        event.preventDefault();
                                        event.stopPropagation();
                                        if (isCurrentRequirement || !requirement.canView) return;
                                        onOpenRequirement(requirement.requirementId);
                                    }}
                                >
                                    <FileTextOutlined className="shrink-0 text-[12px] text-[var(--color-text-text-primary,#070808)]" aria-hidden />
                                    <span className="min-w-0 flex-1 truncate text-[12px] leading-5 text-inherit">
                                        {label}
                                    </span>
                                </button>
                            );
                        })}
                    </div>
                </div>
            )}
        >
            {children}
        </Popover>
    );
}

function parseDateValue(value?: string | number | null): Date | null {
    return parseWorkItemScheduleDate(value)?.toDate() ?? null;
}

function formatDate(value?: string | number | null): string {
    const date = parseDateValue(value);
    if (!date) return '';
    const month = String(date.getMonth() + 1).padStart(2, '0');
    const day = String(date.getDate()).padStart(2, '0');
    return `${month}-${day}`;
}

function formatDateForDraft(value?: string | number | null): string | null {
    const date = parseDateValue(value);
    return date ? dayjs(date).format('YYYY-MM-DD') : null;
}

function formatScheduleRange(item: WorkItem): string | undefined {
    const start = formatDate(item.plannedStartAt);
    const end = formatDate(item.plannedEndAt);
    return start || end ? `${start || '-'} - ${end || '-'}` : undefined;
}

export function AssigneeScheduleRangePicker({
    assigneeUserId,
    assigneeName,
    assigneeAvatarUrl,
    currentRequirementId,
    value,
    className,
    defaultOpen = false,
    disabled = false,
    onChange,
    onClose,
    onEscapeClose,
    onOpenRequirement,
}: {
    assigneeUserId?: string;
    assigneeName?: string;
    assigneeAvatarUrl?: string;
    currentRequirementId?: string;
    value: [Dayjs, Dayjs] | null;
    className?: string;
    defaultOpen?: boolean;
    disabled?: boolean;
    onChange: (dates: [Dayjs | null, Dayjs | null] | null) => void;
    onClose?: () => void;
    onEscapeClose?: () => void;
    onOpenRequirement?: (requirementId: string) => void;
}) {
    const navigate = useNavigate();
    const normalizedAssigneeUserId = assigneeUserId?.trim() ?? '';
    const [occupiedRanges, setOccupiedRanges] = useState<AssigneeOccupiedRange[]>([]);
    const [occupiedLoading, setOccupiedLoading] = useState(false);
    const [occupiedLoadError, setOccupiedLoadError] = useState('');
    const [schedulePickerOpen, setSchedulePickerOpen] = useState(defaultOpen);
    const [pickerValue, setPickerValue] = useState<[Dayjs, Dayjs]>(() => buildAssigneeSchedulePickerValue());
    const [scheduleAnchorDate, setScheduleAnchorDate] = useState<string>();
    const occupiedRequestVersionRef = useRef(0);

    const syncSchedulePanels = useCallback((
        panelValues: [Dayjs | null | undefined, Dayjs | null | undefined],
        changedRange: 'start' | 'end' = 'start',
    ) => {
        const anchorDate = resolveAssigneeScheduleAnchorDate(panelValues, changedRange);
        if (!anchorDate) return;
        setPickerValue(buildAssigneeSchedulePickerValue(anchorDate));
        setScheduleAnchorDate(anchorDate);
    }, []);
    const occupiedDates = useMemo(
        () => expandOccupiedRangesToDateSet(occupiedRanges),
        [occupiedRanges],
    );
    const occupiedRequirementsByDate = useMemo(
        () => mapOccupiedRequirementsByDate(occupiedRanges),
        [occupiedRanges],
    );

    useEffect(() => {
        const requestVersion = occupiedRequestVersionRef.current + 1;
        occupiedRequestVersionRef.current = requestVersion;
        setOccupiedRanges([]);
        setOccupiedLoadError('');
        if (!schedulePickerOpen || !normalizedAssigneeUserId) {
            setOccupiedLoading(false);
            return;
        }

        setOccupiedLoading(true);
        void fetchAssigneeSchedule({
            assigneeUserId: normalizedAssigneeUserId,
            anchorDate: scheduleAnchorDate,
        }).then((ranges) => {
            if (requestVersion !== occupiedRequestVersionRef.current) return;
            setOccupiedRanges(ranges);
        }).catch((error) => {
            if (requestVersion !== occupiedRequestVersionRef.current) return;
            setOccupiedRanges([]);
            setOccupiedLoadError(getAssigneeScheduleErrorMessage(error));
        }).finally(() => {
            if (requestVersion === occupiedRequestVersionRef.current) {
                setOccupiedLoading(false);
            }
        });

        return () => {
            if (requestVersion === occupiedRequestVersionRef.current) {
                occupiedRequestVersionRef.current += 1;
            }
        };
    }, [
        normalizedAssigneeUserId,
        scheduleAnchorDate,
        schedulePickerOpen,
    ]);

    useEffect(() => {
        if (!schedulePickerOpen) return;
        document.addEventListener('wheel', stopSchedulePickerBackgroundScroll, { capture: true, passive: false });
        document.addEventListener('touchmove', stopSchedulePickerBackgroundScroll, { capture: true, passive: false });
        return () => {
            document.removeEventListener('wheel', stopSchedulePickerBackgroundScroll, true);
            document.removeEventListener('touchmove', stopSchedulePickerBackgroundScroll, true);
        };
    }, [schedulePickerOpen]);

    const handleOpenOccupiedRequirement = useCallback((requirementId: string) => {
        setSchedulePickerOpen(false);
        if (onOpenRequirement) {
            onOpenRequirement(requirementId);
            return;
        }
        navigate(buildRequirementDetailFullPagePath(requirementId, { preserveCurrentSearch: true }));
    }, [navigate, onOpenRequirement]);

    return (
        <TaskScheduleEscapeBoundary open={schedulePickerOpen} onEscape={() => {
            setSchedulePickerOpen(false);
            onEscapeClose?.();
            onClose?.();
        }}>
            <DatePicker.RangePicker
            size="small"
            prefix={<TaskCalendarIcon />}
            suffixIcon={null}
            open={schedulePickerOpen}
            autoFocus={defaultOpen}
            value={value}
            pickerValue={pickerValue}
            format="MM-DD"
            allowClear
            disabled={disabled}
            getPopupContainer={() => document.body}
            placement="bottomRight"
            className={[SCHEDULE_RANGE_PICKER_CLASS, className].filter(Boolean).join(' ')}
            classNames={{ popup: { root: SCHEDULE_PICKER_POPUP_CLASS } }}
            styles={{ popup: { root: { zIndex: 1100 } } }}
            placeholder={['开始', '结束']}
            cellRender={(current, info) => {
                const date = dayjs(current).format('YYYY-MM-DD');
                const dateNode = info.type === 'date'
                    ? renderScheduleDateNumber(info.originNode, dayjs(current).date())
                    : info.originNode;
                if (info.type !== 'date' || !occupiedDates.has(date)) {
                    return dateNode;
                }
                const requirements = occupiedRequirementsByDate.get(date) ?? [];
                const markerRequirements = requirements.slice(0, 4);
                const occupiedNode = (
                    <div className="assignee-schedule-occupied-cell">
                        {dateNode}
                        <span className="assignee-schedule-occupied-dots" aria-hidden>
                            {markerRequirements.length > 0 ? markerRequirements.map((requirement) => (
                                <OccupiedRequirementDiamond
                                    key={requirement.requirementId}
                                    color={getOccupiedRequirementColor(requirement.requirementId)}
                                />
                            )) : (
                                <OccupiedRequirementDiamond color={OCCUPIED_REQUIREMENT_COLORS[0]} />
                            )}
                        </span>
                    </div>
                );
                if (requirements.length === 0) return occupiedNode;
                return (
                    <OccupiedAssigneePopover
                        assigneeName={assigneeName}
                        assigneeAvatarUrl={assigneeAvatarUrl}
                        currentRequirementId={currentRequirementId}
                        requirements={requirements}
                        onOpenRequirement={handleOpenOccupiedRequirement}
                    >
                        {occupiedNode}
                    </OccupiedAssigneePopover>
                );
            }}
            renderExtraFooter={() => {
                if (!normalizedAssigneeUserId) return null;
                if (occupiedLoading) {
                    return (
                        <span className="inline-flex items-center gap-2 text-[12px] text-[var(--app-text-muted)]" aria-live="polite">
                            <InlineLoading />
                            正在加载人员排期
                        </span>
                    );
                }
                if (occupiedLoadError) {
                    return (
                        <span className="text-[12px] text-[var(--ant-color-error)]" role="status">
                            {occupiedLoadError}
                        </span>
                    );
                }
                if (occupiedRanges.length === 0) return null;
                return (
                    <span className="inline-flex items-center gap-2 text-[12px] text-[var(--app-text-muted)]" role="status">
                        <span className="inline-flex items-center gap-[2px]" aria-hidden>
                            {OCCUPIED_REQUIREMENT_COLORS.slice(0, 3).map((color) => (
                                <OccupiedRequirementDiamond key={color} color={color} />
                            ))}
                        </span>
                        日期下方彩色菱形表示该人员已有排期
                    </span>
                );
            }}
            onOpenChange={(open) => {
                setSchedulePickerOpen(open);
                if (open) {
                    syncSchedulePanels([value?.[0], value?.[1]]);
                } else {
                    onClose?.();
                }
            }}
            onPickerValueChange={(panelValues, info) => {
                if (info.source !== 'panel') return;
                syncSchedulePanels(panelValues, info.range);
            }}
            onChange={onChange}
            />
        </TaskScheduleEscapeBoundary>
    );
}

function ScheduleCell({
    item,
    singleDate = false,
    currentRequirementId,
    assigneeUserId,
    assigneeName,
    assigneeAvatarUrl,
    editing,
    draft,
    saving,
    readOnly,
    onStartEdit,
    onChange,
    onCancel,
    onCommit,
    onOpenRequirement,
}: {
    item: WorkItem;
    singleDate?: boolean;
    currentRequirementId: string;
    assigneeUserId?: string;
    assigneeName?: string;
    assigneeAvatarUrl?: string;
    editing: boolean;
    draft: ScheduleDraft | null;
    saving: boolean;
    readOnly?: boolean;
    onStartEdit: (item: WorkItem) => void;
    onChange: (patch: Partial<ScheduleDraft>) => void;
    onCancel: () => void;
    onCommit: (item: WorkItem, draft: ScheduleDraft) => void;
    onOpenRequirement: (requirementId: string) => void;
}) {
    const triggerRef = useRef<HTMLButtonElement>(null);
    const restoreFocusRef = useRef(false);
    useLayoutEffect(() => {
        if (!editing && restoreFocusRef.current) {
            restoreFocusRef.current = false;
            triggerRef.current?.focus({ preventScroll: true });
        }
    }, [editing]);
    const dateLabel = singleDate
        ? parseWorkItemScheduleDate(item.plannedStartAt)?.format('YYYY-MM-DD')
        : formatScheduleRange(item);
    const rangeValue: [Dayjs, Dayjs] | null = editing && draft?.plannedStartAt && draft?.plannedEndAt
        ? [dayjs(draft.plannedStartAt), dayjs(draft.plannedEndAt)]
        : null;

    if (editing && singleDate) {
        const select = (date: Dayjs | null) => {
            const value = date?.format('YYYY-MM-DD') ?? null;
            const next = { plannedStartAt: value, plannedEndAt: value };
            onChange(next);
            onCommit(item, next);
        };
        return <DatePicker
            aria-label="选择单日排期" value={draft?.plannedStartAt ? dayjs(draft.plannedStartAt) : null}
            format="YYYY-MM-DD" defaultOpen inputReadOnly disabled={saving}
            onChange={select} onOpenChange={open => { if (!open) onCancel(); }}
            onKeyDown={event => {
                if (event.key !== 'Delete') return;
                event.preventDefault();
                select(null);
            }}
            className="w-full"
        />;
    }
    if (editing) {
        return (
            <div className="flex min-w-0 items-center">
                <AssigneeScheduleRangePicker
                    assigneeUserId={assigneeUserId}
                    assigneeName={assigneeName}
                    assigneeAvatarUrl={assigneeAvatarUrl}
                    currentRequirementId={currentRequirementId}
                    value={rangeValue}
                    className="w-full"
                    defaultOpen
                    onOpenRequirement={onOpenRequirement}
                    onChange={(dates) => {
                        const nextDraft = {
                            plannedStartAt: dates?.[0]?.format('YYYY-MM-DD') ?? null,
                            plannedEndAt: dates?.[1]?.format('YYYY-MM-DD') ?? null,
                        };
                        onChange(nextDraft);
                        onCommit(item, nextDraft);
                    }}
                    onEscapeClose={() => { restoreFocusRef.current = true; }}
                    onClose={onCancel}
                />
                {saving ? <InlineLoading size={14} className="ml-2" /> : null}
            </div>
        );
    }

    return (
        <button
            ref={triggerRef}
            type="button"
            disabled={readOnly}
            className={`requirement-task-schedule group inline-flex h-[28px] w-full max-w-full items-center justify-start gap-2 rounded-full border-0 bg-[var(--color-cmpt-button-soft,#f5f6f7)] px-3 text-left text-[12px] leading-none text-[var(--app-text)] transition-colors ${
                readOnly
                    ? 'cursor-default opacity-80'
                    : 'cursor-pointer hover:bg-[var(--color-cmpt-button-soft-active,#dfe0e2)]'
            }`}
            onClick={() => {
                if (readOnly) return;
                onStartEdit(item);
            }}
        >
            <TaskCalendarIcon />
            <span className={`truncate font-normal ${dateLabel ? '' : 'text-[var(--color-text-text-secondary,var(--app-text-muted))]'}`} title={dateLabel}>
                {dateLabel || '待排期'}
            </span>
        </button>
    );
}

const TASK_TITLE_ROW_CLASS = 'requirement-task-title-editor flex h-8 w-full min-w-0 items-center gap-1 rounded-md px-2 transition-colors';
const TASK_TITLE_ROW_SURFACE_CLASS = 'bg-[var(--color-cmpt-button-soft,#f5f6f7)]';
const TASK_TITLE_INPUT_CLASS = '!h-[30px] !min-h-[30px] !rounded-md !border-0 !bg-transparent !py-0 !px-2 !text-[13px] !font-normal !shadow-none';
const TASK_ROW_CLASS = 'requirement-task-row group/task-row flex h-[28px] w-full min-w-0 flex-nowrap items-center gap-2 rounded-full px-2 transition-colors';
const TASK_ROW_HOVER_CLASS = 'hover:bg-[var(--entity-row-hover-bg)] has-[[data-task-row-exclude]:hover]:bg-transparent';

function TaskTitleRowActionButton({
    ariaLabel,
    disabled,
    onClick,
    children,
}: {
    ariaLabel: string;
    disabled?: boolean;
    onClick?: () => void;
    children: ReactNode;
}) {
    return (
        <button
            type="button"
            aria-label={ariaLabel}
            disabled={disabled}
            className="inline-flex size-5 shrink-0 cursor-pointer items-center justify-center rounded-full text-[var(--color-text-text-secondary,#84888c)] transition-opacity hover:opacity-80 disabled:cursor-not-allowed disabled:opacity-50"
            onClick={onClick}
        >
            {children}
        </button>
    );
}

function TitleCell({
    item,
    editing,
    draft,
    saving,
    readOnly,
    canOpenTask,
    onStartEdit,
    onOpenTask,
    onChange,
    onSave,
    onCancel,
}: {
    item: WorkItem;
    editing: boolean;
    draft: TitleDraft | null;
    saving: boolean;
    readOnly?: boolean;
    // 操作型任务仅在列表操作；交付型任务进入详情后再判断编辑权限。
    canOpenTask: boolean;
    onStartEdit: (item: WorkItem) => void;
    onOpenTask: (item: WorkItem) => void;
    onChange: (patch: Partial<TitleDraft>) => void;
    onSave: () => void;
    onCancel: () => void;
}) {
    if (editing) {
        return (
            <div className="requirement-task-title min-w-0 flex-1 basis-0">
                <div className={`${TASK_TITLE_ROW_CLASS} ${TASK_TITLE_ROW_SURFACE_CLASS}`}>
                    <GateInput
                        size="xs"
                        className="min-w-0 flex-1"
                        value={draft?.title ?? ''}
                        maxLength={80}
                        autoFocus
                        placeholder="任务名称"
                        classNames={{ input: TASK_TITLE_INPUT_CLASS }}
                        onChange={(event) => onChange({ title: event.target.value })}
                        onKeyDown={(event) => {
                            if (event.nativeEvent.isComposing || event.keyCode === 229) return;
                            if (event.key === 'Enter') onSave();
                            if (event.key === 'Escape') {
                                // 只退出编辑，不让外层详情把 Esc 当作关闭
                                event.preventDefault();
                                event.stopPropagation();
                                onCancel();
                            }
                        }}
                    />
                    <TaskTitleRowActionButton
                        ariaLabel="保存任务名称"
                        disabled={saving}
                        onClick={onSave}
                    >
                        {saving ? <InlineLoading /> : <CheckOutlined className="text-[12px]" />}
                    </TaskTitleRowActionButton>
                    <TaskTitleRowActionButton
                        ariaLabel="退出编辑"
                        disabled={saving}
                        onClick={onCancel}
                    >
                        <CloseOutlined className="text-[12px]" />
                    </TaskTitleRowActionButton>
                </div>
            </div>
        );
    }

    const TitleElement = canOpenTask ? 'button' : 'span';
    return (
        <div className="requirement-task-title min-w-0 flex-1 basis-0">
            <div className="inline-flex max-w-full items-center gap-1">
                <span className="min-w-0 max-w-full">
                    <Tooltip label="点击进入任务详情" disabled={!canOpenTask}>
                        <TitleElement
                            type={canOpenTask ? 'button' : undefined}
                            title={item.title}
                            className={`inline-block min-w-0 max-w-full truncate text-left text-[13px] font-normal leading-[1.3] text-[var(--app-text)] ${
                                canOpenTask ? 'cursor-pointer' : 'cursor-default'
                            }`}
                            onClick={(event) => {
                                // 整行也绑了进入，这里阻止冒泡避免触发两次
                                event.stopPropagation();
                                if (!canOpenTask) return;
                                onOpenTask(item);
                            }}
                        >
                            {item.title}
                            {item.workItemType && item.workItemType !== 'requirement' ? (
                                <span className="ml-1 rounded bg-[var(--app-surface-alt)] px-1.5 py-0.5 text-[10px] font-semibold text-[var(--app-text-muted)]">
                                    {isReviewWorkItem(item) ? '点击进入AI审查' : item.workItemType}
                                </span>
                            ) : null}
                        </TitleElement>
                    </Tooltip>
                </span>
                {!readOnly ? (
                    <button
                        type="button"
                        data-task-row-exclude=""
                        aria-label="编辑任务名称"
                        className="hidden shrink-0 cursor-pointer items-center justify-center text-[var(--color-text-text-secondary,#84888c)] transition-colors hover:text-[var(--color-text-text-primary,#070808)] group-hover/task-row:inline-flex"
                        onClick={(event) => {
                            event.stopPropagation();
                            onStartEdit(item);
                        }}
                        onKeyDown={(event) => {
                            if (event.key !== 'Enter' && event.key !== ' ') return;
                            event.preventDefault();
                            event.stopPropagation();
                            onStartEdit(item);
                        }}
                    >
                        <TaskTitleEditIcon />
                    </button>
                ) : null}
            </div>
        </div>
    );
}

function statusText(item: WorkItem): string {
    if (item.status === 'completed') return '已完成';
    if (item.status === 'in_progress' || item.status === 'running') return '进行中';
    if (item.status === 'skipped') return '已跳过';
    if (item.readiness === 'not_ready') return '未就绪';
    return '待开始';
}

function resolveTaskStatusToggleState(
    item: WorkItem,
    currentUserId?: string,
    spaceId?: string,
    adminSpaceIds: string[] = [],
    isSuperAdmin = false,
): { canToggle: boolean; reason: string } {
    if (isQualityReviewWorkItem(item)) {
        if (item.status === 'completed') {
            return { canToggle: false, reason: '质量审查已完成' };
        }
        if (!currentUserId) return { canToggle: false, reason: '当前用户未登录' };
        if (!item.assigneeUserId) return { canToggle: false, reason: '未分配负责人' };
        if (item.assigneeUserId !== currentUserId) {
            const isSpaceAdmin = Boolean(spaceId && adminSpaceIds.includes(spaceId));
            if (!isSpaceAdmin && !isSuperAdmin) {
                return { canToggle: false, reason: '仅负责人或空间管理员可提交质量审查' };
            }
        }
        return { canToggle: true, reason: '' };
    }
    if (isReviewWorkItem(item)) return { canToggle: false, reason: 'AI 审查任务由系统管理' };
    if (item.status === 'skipped') return { canToggle: false, reason: '任务已跳过' };
    if (!currentUserId) return { canToggle: false, reason: '当前用户未登录' };
    if (!item.assigneeUserId) return { canToggle: false, reason: '未分配负责人' };
    if (item.developmentFollowup && item.status !== 'completed') {
        if (item.assigneeUserId === currentUserId || isSuperAdmin) {
            return { canToggle: true, reason: '' };
        }
        return {
            canToggle: false,
            reason: '仅任务经办人或系统管理员可完成「执行跟进」',
        };
    }
    if (item.assigneeUserId !== currentUserId) {
        const isSpaceAdmin = Boolean(spaceId && adminSpaceIds.includes(spaceId));
        if (!isSpaceAdmin && !isSuperAdmin) return { canToggle: false, reason: '仅负责人或空间管理员可操作任务状态' };
    }
    return { canToggle: true, reason: '' };
}

function taskFlowBlockReason(item: WorkItem, requirement: Requirement): string | undefined {
    if (item.status === 'completed') return undefined;
    const nodeCode = resolveWorkItemFlowNodeId(item);
    if (item.developmentFollowup) {
        const isCurrent = requirement.currentVisibleNodeId
            ? requirement.currentVisibleNodeId === item.requirementNodeId
            : (requirement.currentVisibleNodeCode || requirement.regionalCurrentNodeCode) === nodeCode;
        return isCurrent ? undefined : '请先完成进行中节点之前的流程';
    }
    if (requirement.regionalFlow && nodeCode !== requirement.regionalCurrentNodeCode) {
        return '仅当前节点可推进任务';
    }
    return undefined;
}

type TaskCompletionPrompt = {
    content: ReactNode;
    busy: boolean;
    confirmDisabled: boolean;
    dismiss: () => void;
    confirm: () => void;
};

function StatusCell({
    item,
    currentUserId,
    spaceId,
    adminSpaceIds,
    isSuperAdmin,
    completing,
    readOnly,
    readOnlyReason,
    prompt,
    onComplete,
}: {
    item: WorkItem;
    currentUserId?: string;
    spaceId?: string;
    adminSpaceIds?: string[];
    isSuperAdmin?: boolean;
    completing: boolean;
    readOnly?: boolean;
    readOnlyReason?: string;
    prompt?: TaskCompletionPrompt;
    onComplete: (item: WorkItem) => void;
}) {
    const isCompleted = item.status === 'completed';
    const toggleState = readOnly
        ? { canToggle: false, reason: readOnlyReason || '需求已终止，无法操作任务状态' }
        : resolveTaskStatusToggleState(item, currentUserId, spaceId, adminSpaceIds, isSuperAdmin);
    const tooltip = toggleState.canToggle
        ? (isQualityReviewWorkItem(item)
            ? (isCompleted ? '质量审查已完成' : '选择物料并提交审查')
            : (isCompleted ? '取消完成' : '完成任务'))
        : toggleState.reason || statusText(item);
    const button = (
        <button
            type="button"
            disabled={!toggleState.canToggle || completing}
            className={`inline-flex size-5 shrink-0 cursor-pointer items-center justify-center rounded-full border border-solid border-transparent bg-transparent transition-opacity disabled:cursor-not-allowed ${toggleState.canToggle ? '' : 'opacity-60'}`}
            aria-label={toggleState.canToggle ? `${isCompleted ? '取消完成' : '完成任务'}：${item.title}` : item.developmentFollowup ? toggleState.reason : statusText(item)}
            onClick={() => { if (!prompt) onComplete(item); }}
        >
            {completing ? <InlineLoading size={12} /> : null}
            {!completing && isCompleted ? <img src={taskCompletedIconUrl} alt="" className="size-5" aria-hidden /> : null}
            {!completing && !isCompleted ? <img src={taskInactiveIconUrl} alt="" className="size-5" aria-hidden /> : null}
        </button>
    );
    return (
        <CompletionPopover.Root open={Boolean(prompt)} onOpenChange={open => { if (!open && !prompt?.busy) prompt?.dismiss(); }}>
            <Tooltip label={tooltip} disabled={Boolean(prompt)}>
                <span className={item.developmentFollowup && !toggleState.canToggle ? 'inline-flex cursor-not-allowed' : 'inline-flex'} tabIndex={item.developmentFollowup && !toggleState.canToggle ? 0 : undefined}>
                    <CompletionPopover.Trigger asChild>{button}</CompletionPopover.Trigger>
                </span>
            </Tooltip>
            {prompt && <CompletionPopover.Portal>
                <CompletionPopover.Content
                    aria-label="确认完成任务" data-task-row-exclude="" side="bottom" align="start" sideOffset={6} collisionPadding={12}
                    className="requirement-task-completion-popover" onEscapeKeyDown={event => event.stopPropagation()}
                >
                    <div>{prompt.content}</div>
                    <div className="mt-3 flex justify-end gap-2">
                        <Button type="secondary" size="xs" disabled={prompt.busy} onClick={prompt.dismiss}>取消</Button>
                        <Button type="primary" size="xs" disabled={prompt.busy || prompt.confirmDisabled} loading={prompt.busy} onClick={prompt.confirm}>确认完成</Button>
                    </div>
                </CompletionPopover.Content>
            </CompletionPopover.Portal>}
        </CompletionPopover.Root>
    );
}

function OwnerCell({
    item,
    editing,
    draft,
    options,
    loading,
    saving,
    readOnly,
    onSearch,
    onStartEdit,
    onCancel,
    onCommit,
}: {
    item: WorkItem;
    editing: boolean;
    draft: AssigneeDraft | null;
    options: AssigneeSelectOption[];
    loading: boolean;
    saving: boolean;
    readOnly?: boolean;
    onSearch: (value: string) => void;
    onStartEdit: (item: WorkItem) => void;
    onCancel: () => void;
    onCommit: (item: WorkItem, draft: AssigneeDraft) => void;
}) {
    const name = item.assigneeName || '未分配';
    const avatarUrl = item.assigneeAvatarUrl || null;
    const { orderOptions, rememberPicks } = useUserPickerOrder();
    const triggerRef = useRef<HTMLButtonElement>(null);
    const restoreFocus = useRef(false);
    useLayoutEffect(() => {
        if (!editing && restoreFocus.current) {
            restoreFocus.current = false;
            triggerRef.current?.focus({ preventScroll: true });
        }
    }, [editing]);

    const chipClass = 'relative flex h-[28px] w-full min-w-0 items-center gap-1.5 rounded-full border-0 bg-[var(--color-cmpt-button-soft,#f5f6f7)] px-2 text-left';
    const person = <>
        <GateAvatar size={20} src={avatarUrl} name={name} rounded autoContrast className="shrink-0">
            {!avatarUrl && userInitial(name)}
        </GateAvatar>
        <span className="min-w-0 truncate text-[12px] font-normal leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">{name}</span>
    </>;
    if (!editing) {
        return (
            <button ref={triggerRef} type="button" disabled={readOnly} aria-haspopup="listbox"
                className={`${chipClass} transition-colors ${readOnly ? 'cursor-default' : 'cursor-pointer hover:bg-[var(--color-cmpt-button-soft-active,#dfe0e2)]'}`}
                onClick={() => onStartEdit(item)}>
                {person}
            </button>
        );
    }

    const currentId = draft?.assigneeUserId ?? item.assigneeUserId;
    // 搜索结果已包含最近选过的成员，这里只把当前负责人置顶。
    const ordered = orderOptions(options, { selectedIds: currentId ? [currentId] : [], searching: true });
    return (
        <TaskScheduleEscapeBoundary open onEscape={() => { restoreFocus.current = true; onCancel(); }}>
            <div className={chipClass}>
                {person}
                <div className="absolute inset-0 overflow-clip rounded-full">
                    <SidebarUserSelect
                        aria-label="选择负责人"
                        preventFocusScroll
                        appearance="mirror"
                        h={28}
                        className="h-full w-full"
                        value={currentId || null}
                        data={ordered.map(option => ({ value: option.value, label: option.username }))}
                        defaultDropdownOpened
                        dropdownPosition="bottom-start"
                        classNames={{ dropdown: `${SIDEBAR_USER_SELECT_DROPDOWN_CLASS} requirement-task-owner-menu` }}
                        disableInternalSearch
                        searchPlaceholder="搜索成员"
                        loading={loading}
                        searchBoxLoading={loading}
                        disabled={saving}
                        onSearchChange={onSearch}
                        onDropdownClose={onCancel}
                        renderOption={({ option }) => {
                            const id = typeof option === 'string' ? option : option.value;
                            const selected = options.find(member => member.value === id);
                            return <SidebarUserOptionRow label={selected?.username || id} avatarUrl={selected?.avatarUrl} />;
                        }}
                        onChange={(value: string | null) => {
                            if (!value || value === currentId) { onCancel(); return; }
                            const selected = options.find(option => option.value === value);
                            if (!selected) return;
                            rememberPicks([value], [{ value, label: selected.username, avatarUrl: selected.avatarUrl }]);
                            onCommit(item, {
                                assigneeUserId: value,
                                assigneeName: selected.username,
                                assigneeUserKey: selected.userKey,
                            });
                        }}
                    />
                </div>
                {saving && <InlineLoading size={14} />}
            </div>
        </TaskScheduleEscapeBoundary>
    );
}

function itemCardId(item: WorkItem): string {
    return resolveWorkItemFlowNodeId(item);
}

function TaskRow({
    item,
    requirement,
    currentRequirementId,
    currentUserId,
    spaceId,
    adminSpaceIds,
    isSuperAdmin,
    editingTitle,
    titleDraft,
    titleSaving,
    editingSchedule,
    scheduleDraft,
    scheduleSaving,
    editingAssignee,
    assigneeDraft,
    assigneeOptions,
    assigneeSelectLoading,
    assigneeSaving,
    completing,
    deleting,
    onStartTitleEdit,
    onChangeTitleDraft,
    onSaveTitle,
    onCancelTitleEdit,
    onStartScheduleEdit,
    onChangeScheduleDraft,
    onCommitSchedule,
    onCancelScheduleEdit,
    onStartAssigneeEdit,
    onAssigneeSearch,
    onCommitAssignee,
    onCancelAssigneeEdit,
    onCompleteTask,
    completionPrompt,
    onDelete,
    canDeleteAnyTask,
    requirementTerminated,
    minimumTask = false,
    onOpenCard,
    onOpenRequirement,
    urged,
    urgePending,
    onUrge,
}: {
    item: WorkItem;
    requirement: Requirement;
    currentRequirementId: string;
    currentUserId?: string;
    spaceId?: string;
    adminSpaceIds?: string[];
    isSuperAdmin?: boolean;
    editingTitle: boolean;
    titleDraft: TitleDraft | null;
    titleSaving: boolean;
    editingSchedule: boolean;
    scheduleDraft: ScheduleDraft | null;
    scheduleSaving: boolean;
    editingAssignee: boolean;
    assigneeDraft: AssigneeDraft | null;
    assigneeOptions: AssigneeSelectOption[];
    assigneeSelectLoading: boolean;
    assigneeSaving: boolean;
    completing: boolean;
    deleting: boolean;
    onStartTitleEdit: (item: WorkItem) => void;
    onChangeTitleDraft: (patch: Partial<TitleDraft>) => void;
    onSaveTitle: () => void;
    onCancelTitleEdit: () => void;
    onStartScheduleEdit: (item: WorkItem) => void;
    onChangeScheduleDraft: (patch: Partial<ScheduleDraft>) => void;
    onCommitSchedule: (item: WorkItem, draft: ScheduleDraft) => void;
    onCancelScheduleEdit: () => void;
    onStartAssigneeEdit: (item: WorkItem) => void;
    onAssigneeSearch: (value: string) => void;
    onCommitAssignee: (item: WorkItem, draft: AssigneeDraft) => void;
    onCancelAssigneeEdit: () => void;
    completionPrompt?: TaskCompletionPrompt;
    onCompleteTask: (item: WorkItem) => void;
    onDelete: (item: WorkItem) => void;
    canDeleteAnyTask?: boolean;
    requirementTerminated?: boolean;
    minimumTask?: boolean;
    onOpenCard: (cardId: string, workItemId?: string, options?: TaskEntryOptions) => void;
    onOpenRequirement: (requirementId: string) => void;
    urged?: boolean;
    urgePending?: boolean;
    onUrge?: (workItemId: string) => Promise<void> | void;
}) {
    const reviewReadOnly = isReviewWorkItem(item);
    const readOnly = requirementTerminated || reviewReadOnly;
    const regional = Boolean(requirement.regionalFlow);
    const code = resolveWorkItemFlowNodeId(item);
    const singleDate = regional && isRegionalSingleDateNode(code);
    const flowBlockReason = taskFlowBlockReason(item, requirement);
    const frozenReason = requirement.status === 'suspended' ? '需求已挂起' : requirement.status === 'completed' ? '需求已完成' : '需求已终止';
    const canDeleteTask = !reviewReadOnly && (canDeleteAnyTask === true || Boolean(currentUserId && item.assigneeUserId === currentUserId));
    const acceptanceLocked = isAcceptanceWorkItem(item, requirement);
    const deleteDisabled = minimumTask || acceptanceLocked || requirementTerminated || item.status === 'completed';
    const deleteDisabledReason = minimumTask ? '节点至少保留 1 项任务' : acceptanceLocked
        ? 'PD验收任务不允许删除'
        : requirementTerminated
            ? `${frozenReason}，无法删除子任务`
            : '已完成的子任务无法删除';
    // 快速优化的发布及线上验收任务仅通过完成按钮操作；测试任务仍进入执行页。
    const quickReleaseOperation = item.nodeTitle?.trim() === '生产发布'
        && isQuickOptimizationRequirement(requirement)
        && ['发布', '线上验收', 'PD线上验收'].includes(item.title?.trim() ?? '');
    const canOpenTask = !quickReleaseOperation && (item.taskKind !== 'operation' || isAcceptanceWorkItem(item, requirement) || isQuickOptimizationDirectCompletionWorkItem(item, requirement));
    const openTask = () => {
        onOpenCard(itemCardId(item), item.id);
    };
    const rowEditing = editingTitle || editingAssignee || editingSchedule;
    // 整行可点进入任务页；右侧操作区、状态勾选都带 data-task-row-exclude，点它们不触发
    const handleRowClick = (event: ReactMouseEvent<HTMLDivElement>) => {
        if (rowEditing || !canOpenTask) return;
        if (event.target instanceof Element && event.target.closest('[data-task-row-exclude]')) return;
        openTask();
    };
    return (
        <div
            className={`requirement-schedule-task-row ${TASK_ROW_CLASS} ${editingTitle ? '' : TASK_ROW_HOVER_CLASS} ${!rowEditing && canOpenTask ? 'cursor-pointer' : ''}`}
            data-task-work-item-id={item.id}
            tabIndex={rowEditing || !canOpenTask ? -1 : 0}
            aria-label={`${canOpenTask ? '打开任务' : '操作任务'}：${item.title || '任务'}`}
            onKeyDown={(event) => {
                if (event.target !== event.currentTarget || rowEditing || !canOpenTask) return;
                if (event.key === 'Enter' || event.key === ' ') {
                    event.preventDefault();
                    openTask();
                }
            }}
            onClick={handleRowClick}
        >
            <div data-task-row-exclude="" className="flex w-6 shrink-0 items-center justify-start">
                <StatusCell
                    item={item}
                    currentUserId={currentUserId}
                    spaceId={spaceId}
                    adminSpaceIds={adminSpaceIds}
                    isSuperAdmin={isSuperAdmin}
                    completing={completing}
                    readOnly={requirementTerminated || Boolean(flowBlockReason)}
                    readOnlyReason={requirementTerminated ? frozenReason : flowBlockReason}
                    prompt={completionPrompt}
                    onComplete={onCompleteTask}
                />
            </div>
            <TitleCell
                item={item}
                editing={editingTitle}
                draft={titleDraft}
                saving={titleSaving}
                readOnly={readOnly}
                canOpenTask={canOpenTask}
                onStartEdit={onStartTitleEdit}
                onOpenTask={() => openTask()}
                onChange={onChangeTitleDraft}
                onSave={onSaveTitle}
                onCancel={onCancelTitleEdit}
            />
            {regional ? (singleDate ? null : <TaskEstimateCell id={item.id} estimateDays={item.estimateDays} readOnly={readOnly} />)
                : (getWorkItemInteractionType(item) === 'release') && !reviewReadOnly
                ? <TaskReleaseFields item={item} readOnly={readOnly} />
                : getWorkItemInteractionType(item) === 'review'
                    ? <TaskReleaseFields item={item} readOnly={readOnly} mode="review" />
                    : getWorkItemInteractionType(item) === 'delivery'
                        ? <TaskEstimateCell id={item.id} estimateDays={item.estimateDays} readOnly={readOnly} />
                        : <TaskReleaseFields item={item} readOnly={readOnly} mode="default" />}
            {(regional || getWorkItemInteractionType(item) === 'delivery') && <div data-task-row-exclude="" className="requirement-task-date-column">
                <ScheduleCell
                    item={item}
                    singleDate={singleDate}
                    currentRequirementId={currentRequirementId}
                    assigneeUserId={assigneeDraft?.assigneeUserId ?? item.assigneeUserId}
                    assigneeName={assigneeDraft?.assigneeName ?? item.assigneeName}
                    assigneeAvatarUrl={
                        assigneeOptions.find((option) => option.value === (assigneeDraft?.assigneeUserId ?? item.assigneeUserId))?.avatarUrl
                        ?? item.assigneeAvatarUrl
                    }
                    editing={editingSchedule}
                    draft={scheduleDraft}
                    saving={scheduleSaving}
                    readOnly={readOnly}
                    onStartEdit={onStartScheduleEdit}
                    onChange={onChangeScheduleDraft}
                    onCancel={onCancelScheduleEdit}
                    onCommit={onCommitSchedule}
                    onOpenRequirement={onOpenRequirement}
                />
            </div>}
            <div data-task-row-exclude="" className="requirement-task-owner flex min-w-0 items-center gap-1">
                <div className="min-w-0 flex-1">
                <OwnerCell
                    item={item}
                    editing={editingAssignee}
                    draft={assigneeDraft}
                    options={assigneeOptions}
                    loading={assigneeSelectLoading}
                    saving={assigneeSaving}
                    readOnly={readOnly}
                    onSearch={onAssigneeSearch}
                    onStartEdit={onStartAssigneeEdit}
                    onCancel={onCancelAssigneeEdit}
                    onCommit={onCommitAssignee}
                />
                </div>
                {!reviewReadOnly && item.status !== 'completed' && item.assigneeUserId && onUrge ? (
                    <TaskRemindButton reminded={urged} pending={urgePending} onUrge={() => onUrge(item.id)} />
                ) : null}
            </div>
            <div data-task-row-exclude="" className="flex w-7 shrink-0 items-center justify-end">
                {canDeleteTask ? (
                    <Tooltip label={deleteDisabled ? deleteDisabledReason : '删除任务'}>
                        <button
                            type="button"
                            disabled={deleteDisabled}
                            className="requirement-task-delete flex size-[24px] shrink-0 cursor-pointer items-center justify-center rounded-full bg-[var(--color-cmpt-button-soft,#f5f6f7)] text-[14px] text-[var(--color-text-text-primary,#070808)] transition-colors hover:bg-[var(--color-cmpt-button-soft-active,#DFE0E2)] disabled:cursor-not-allowed disabled:text-[var(--color-text-text-tertiary,#a0a3a7)]"
                            aria-label="删除任务"
                            onClick={() => onDelete(item)}
                        >
                            {deleting ? <InlineLoading /> : <RequirementDeleteIcon size={12} />}
                        </button>
                    </Tooltip>
                ) : null}
            </div>
        </div>
    );
}

function TaskEditRow({
    draft,
    currentRequirementId,
    interactionType,
    singleDate = false,
    assigneeOptions,
    assigneeSelectLoading,
    saving,
    onChange,
    onAssigneeSearch,
    onSave,
    onCancel,
    onOpenRequirement,
}: {
    draft: InlineTaskDraft;
    currentRequirementId: string;
    interactionType: WorkItemInteractionType;
    singleDate?: boolean;
    assigneeOptions: AssigneeSelectOption[];
    assigneeSelectLoading: boolean;
    saving: boolean;
    onChange: (patch: Partial<InlineTaskDraft>) => void;
    onAssigneeSearch: (value: string) => void;
    onSave: () => void;
    onCancel: () => void;
    onOpenRequirement: (requirementId: string) => void;
}) {
    const operationTask = interactionType !== 'delivery';
    const { orderOptions: orderAssigneeOptions, rememberPicks: rememberAssigneePicks } = useUserPickerOrder();
    // 原生 SearchSelect 的 triggerSearchBoxFocus 点开后不会把焦点移进下拉搜索框，这里按展开状态补聚焦
    const [assigneeDropdownOpened, setAssigneeDropdownOpened] = useState(false);
    const assigneeFocusClass = useSearchBoxAutoFocusClass(assigneeDropdownOpened);
    const rangeValue: [Dayjs, Dayjs] | null = draft.plannedStartAt && draft.plannedEndAt
        ? [dayjs(draft.plannedStartAt), dayjs(draft.plannedEndAt)]
        : null;

    return (
        <div className={`${TASK_ROW_CLASS} requirement-task-create-row`}>
            <div className="flex w-6 shrink-0 items-center justify-start">
                <span className="inline-flex h-4 w-4 shrink-0 rounded-full border border-solid border-[var(--app-accent)] bg-[color-mix(in_srgb,var(--app-accent)_8%,transparent)]" />
            </div>
            <div className="requirement-task-title min-w-0 flex-1 basis-0">
                <div className={`${TASK_TITLE_ROW_CLASS} ${TASK_TITLE_ROW_SURFACE_CLASS}`}>
                    <GateInput
                        size="xs"
                        className="min-w-0 flex-1"
                        value={draft.title}
                        maxLength={80}
                        placeholder="任务名称"
                        autoFocus
                        classNames={{ input: TASK_TITLE_INPUT_CLASS }}
                        onChange={(event) => onChange({ title: event.target.value })}
                        onKeyDown={(event) => {
                            if (event.nativeEvent.isComposing || event.keyCode === 229) return;
                            if (event.key === 'Enter') onSave();
                            if (event.key === 'Escape') {
                                // 只退出编辑，不让外层详情把 Esc 当作关闭
                                event.preventDefault();
                                event.stopPropagation();
                                onCancel();
                            }
                        }}
                    />
                </div>
            </div>
            {operationTask && <ReleaseTaskInputs mode={interactionType as 'release' | 'review' | 'default'} value={draft} disabled={saving} onChange={onChange} />}
            {interactionType === 'delivery' && <div className="requirement-task-date-column">
                {singleDate ? <DatePicker
                    aria-label="选择单日排期" placeholder="设置日期" value={rangeValue?.[0] ?? null} format="YYYY-MM-DD"
                    onChange={(date) => {
                        const value = date?.format('YYYY-MM-DD') ?? null;
                        onChange({ plannedStartAt: value, plannedEndAt: value });
                    }}
                /> : <AssigneeScheduleRangePicker
                    assigneeUserId={draft.assigneeUserId}
                    assigneeName={draft.assigneeName}
                    assigneeAvatarUrl={assigneeOptions.find((option) => option.value === draft.assigneeUserId)?.avatarUrl}
                    currentRequirementId={currentRequirementId}
                    value={rangeValue}
                    className="w-full"
                    onOpenRequirement={onOpenRequirement}
                    onChange={(dates) => {
                        onChange({
                            plannedStartAt: dates?.[0]?.format('YYYY-MM-DD') ?? null,
                            plannedEndAt: dates?.[1]?.format('YYYY-MM-DD') ?? null,
                        });
                    }}
                />}
            </div>}
            <div className="requirement-task-owner">
                <GateSearchSelect
                    size="xs"
                    h={28}
                    value={draft.assigneeUserId}
                    data={orderAssigneeOptions(assigneeOptions, { selectedIds: draft.assigneeUserId ? [draft.assigneeUserId] : [], searching: true })
                        .map((option) => ({ value: option.value, label: option.username }))}
                    withSearchBox
                    triggerSearchBoxFocus
                    searchPlaceholder="搜索成员"
                    disableInternalSearch
                    popoverWidth={200}
                    maxDropdownHeight={280}
                    withinPortal={false}
                    renderOption={({ option }) => {
                        const optionValue = typeof option === 'string' ? option : option.value;
                        const optionLabel = typeof option === 'string' ? option : option.label ?? option.value;
                        const data = assigneeOptions.find((itemOption) => itemOption.value === optionValue);
                        const avatarUrl = data?.avatarUrl;
                        const label = data?.username || optionLabel;
                        return (
                            <span className="inline-flex min-w-0 items-center gap-1.5">
                                <GateAvatar size={20} src={avatarUrl || null} name={label} rounded autoContrast className="shrink-0">
                                    {!avatarUrl && label.slice(0, 1)}
                                </GateAvatar>
                                <OverflowTooltipText className="min-w-0 truncate">{label}</OverflowTooltipText>
                            </span>
                        );
                    }}
                    loading={assigneeSelectLoading}
                    searchBoxLoading={assigneeSelectLoading}
                    emptyLabel="暂无匹配成员"
                    placeholder="负责人（必填）"
                    onSearchChange={onAssigneeSearch}
                    classNames={{ dropdown: assigneeFocusClass }}
                    onDropdownOpen={() => setAssigneeDropdownOpened(true)}
                    onDropdownClose={() => {
                        setAssigneeDropdownOpened(false);
                        onAssigneeSearch('');
                    }}
                    onChange={(value: string | null) => {
                        const selected = assigneeOptions.find((option) => option.value === value);
                        if (!value || !selected) return;
                        rememberAssigneePicks([value], [{ value, label: selected.username, avatarUrl: selected.avatarUrl }]);
                        onChange({
                            assigneeUserId: value,
                            assigneeName: selected.username,
                            assigneeUserKey: selected.userKey,
                            assigneeAvatarUrl: selected.avatarUrl,
                        });
                    }}
                    className="min-w-0"
                />
            </div>
            <div className="flex w-[68px] shrink-0 items-center justify-end gap-1">
                <button
                    type="button"
                    disabled={saving}
                    aria-label="确认新增任务"
                    className="flex size-7 shrink-0 cursor-pointer items-center justify-center rounded-full bg-[var(--color-cmpt-button-soft,#f5f6f7)] text-[var(--color-text-text-primary,#070808)] transition-colors hover:bg-[var(--color-cmpt-button-soft-active,#DFE0E2)] disabled:cursor-not-allowed disabled:opacity-50"
                    onClick={onSave}
                >
                    {saving ? <InlineLoading /> : <CheckOutlined className="text-[12px]" />}
                </button>
                <button
                    type="button"
                    disabled={saving}
                    aria-label="取消新增任务"
                    className="flex size-7 shrink-0 cursor-pointer items-center justify-center rounded-full bg-[var(--color-cmpt-button-soft,#f5f6f7)] text-[var(--color-text-text-primary,#070808)] transition-colors hover:bg-[var(--color-cmpt-button-soft-active,#DFE0E2)] disabled:cursor-not-allowed disabled:opacity-50"
                    onClick={onCancel}
                >
                    <CloseOutlined className="text-[12px]" />
                </button>
            </div>
        </div>
    );
}

export function TaskManagementPanelV5({
    req,
    reqId,
    requirementStatus,
    selectedCardId,
    selectionPending = false,
    selectedNodeId,
    selectedReviewType,
    canDeleteAnyTask,
    initialCompleteWorkItemId,
    openAllTasksRequestKey,
    promptCreateForCurrentUser = false,
    onOpenCard,
    onOpenRequirement,
    onCompleteNode,
    onRollbackNode,
    flow,
    titleExtra,
    flowNodes,
}: TaskManagementPanelProps) {
    const currentUser = useCurrentUserStore((state) => state.user);
    const currentUserId = currentUser?.userId;
    const currentUserAdminSpaceIds = currentUser?.adminSpaceIds ?? currentUser?.admin_space_ids ?? [];
    const currentUserIsSuperAdmin = currentUser?.is_super_admin === true;
    const spaceId = req.spaceId;
    const regional = Boolean(req.regionalFlow);
    const requirementTerminated = requirementStatus === 'terminated' || requirementStatus === 'suspended' || (regional && requirementStatus === 'completed');
    const frozenReason = requirementStatus === 'suspended' ? '需求已挂起' : requirementStatus === 'completed' ? '需求已完成' : '需求已终止';
    const [showAllTasks, setShowAll] = useState(() => !selectedCardId);
    // 未完成默认节点定位不代表用户选择了全部任务。
    const showAll = !selectionPending && showAllTasks;
    const [collapsed, setCollapsed] = useState(false);
    const [draftTask, setDraftTask] = useState<InlineTaskDraft | null>(null);
    // 草稿在 storage 里的位置，以及点「新增任务」时的初始值 —— 用来判断这行有没有被真正填写过
    const draftBaselineRef = useRef<InlineTaskDraftSnapshot | null>(null);
    // 卸载（点空白关掉详情抽屉）时要把当前草稿落盘，state 那时已经读不到了
    const draftTaskRef = useRef<InlineTaskDraft | null>(null);
    const draftNotifiedKeyRef = useRef<string | null>(null);
    const draftStorageKey = useMemo(
        () => buildFormDraftKey('work-item-create', [reqId, selectedCardId]),
        [reqId, selectedCardId],
    );
    const persistDraftTask = useCallback((draft: InlineTaskDraft | null) => {
        if (!draftStorageKey) return;
        // 草稿行已经收起时什么都不做：清除只由 resetCreateForm（提交成功 / 点 × 取消）负责，
        // 否则收起后再卸载会把刚存下来的内容删掉。
        if (!draft) return;
        const shouldKeep = hasInlineTaskDraftContent(draft, draftBaselineRef.current ?? undefined);
        saveOrClearFormDraft(draftStorageKey, shouldKeep ? toInlineTaskDraftSnapshot(draft) : null);
    }, [draftStorageKey]);
    const [completingItemId, setCompletingItemId] = useState<string | null>(null);
    const [pendingDeleteTask, setPendingDeleteTask] = useState<WorkItem | null>(null);
    const [pendingCompleteTask, setPendingCompleteTask] = useState<PendingCompleteTask | null>(null);
    const [pendingQualityMaterialSelect, setPendingQualityMaterialSelect] = useState<PendingQualityMaterialSelect | null>(null);
    const [qualityStartLoading, setQualityStartLoading] = useState(false);
    const [securityAcceptanceRequired, setSecurityAcceptanceRequired] = useState(false);
    const [securityAcceptanceInfo, setSecurityAcceptanceInfo] = useState('');
    const [pendingAcceptanceReportWorkItem, setPendingAcceptanceReportWorkItem] = useState<WorkItem | null>(null);
    const [scheduleGanttDrawerOpen, setScheduleGanttDrawerOpen] = useState(false);
    const [scheduleGanttScale, setScheduleGanttScale] = useState<ScheduleGanttScale>('day');
    const [editingTitleItemId, setEditingTitleItemId] = useState<string | null>(null);
    const [titleDraft, setTitleDraft] = useState<TitleDraft | null>(null);
    const [editingScheduleItemId, setEditingScheduleItemId] = useState<string | null>(null);
    const [scheduleDraft, setScheduleDraft] = useState<ScheduleDraft | null>(null);
    const [editingAssigneeItemId, setEditingAssigneeItemId] = useState<string | null>(null);
    const [assigneeDraft, setAssigneeDraft] = useState<AssigneeDraft | null>(null);
    const [assigneeSearchInput, setAssigneeSearchInput] = useState('');
    const debouncedAssigneeKeyword = useDebounce(assigneeSearchInput, { wait: 300 });
    const assigneeKeyword = debouncedAssigneeKeyword.trim();
    const hasAssigneeKeyword = assigneeKeyword.length > 0;
    const workItemsQuery = useWorkItemsQuery(
        {
            requirementId: reqId,
            workItemType: 'requirement',
            sortBy: 'planned_start_at',
            sortOrder: 'asc',
            limit: 500,
        },
        Boolean(reqId),
    );
    const taskUrges = useTaskUrges(reqId);
    const [searchParams, setSearchParams] = useSearchParams();
    const navigate = useNavigate();
    const reviewWorkItemsQuery = useWorkItemsQuery(
        {
            requirementId: reqId,
            workItemType: 'review',
            sortBy: 'planned_start_at',
            sortOrder: 'asc',
            limit: 500,
        },
        Boolean(reqId),
        { skipErrorToast: true },
    );
    const createWorkItem = useCreateWorkItemMutation();
    const patchWorkItem = usePatchWorkItemMutation();
    const deleteWorkItem = useDeleteWorkItemMutation();
    const finalizeArtifact = useFinalizeRequirementArtifactMutation(reqId);
    const queryClient = useQueryClient();
    // 类型切换后部分卡片被归档，避免对已失效的 cardId 发起详情查询
    const cardStillExists = !selectedCardId || Boolean(req.cards?.[selectedCardId]) || Boolean(flowNodes?.some((card) => card.id === selectedCardId));
    const selectedCardDetailQuery = useCardDetailQuery(
        reqId,
        selectedReviewType || !cardStillExists ? undefined : selectedCardId,
        false,
    );
    const { data: pagedUsersData, isLoading: isPagedUsersLoading } = useUsersQuery({
        status: 'ACTIVE',
        page: 1,
        pageSize: 20,
    });
    const { data: searchedUsersData, isFetching: isSearchFetching } = useUsersQuery(
        { status: 'ACTIVE', keyword: assigneeKeyword },
        { enabled: hasAssigneeKeyword },
    );

    const allItems = useMemo(
        () => mergeRequirementAndReviewWorkItems(
            workItemsQuery.data?.items ?? [],
            reviewWorkItemsQuery.data?.items ?? [],
        ).filter(item => !regional || req.cards[resolveWorkItemFlowNodeId(item)]?.status !== 'skipped'),
        [reviewWorkItemsQuery.data?.items, workItemsQuery.data?.items, regional, req.cards],
    );
    const hasAnyTask = allItems.length > 0;
    const currentItems = useMemo(
        () => filterWorkItemsForFlowSelection(allItems, selectedCardId, selectedReviewType),
        [allItems, selectedCardId, selectedReviewType],
    );
    const showCurrentUserCreatePrompt = shouldPromptCurrentUserTaskCreation({
        enabled: !selectedReviewType && promptCreateForCurrentUser && !workItemsQuery.isLoading,
        currentUserId,
        items: currentItems,
    });
    const hiddenDevelopmentCardIds = req.developmentFlow?.hiddenCardIds ?? req.developmentFlow?.skippedCardIds;
    const visibleItems = useMemo(
        () => showAll ? filterSkippedStageTasks(allItems, req.cards, hiddenDevelopmentCardIds) : currentItems,
        [showAll, allItems, currentItems, req.cards, hiddenDevelopmentCardIds],
    );
    const canUrge = !collapsed && visibleItems.some(item => !isReviewWorkItem(item) && item.status !== 'completed' && item.assigneeUserId);
    useUsageExposure('urge_available', canUrge ? reqId : undefined, { surface: 'requirement_detail', section: 'tasks' });
    const taskGrouping = useQueryUsage('requirement_detail', 'tasks', undefined, selectedCardId ? reqId : undefined);
    const taskGroupNodes = useMemo(() => flowNodes ?? Object.entries(req.cards ?? {})
        .sort(([, a], [, b]) => (a.phaseOrder ?? 0) - (b.phaseOrder ?? 0) || (a.sortOrder ?? 0) - (b.sortOrder ?? 0))
        .map(([id, card]) => ({ ...card, id })), [flowNodes, req.cards]);
    const selectedCardDetailNodeId = resolveSelectedRequirementNodeId(selectedCardDetailQuery.data as any);
    const selectedCardStatus = selectedCardDetailQuery.data?.status;
    const canCompleteSelectedNode = selectedCardDetailQuery.data?.memberProgress?.canCurrentUserCompleteNode;
    const completeSelectedNodeDisabledReason = selectedCardDetailQuery.data?.memberProgress?.completeNodeDisabledReason;
    const currentNodeId = resolveInlineTaskNodeId({
        currentItemNodeId: selectedReviewType ? undefined : currentItems[0]?.requirementNodeId,
        selectedNodeId: selectedReviewType ? undefined : selectedNodeId,
        selectedCardDetailNodeId: selectedReviewType ? undefined : selectedCardDetailNodeId,
    });
    const showDraftRow = Boolean(draftTask && !showAll && !selectedReviewType);
    const regionalOwnNode = regional && selectedCardId?.startsWith('rg_');
    const taskManagedCompletion = selectedCardDetailQuery.data?.taskManagedCompletion ?? Boolean(regionalOwnNode);
    const newTaskInteractionType = regionalOwnNode ? 'delivery' : getNodeTaskCreationType(selectedCardDetailQuery.data);
    const regionalStartSelected = regional && (selectedCardId === 'rg_start' || selectedCardId === 'start_1');
    const createDisabledReason = requirementTerminated
        ? `${frozenReason}，无法新增任务`
        : regionalStartSelected ? '新建节点无任务'
        : regional && selectedCardStatus === 'done' ? '已完成节点不能新增任务'
        : selectedReviewType
            ? 'AI 审查节点由系统管理，无法新增任务'
        : !selectedCardId
            ? '请选择节点'
            : draftTask
                ? '请先保存当前新增任务'
                : '';
    const selectedNodeDone = selectedCardStatus === 'done';
    const completeNodeDisabledReason = requirementTerminated
        ? '需求已终止，无法完成节点'
        : selectedReviewType
            ? 'AI 审查节点由系统管理，无法完成节点'
        : !selectedCardId
        ? '请选择节点'
        : !onCompleteNode
            ? '节点完成操作不可用'
            : selectedCardDetailQuery.isFetching
            ? '节点信息加载中'
            : selectedNodeDone
                ? '节点已完成'
                : canCompleteSelectedNode === false
                    ? completeSelectedNodeDisabledReason || '当前用户无权限完成节点'
                    : '';
    const rollbackNodeDisabledReason = requirementTerminated
        ? `${frozenReason}，无法回滚节点`
        : regionalStartSelected ? '新建节点不能回滚'
        : selectedReviewType
            ? 'AI 审查节点由系统管理，无法回滚节点'
        : !selectedCardId
        ? '请选择节点'
        : !onRollbackNode
            ? '节点回滚操作不可用'
            : !selectedNodeDone
                ? '节点未完成，不能回滚'
            : '';
    const hasVisibleRows = visibleItems.length > 0 || showDraftRow;

    const { orderOptions: orderAssigneeOptions } = useUserPickerOrder();
    const assigneeOptions = useMemo(() => {
        const list = hasAssigneeKeyword ? searchedUsersData?.list : pagedUsersData?.list;
        const map = new Map<string, AssigneeSelectOption>();
        for (const user of list ?? []) {
            map.set(user.id, {
                value: user.id,
                label: `${user.username}${user.userKey ? ` (${user.userKey})` : ''}`,
                username: user.username,
                userKey: user.userKey,
                avatarUrl: user.avatarUrl || undefined,
            });
        }
        if (!hasAssigneeKeyword) {
            for (const item of allItems) {
                const userID = item.assigneeUserId?.trim();
                if (!userID || map.has(userID)) continue;
                map.set(userID, {
                    value: userID,
                    label: item.assigneeName || item.assigneeUserKey || userID,
                    username: item.assigneeName || item.assigneeUserKey || userID,
                    userKey: item.assigneeUserKey,
                    avatarUrl: item.assigneeAvatarUrl || undefined,
                });
            }
            if (draftTask?.assigneeUserId && !map.has(draftTask.assigneeUserId)) {
                const username = draftTask.assigneeName || draftTask.assigneeUserKey || draftTask.assigneeUserId;
                map.set(draftTask.assigneeUserId, {
                    value: draftTask.assigneeUserId,
                    label: `${username}${draftTask.assigneeUserKey ? ` (${draftTask.assigneeUserKey})` : ''}`,
                    username,
                    userKey: draftTask.assigneeUserKey,
                    avatarUrl: draftTask.assigneeAvatarUrl,
                });
            }
            if (assigneeDraft?.assigneeUserId && !map.has(assigneeDraft.assigneeUserId)) {
                const username = assigneeDraft.assigneeName || assigneeDraft.assigneeUserKey || assigneeDraft.assigneeUserId;
                map.set(assigneeDraft.assigneeUserId, {
                    value: assigneeDraft.assigneeUserId,
                    label: `${username}${assigneeDraft.assigneeUserKey ? ` (${assigneeDraft.assigneeUserKey})` : ''}`,
                    username,
                    userKey: assigneeDraft.assigneeUserKey,
                });
            }
        }
        return orderAssigneeOptions([...map.values()], {
            searching: hasAssigneeKeyword,
            fromRecent: (recent) => ({ ...recent, username: recent.label }),
        });
    }, [allItems, assigneeDraft?.assigneeName, assigneeDraft?.assigneeUserId, assigneeDraft?.assigneeUserKey, draftTask?.assigneeName, draftTask?.assigneeUserId, draftTask?.assigneeUserKey, hasAssigneeKeyword, orderAssigneeOptions, pagedUsersData?.list, searchedUsersData?.list]);
    const assigneeSelectLoading = hasAssigneeKeyword ? isSearchFetching : isPagedUsersLoading;

    useLayoutEffect(() => {
        if (!selectedCardId) {
            setShowAll(true);
        } else {
            setShowAll(false);
        }
    }, [selectedCardId]);

    useEffect(() => {
        if (openAllTasksRequestKey) setShowAll(true);
    }, [openAllTasksRequestKey]);

    useEffect(() => {
        if (!selectedCardId) return;
        if (showAll && !workItemsQuery.isLoading && !hasAnyTask) {
            setShowAll(false);
        }
    }, [hasAnyTask, selectedCardId, showAll, workItemsQuery.isLoading]);

    useEffect(() => {
        setDraftTask(null);
        setEditingTitleItemId(null);
        setTitleDraft(null);
        setEditingScheduleItemId(null);
        setScheduleDraft(null);
        setEditingAssigneeItemId(null);
        setAssigneeDraft(null);
        setAssigneeSearchInput('');
        setCompletingItemId(null);
        setScheduleGanttDrawerOpen(false);
    }, [reqId, selectedCardId, selectedNodeId, selectedReviewType]);

    useEffect(() => {
        draftTaskRef.current = draftTask;
    }, [draftTask]);

    /**
     * 恢复上次没提交完的新增任务。
     * 抽屉被点空白关掉、切到别的节点再切回来都会走到这里；只有提交成功或点 × 取消才会清掉草稿。
     */
    useEffect(() => {
        if (!draftStorageKey) return;
        if (requirementTerminated || selectedReviewType || !selectedCardId) return;
        const snapshot = readFormDraft<unknown>(draftStorageKey);
        if (!isInlineTaskDraftSnapshot(snapshot)) return;
        draftBaselineRef.current = null;
        setDraftTask(fromInlineTaskDraftSnapshot(snapshot, `draft-${Date.now()}`));
        setShowAll(false);
        // StrictMode 下这个 effect 会跑两次，提示只弹一次
        if (draftNotifiedKeyRef.current !== draftStorageKey) {
            draftNotifiedKeyRef.current = draftStorageKey;
            taskNotification.info('已恢复上次未提交的任务内容');
        }
    }, [draftStorageKey, requirementTerminated, selectedCardId, selectedReviewType]);

    // 卸载时保存，覆盖「点页面空白直接关掉需求详情」这条主路径
    useEffect(() => () => {
        if (!draftStorageKey) return;
        persistDraftTask(draftTaskRef.current);
    }, [draftStorageKey, persistDraftTask]);

    const closeTaskEditors = () => {
        // 只是收起这一行，草稿本身要留住 —— 详情页里点别的编辑区就会走到这里
        persistDraftTask(draftTaskRef.current);
        setDraftTask(null);
        setEditingTitleItemId(null);
        setTitleDraft(null);
        setEditingScheduleItemId(null);
        setScheduleDraft(null);
        setEditingAssigneeItemId(null);
        setAssigneeDraft(null);
        setAssigneeSearchInput('');
    };
    useRequirementDetailEditReset(closeTaskEditors);

    useEffect(() => {
        if (requirementTerminated) closeTaskEditors();
    }, [requirementTerminated]);

    // 提交成功、点 × 取消：这两种是明确的终结，草稿要一并清掉
    const resetCreateForm = () => {
        clearFormDraft(draftStorageKey);
        draftNotifiedKeyRef.current = null;
        draftBaselineRef.current = null;
        draftTaskRef.current = null;
        setDraftTask(null);
        setAssigneeSearchInput('');
    };

    const startTitleEdit = (item: WorkItem) => {
        if (requirementTerminated || isReviewWorkItem(item)) return;
        notifyRequirementDetailEditStart();
        closeTaskEditors();
        setEditingTitleItemId(item.id);
        setTitleDraft({ title: item.title || '' });
    };

    const cancelTitleEdit = () => {
        setEditingTitleItemId(null);
        setTitleDraft(null);
    };

    const startScheduleEdit = (item: WorkItem) => {
        if (requirementTerminated || isReviewWorkItem(item)) return;
        notifyRequirementDetailEditStart();
        closeTaskEditors();
        setEditingScheduleItemId(item.id);
        setScheduleDraft({
            plannedStartAt: formatDateForDraft(item.plannedStartAt),
            plannedEndAt: formatDateForDraft(item.plannedEndAt),
        });
    };

    const cancelScheduleEdit = () => {
        setEditingScheduleItemId(null);
        setScheduleDraft(null);
    };

    const startAssigneeEdit = (item: WorkItem) => {
        if (requirementTerminated || isReviewWorkItem(item)) return;
        notifyRequirementDetailEditStart();
        closeTaskEditors();
        setEditingAssigneeItemId(item.id);
        setAssigneeDraft({
            assigneeUserId: item.assigneeUserId,
            assigneeName: item.assigneeName,
            assigneeUserKey: item.assigneeUserKey,
        });
        setAssigneeSearchInput('');
    };

    const cancelAssigneeEdit = () => {
        setEditingAssigneeItemId(null);
        setAssigneeDraft(null);
        setAssigneeSearchInput('');
    };

    const handleCompleteNode = async (cardId: string) => {
        if (!onCompleteNode) return;
        await onCompleteNode(cardId);
    };

    const handleCompleteTask = async (item: WorkItem) => {
        if (completingItemId) return;
        if (requirementTerminated) {
            taskNotification.warning(`${frozenReason}，无法操作任务状态`);
            return;
        }
        const flowBlockReason = taskFlowBlockReason(item, req);
        if (flowBlockReason) {
            if (item.developmentFollowup) taskNotification.warning(flowBlockReason);
            return;
        }
        if (isQualityReviewWorkItem(item)) {
            const toggleState = resolveTaskStatusToggleState(item, currentUserId, spaceId, currentUserAdminSpaceIds, currentUserIsSuperAdmin);
            if (!toggleState.canToggle) {
                taskNotification.warning(toggleState.reason);
                return;
            }
            setCompletingItemId(item.id);
            try {
                const detail = await fetchRequirementQualityReview(item.id);
                if (detail.status === 'waiting_ai') {
                    taskNotification.info('质量审查进行中，请稍候');
                    return;
                }
                if (detail.status === 'passed') {
                    taskNotification.info('质量审查已完成');
                    return;
                }
                const candidates: QualityReviewMaterialCandidate[] = (detail.candidates ?? []).map((row) => ({
                    artifactId: row.artifactId,
                    title: row.title || row.fileName,
                    kind: row.kind === 'link' ? 'link' : 'md',
                    category: row.category || 'PRD',
                    isFinal: true,
                }));
                if (!detail.needsArtifactSelection || candidates.length === 0) {
                    taskNotification.warning('暂无可审查的 MD 或 Lark 文档，请先在来源任务文档区准备产物');
                    return;
                }
                setPendingQualityMaterialSelect({
                    reviewWorkItemId: item.id,
                    candidates,
                });
            } catch (error) {
                const msg = error instanceof Error ? error.message : '质量审查状态加载失败';
                taskNotification.error(msg);
            } finally {
                setCompletingItemId(null);
            }
            return;
        }
        if (isReviewWorkItem(item)) return;
        const toggleState = resolveTaskStatusToggleState(item, currentUserId, spaceId, currentUserAdminSpaceIds, currentUserIsSuperAdmin);
        if (!toggleState.canToggle) {
            taskNotification.warning(toggleState.reason);
            return;
        }
        const isCancellingComplete = item.status === 'completed';
        const cardId = itemCardId(item);
        const nodeItems = allItems.filter((row) => {
            if (isReviewWorkItem(row)) return false;
            if (item.requirementNodeId && row.requirementNodeId === item.requirementNodeId) return true;
            return itemCardId(row) === cardId;
        });
        const taskManagedNode = item.developmentFollowup || Boolean(regional && cardId.startsWith('rg_'));
        const shouldCompleteNode = !taskManagedNode && requirementStatus !== 'completed' && !isCancellingComplete && nodeItems.length > 0 && nodeItems.every((row) => (
            row.id === item.id || row.status === 'completed'
        ));

        if (isCancellingComplete) {
            setCompletingItemId(item.id);
            try {
                await patchWorkItem.mutateAsync({
                    id: item.id,
                    patch: { status: await taskStatusAfterCancellingCompletion(item.id) },
                });
                taskNotification.success('已取消完成');
                if (editingTitleItemId === item.id) cancelTitleEdit();
                if (editingScheduleItemId === item.id) cancelScheduleEdit();
                if (editingAssigneeItemId === item.id) cancelAssigneeEdit();
            } catch (error) {
                const msg = error instanceof Error ? error.message : '取消完成失败';
                taskNotification.error(msg);
            } finally {
                setCompletingItemId(null);
            }
            return;
        }

        setCompletingItemId(item.id);
        try {
            if (!isQuickOptimizationAcceptanceCompletionWorkItem(item, req) && !['review', 'bug'].includes(item.workItemType || '') && await requiresWorkflowCompletion(item.id)) {
                onOpenCard(cardId, item.id, { workflowCompletion: true });
                return;
            }
        } catch (error) {
            taskNotification.error(error instanceof Error ? error.message : 'Workflow 状态检查失败，请重试');
            return;
        } finally { setCompletingItemId(null); }

        const isTestVerificationTask = item.nodeCode?.toLowerCase().startsWith('test') || item.nodeTitle?.trim() === '测试验证';
        const hasSecurityAcceptanceTag = req.tags?.some((tag) => tag.code === 'security_acceptance' || tag.name === '安全验收') ?? false;
        const sharedSecurityAcceptanceInfo = req.securityAcceptanceInfo?.trim() ?? '';

        if (isQuickOptimizationAcceptanceCompletionWorkItem(item, req)) {
            const payload = { item, description: '是否确认完成任务？', needAutoFinalize: false, latestArtifactId: '', cardId, shouldCompleteNode };
            if (hasSecurityAcceptanceTag) {
                setSecurityAcceptanceRequired(true);
                setSecurityAcceptanceInfo(sharedSecurityAcceptanceInfo);
                setPendingCompleteTask(payload);
            } else {
                await runCompleteTask(payload);
            }
            return;
        }

        if (!isQuickOptimizationRequirement(req) && isAcceptanceWorkItem(item, req)) {
            let canComplete = false;
            try {
                const report = await fetchAcceptanceReport(item.id);
                canComplete = report.canCompleteWithoutReport === true || hasSubmittedAcceptanceReport(report);
            } catch {
                taskNotification.error('验收报告查询失败，请刷新后重试');
                return;
            }
            if (!canComplete) {
                setPendingAcceptanceReportWorkItem(item);
                return;
            }
            await runCompleteTask({ item, description: '', needAutoFinalize: false, latestArtifactId: '', cardId, shouldCompleteNode });
            return;
        }

        if (item.taskKind === 'operation' && !isTestVerificationTask) {
            await runCompleteTask({ item, description: '', needAutoFinalize: false, latestArtifactId: '', cardId, shouldCompleteNode });
            return;
        }
        if (item.taskKind === 'operation') {
            setSecurityAcceptanceRequired(hasSecurityAcceptanceTag);
            setSecurityAcceptanceInfo(hasSecurityAcceptanceTag ? sharedSecurityAcceptanceInfo : '');
            setPendingCompleteTask({ item, description: '是否确认完成任务？', needAutoFinalize: false, latestArtifactId: '', cardId, shouldCompleteNode });
            return;
        }

        // 先按 workItemId 拉一次产物列表，决定二次确认弹窗文案 + 是否需要自动标终稿
        let artifacts: Awaited<ReturnType<typeof fetchRequirementArtifacts>>['artifacts'] = [];
        try {
            const res = await fetchRequirementArtifacts(reqId, { workItemId: item.id });
            artifacts = res.artifacts ?? [];
        } catch (error) {
            const msg = error instanceof Error ? error.message : '产物列表加载失败';
            taskNotification.error(msg);
            return;
        }

        const hasAny = artifacts.length > 0;
        const hasFinal = artifacts.some((a) => String(a.artifact_type ?? '').toUpperCase() === 'FINAL');
        const needAutoFinalize = requirementStatus !== 'completed' && hasAny && !hasFinal;
        // 按 updatedAt 倒序挑最新一条作为"默认最终稿"
        const latest = needAutoFinalize
            ? [...artifacts].sort((a, b) => (b.updatedAt ?? 0) - (a.updatedAt ?? 0))[0]
            : undefined;
        const latestArtifactId = (latest?.artifactId ?? latest?.id ?? '').trim();
        const latestArtifactName = (latest?.name ?? latest?.fileName ?? '').trim();

        const content = requirementStatus === 'completed'
            ? '当前需求已完成，是否确认完成此任务？'
            : !hasAny
                ? '当前任务无任何产物，是否确认直接完成？'
                : hasFinal
                    ? '是否确认完成任务？'
                    : `当前任务未标记最终稿，默认以最新产出${latestArtifactName ? `「${latestArtifactName}」` : ''}作为最终稿，是否确认完成任务？`;

        const payload: PendingCompleteTask = {
            item,
            description: content,
            anchorToStatus: !hasAny && requirementStatus !== 'completed',
            needAutoFinalize,
            latestArtifactId,
            cardId,
            shouldCompleteNode,
        };

        setSecurityAcceptanceRequired(isTestVerificationTask && hasSecurityAcceptanceTag);
        setSecurityAcceptanceInfo(isTestVerificationTask && hasSecurityAcceptanceTag ? sharedSecurityAcceptanceInfo : '');

        setPendingCompleteTask(payload);
    };

    const completeTaskConfirmLoading = patchWorkItem.isPending || finalizeArtifact.isPending || qualityStartLoading;
    const taskPanelRef = useRef<HTMLDivElement>(null);
    const urgeIntentKey = useRef('');
    useEffect(() => {
        const workItemId = initialCompleteWorkItemId || searchParams.get('workItemId')?.trim() || '';
        const intent = initialCompleteWorkItemId ? 'complete' : searchParams.get('intent');
        // A consumed intent must not suppress a later explicit click from the
        // floating message center while this requirement page remains mounted.
        if (!intent) {
            urgeIntentKey.current = '';
            return;
        }
        if (!workItemId || workItemsQuery.isLoading) return;
        const item = allItems.find((row) => row.id === workItemId);
        const action = resolveTaskRemindIntent({
            intent,
            found: Boolean(item),
            status: item?.status,
            completesWithoutConfirm: item?.taskKind === 'operation' && !(item.nodeCode?.toLowerCase().startsWith('test') || item.nodeTitle?.trim() === '测试验证'),
        });
        if (action === 'ignore' || !item) return;
        const key = `${workItemId}:${intent}:${searchParams.get('urge') || ''}`;
        if (urgeIntentKey.current === key) return;
        if (action === 'open') {
            urgeIntentKey.current = key;
            navigate(buildRequirementWorkItemExecutionPath(req.id, item.id, {
                searchParams: {
                    spaceId: searchParams.get('spaceId') || undefined,
                    cardId: resolveWorkItemFlowNodeId(item) || undefined,
                    urge: searchParams.get('urge') || undefined,
                },
            }));
            return;
        }
        const row = taskPanelRef.current?.querySelector(`[data-task-work-item-id="${CSS.escape(workItemId)}"]`);
        if (!row) {
            setShowAll(true);
            return;
        }
        urgeIntentKey.current = key;
        if (action === 'confirm') void handleCompleteTask(item);
        row.scrollIntoView({ block: 'center' });
        // Drawer completion is local: never mutate the background page's URL.
        if (initialCompleteWorkItemId) return;
        const next = new URLSearchParams(searchParams);
        next.delete('intent');
        setSearchParams(next, { replace: true });
    }, [allItems, initialCompleteWorkItemId, navigate, req.id, searchParams, setSearchParams, workItemsQuery.isLoading]);

    const runCompleteTask = async (payload: PendingCompleteTask) => {
        const {
            item,
            needAutoFinalize,
            latestArtifactId,
            cardId,
            shouldCompleteNode,
        } = payload;
        setCompletingItemId(item.id);
        try {
            if (needAutoFinalize) {
                if (!latestArtifactId) {
                    taskNotification.warning('未找到可作为最终稿的产物 artifact id');
                    return;
                }
                await finalizeArtifact.mutateAsync({ artifactId: latestArtifactId, cardId });
            }
            const isTestVerificationTask = item.nodeCode?.toLowerCase().startsWith('test') || item.nodeTitle?.trim() === '测试验证';
            await patchWorkItem.mutateAsync({
                id: item.id,
                patch: {
                    status: 'completed',
                    ...(isTestVerificationTask ? {
                        security_acceptance_required: securityAcceptanceRequired,
                        security_acceptance_info: securityAcceptanceInfo,
                    } : {}),
                },
            });
            taskNotification.success('任务已完成');
            if (editingTitleItemId === item.id) cancelTitleEdit();
            if (editingScheduleItemId === item.id) cancelScheduleEdit();
            if (editingAssigneeItemId === item.id) cancelAssigneeEdit();
            if (shouldCompleteNode && cardId) {
                await handleCompleteNode(cardId);
            }
            setPendingCompleteTask(null);
        } catch (error) {
            const msg = error instanceof Error ? error.message : '任务完成失败';
            taskNotification.error(msg);
        } finally {
            setCompletingItemId(null);
        }
    };

    const handleConfirmCompleteTask = async () => {
        if (!pendingCompleteTask) return;
        await runCompleteTask(pendingCompleteTask);
    };

    const handleConfirmQualityMaterial = async (artifactId: string) => {
        if (!pendingQualityMaterialSelect) return;
        const { reviewWorkItemId, candidates } = pendingQualityMaterialSelect;
        const selected = candidates.find((row) => row.artifactId === artifactId);
        if (!selected) {
            taskNotification.warning('请选择要审查的物料');
            return;
        }
        setQualityStartLoading(true);
        setCompletingItemId(reviewWorkItemId);
        try {
            await startRequirementQualityReview(reviewWorkItemId, artifactId);
            setPendingQualityMaterialSelect(null);
            taskNotification.success('已提交质量审查');
            await Promise.all([
                queryClient.invalidateQueries({ queryKey: requirementQualityReviewQueryKey(reviewWorkItemId) }),
                queryClient.invalidateQueries({ queryKey: ['work-items'] }),
                queryClient.invalidateQueries({ queryKey: ['work-item', reviewWorkItemId] }),
            ]);
        } catch (error) {
            const msg = error instanceof Error ? error.message : '提交质量审查失败';
            taskNotification.error(msg);
        } finally {
            setQualityStartLoading(false);
            setCompletingItemId(null);
        }
    };

    const handleDeleteTask = (item: WorkItem) => {
        if (requirementTerminated || isReviewWorkItem(item) || isAcceptanceWorkItem(item, req)) return;
        setPendingDeleteTask(item);
    };

    const handleConfirmDeleteTask = async () => {
        if (requirementTerminated) return;
        if (!pendingDeleteTask) return;
        const item = pendingDeleteTask;
        try {
            await deleteWorkItem.mutateAsync({
                id: item.id,
                requirementId: item.requirementId || reqId,
            });
            if (editingTitleItemId === item.id) cancelTitleEdit();
            if (editingScheduleItemId === item.id) cancelScheduleEdit();
            if (editingAssigneeItemId === item.id) cancelAssigneeEdit();
            taskNotification.success('任务已删除');
            setPendingDeleteTask(null);
        } catch (error: unknown) {
            const msg = error instanceof Error ? error.message : '删除任务失败';
            taskNotification.error(msg);
        }
    };

    const addInlineTask = (prefillCurrentUser = false) => {
        if (createDisabledReason) {
            taskNotification.warning(createDisabledReason);
            return;
        }
        notifyRequirementDetailEditStart();
        closeTaskEditors();
        const restored = readFormDraft<unknown>(draftStorageKey);
        if (isInlineTaskDraftSnapshot(restored)) {
            draftBaselineRef.current = null;
            setDraftTask(fromInlineTaskDraftSnapshot(restored, `draft-${Date.now()}`));
            draftNotifiedKeyRef.current = draftStorageKey;
            taskNotification.info('已恢复上次未提交的任务内容');
            return;
        }
        const created = createInlineTaskDraft({
            draftId: `draft-${Date.now()}`,
            prefillPreferredAssignee: prefillCurrentUser,
            preferredAssignee: currentUser
                ? {
                    assigneeUserId: currentUser.userId,
                    assigneeName: currentUser.username,
                    assigneeUserKey: currentUser.user_key,
                    assigneeAvatarUrl: currentUser.avatarUrl,
                }
                : undefined,
        });
        // 记下初始值：预填了负责人的空行不算「填过」，不该被存成草稿
        draftBaselineRef.current = toInlineTaskDraftSnapshot(created);
        setDraftTask(created);
    };

    const handleCreateTask = async () => {
        if (requirementTerminated) return;
        if (!draftTask) return;
        if (!selectedCardDetailQuery.data || selectedCardDetailQuery.isFetching) {
            taskNotification.warning('节点信息加载中，请稍后保存');
            return;
        }
        const payloadResult = buildInlineTaskCreatePayload({
            reqId,
            nodeId: currentNodeId,
            draft: draftTask,
            interactionType: newTaskInteractionType,
        });
        if (!payloadResult.ok) {
            taskNotification.warning(
                !currentNodeId && selectedCardDetailQuery.isFetching
                    ? '节点信息加载中，请稍后保存'
                    : payloadResult.message,
            );
            return;
        }
        try {
            if (regional && isRegionalSingleDateNode(selectedCardId)) delete payloadResult.payload.estimate_days;
            await createWorkItem.mutateAsync(payloadResult.payload);
            taskNotification.success('任务已新增');
            resetCreateForm();
        } catch (error) {
            const msg = error instanceof Error ? error.message : '新增任务失败';
            taskNotification.error(msg);
        }
    };

    const handleSaveTitle = async () => {
        if (requirementTerminated) return;
        if (!editingTitleItemId || !titleDraft) return;
        const payload = buildWorkItemTitlePatchPayload(titleDraft);
        if (!('title' in payload)) {
            taskNotification.warning(payload.message);
            return;
        }
        try {
            await patchWorkItem.mutateAsync({
                id: editingTitleItemId,
                patch: payload,
            });
            taskNotification.success('名称已更新');
            cancelTitleEdit();
        } catch (error) {
            const msg = error instanceof Error ? error.message : '名称更新失败';
            taskNotification.error(msg);
        }
    };

    const handleCommitSchedule = async (item: WorkItem, draft: ScheduleDraft) => {
        if (requirementTerminated || isReviewWorkItem(item)) return;
        const payload = buildWorkItemSchedulePatchPayload({ ...draft, estimateDays: item.estimateDays });
        if (!('planned_start_at' in payload)) {
            taskNotification.warning(payload.message);
            return;
        }
        if (regional && isRegionalSingleDateNode(resolveWorkItemFlowNodeId(item))) delete payload.estimate_days;
        try {
            await patchWorkItem.mutateAsync({
                id: item.id,
                patch: payload,
            });
            taskNotification.success('排期已更新');
            cancelScheduleEdit();
        } catch (error) {
            const msg = error instanceof Error ? error.message : '排期更新失败';
            taskNotification.error(msg);
        }
    };

    const handleCommitAssignee = async (item: WorkItem, draft: AssigneeDraft) => {
        if (requirementTerminated || isReviewWorkItem(item)) return;
        const payload = buildWorkItemAssigneePatchPayload(draft);
        if (!('assignee_user_id' in payload)) {
            taskNotification.warning(payload.message);
            return;
        }
        try {
            await patchWorkItem.mutateAsync({
                id: item.id,
                patch: payload,
            });
            taskNotification.success('负责人已更新');
            cancelAssigneeEdit();
        } catch (error) {
            const msg = error instanceof Error ? error.message : '负责人更新失败';
            taskNotification.error(msg);
        }
    };

    const handleNodeMenuClick = async ({ key }: { key: string }) => {
        if (selectedReviewType) {
            taskNotification.warning('AI 审查节点由系统管理，无法执行节点操作');
            return;
        }
        if (!selectedCardId) {
            taskNotification.warning('请选择节点');
            return;
        }
        if (key === 'schedule-gantt') {
            setScheduleGanttDrawerOpen(true);
            return;
        }
        if (key === 'complete') {
            if (taskManagedCompletion) return;
            if (completeNodeDisabledReason) {
                taskNotification.warning(completeNodeDisabledReason);
                return;
            }
            await handleCompleteNode(selectedCardId);
            void selectedCardDetailQuery.refetch();
            return;
        }
        if (key === 'rollback') {
            if (rollbackNodeDisabledReason) {
                taskNotification.warning(rollbackNodeDisabledReason);
                return;
            }
            onRollbackNode?.(selectedCardId);
            void selectedCardDetailQuery.refetch();
        }
    };

    const completingTestTask = pendingCompleteTask && (pendingCompleteTask.item.nodeCode?.toLowerCase().startsWith('test') || pendingCompleteTask.item.nodeTitle?.trim() === '测试验证');
    const completionDisabled = Boolean(completingTestTask && securityAcceptanceRequired && !securityAcceptanceInfo.trim());
    const completionContent = completingTestTask ? (
        <div className="flex flex-col gap-4">
            <p className="m-0 text-[14px] leading-5 text-[var(--color-text-text-primary,var(--app-text))]">{pendingCompleteTask.description}</p>
            <div className="flex flex-wrap items-center gap-x-5 gap-y-2 text-[14px]">
                <span className="font-medium">是否需要安全验收 <span className="text-[var(--color-function-error,#f04438)]">*</span></span>
                <div className="flex items-center gap-5">
                    <label className="flex cursor-pointer items-center gap-2"><input type="radio" checked={securityAcceptanceRequired} onChange={() => setSecurityAcceptanceRequired(true)} />是</label>
                    <label className="flex cursor-pointer items-center gap-2"><input type="radio" checked={!securityAcceptanceRequired} onChange={() => setSecurityAcceptanceRequired(false)} />否</label>
                </div>
                {req.tags?.some((tag) => tag.code === 'security_acceptance' || tag.name === '安全验收') && !securityAcceptanceRequired ? <span className="text-[12px] leading-4 text-[var(--color-text-text-secondary,var(--app-text-muted))]">当前需求原本需要安全验收，选择否后将同步去除安全验收标签</span> : null}
            </div>
            {securityAcceptanceRequired ? <div className="flex flex-col gap-2"><label htmlFor="security-acceptance-info" className="text-[14px] font-medium">安全验收信息</label><GateTextarea id="security-acceptance-info" value={securityAcceptanceInfo} onChange={(event) => setSecurityAcceptanceInfo(event.currentTarget.value)} placeholder="填写测试地址、账号、仓库分支、接口文档等验收所需信息" minRows={5} resize="vertical" /></div> : null}
        </div>
    ) : pendingCompleteTask?.description;

    return (
        <div ref={taskPanelRef} className="requirement-collapsible-section flex flex-col" data-tour="tour-task-management">
            <div className="requirement-section-header flex min-h-8 flex-wrap items-center gap-4">
                <div className="flex min-w-0 flex-1 flex-wrap items-center gap-x-4 gap-y-2">
                    <SectionHeaderTitle
                        title={flow ? '排期' : '任务'}
                        collapsed={collapsed}
                        label={flow ? '排期板块' : '任务板块'}
                        onToggleCollapse={() => setCollapsed((value) => !value)}
                    />
                    {titleExtra}
                </div>
                <div className="flex shrink-0 items-center gap-2">
                    <RequirementSectionActionButton
                        title={showAll ? '切换到当前节点' : '切换到全部任务'}
                        active={showAll}
                        disabled={!selectedCardId}
                        onClick={() => {
                            taskGrouping.apply('group', showAll ? [] : ['workflow_node']);
                            if (!showAll) resetCreateForm();
                            setShowAll((value) => !value);
                        }}
                    >
                        <RequirementExpandAllIcon />
                    </RequirementSectionActionButton>
                    <PopupMenu
                        disabled={!selectedCardId || Boolean(selectedReviewType)}
                        onOpenChange={(open) => {
                            if (open) notifyRequirementDetailEditStart();
                        }}
                    >
                        <PopupMenu.Trigger>
                            <span>
                                <RequirementSectionActionButton
                                    title={selectedReviewType ? 'AI 审查节点由系统管理' : '更多操作'}
                                    disabled={!selectedCardId || Boolean(selectedReviewType)}
                                >
                                    <RequirementMoreActionsIcon size={16} />
                                </RequirementSectionActionButton>
                            </span>
                        </PopupMenu.Trigger>
                        <PopupMenu.Content
                            align="end"
                            size="sm"
                            classNames={{ icon: 'flex size-[14px] shrink-0 items-center justify-center leading-none' }}
                            menu={[
                                {
                                    key: 'schedule-gantt',
                                    label: '需求排期甘特图',
                                    icon: <RequirementScheduleGanttIcon size={14} className="block" />,
                                    onClick: () => { void handleNodeMenuClick({ key: 'schedule-gantt' }); },
                                },
                                ...(taskManagedCompletion ? [] : [{
                                    key: 'complete',
                                    label: '完成节点',
                                    icon: <CheckCircleOutlined aria-hidden />,
                                    disabled: Boolean(completeNodeDisabledReason),
                                    onClick: () => { void handleNodeMenuClick({ key: 'complete' }); },
                                }]),
                                {
                                    key: 'rollback',
                                    label: '回滚节点',
                                    icon: <RollbackOutlined aria-hidden />,
                                    disabled: Boolean(rollbackNodeDisabledReason),
                                    onClick: () => { void handleNodeMenuClick({ key: 'rollback' }); },
                                },
                            ]}
                        />
                    </PopupMenu>
                </div>
            </div>

            <CollapsibleSectionBody collapsed={collapsed}>
                <div className="min-w-0">
                    {flow?.(showAll)}
                    <RequirementTaskTransition selectionKey={showAll ? 'all' : selectedCardId || 'none'}>
                    {showCurrentUserCreatePrompt && !draftTask && !requirementTerminated ? (
                        <div className="mb-4 flex items-center justify-between gap-3 rounded-xl bg-[var(--app-accent-soft)] px-4 py-3">
                            <span className="text-[13px] text-[var(--app-text-secondary)]">
                                当前用户在“需求文档生成”节点下暂无负责任务
                            </span>
                            <button
                                type="button"
                                className="rounded-full bg-[var(--app-accent)] px-4 py-2 text-[13px] font-medium text-white"
                                onClick={() => addInlineTask(true)}
                            >
                                创建任务
                            </button>
                        </div>
                    ) : null}

                    {selectionPending || workItemsQuery.isLoading ? (
                        <TaskRowsSkeleton />
                    ) : workItemsQuery.isError ? (
                        <div className="rounded-xl bg-[var(--app-status-terminated-bg)] px-4 py-6 text-center text-[13px] text-[var(--app-status-terminated-text)]">
                            任务管理加载失败
                        </div>
                    ) : !hasVisibleRows ? (
                        <EmptyState variant="compact" className="h-8 px-2" label={showAll ? '暂无任务' : '当前节点暂无任务'} />
                    ) : (
                        <div className="flex min-w-0 flex-col gap-2">
                            <RequirementTaskGroups key={reqId} items={visibleItems} nodes={taskGroupNodes} grouped={showAll} renderItem={(item) => (
                                <TaskRow
                                    key={item.id}
                                    item={item}
                                    requirement={req}
                                    currentRequirementId={reqId}
                                    currentUserId={currentUserId}
                                    spaceId={spaceId}
                                    adminSpaceIds={currentUserAdminSpaceIds}
                                    isSuperAdmin={currentUserIsSuperAdmin}
                                    editingTitle={editingTitleItemId === item.id}
                                    titleDraft={editingTitleItemId === item.id ? titleDraft : null}
                                    titleSaving={patchWorkItem.isPending && editingTitleItemId === item.id}
                                    editingSchedule={editingScheduleItemId === item.id}
                                    scheduleDraft={editingScheduleItemId === item.id ? scheduleDraft : null}
                                    scheduleSaving={patchWorkItem.isPending && editingScheduleItemId === item.id}
                                    editingAssignee={editingAssigneeItemId === item.id}
                                    assigneeDraft={editingAssigneeItemId === item.id ? assigneeDraft : null}
                                    assigneeOptions={assigneeOptions}
                                    assigneeSelectLoading={assigneeSelectLoading}
                                    assigneeSaving={patchWorkItem.isPending && editingAssigneeItemId === item.id}
                                    completing={completingItemId === item.id}
                                    deleting={deleteWorkItem.isPending && deleteWorkItem.variables?.id === item.id}
                                    requirementTerminated={requirementTerminated}
                                    minimumTask={regional && allItems.filter(other => other.requirementNodeId === item.requirementNodeId).length <= 1}
                                    onStartTitleEdit={startTitleEdit}
                                    onChangeTitleDraft={(patch) => setTitleDraft((prev) => (prev ? { ...prev, ...patch } : prev))}
                                    onSaveTitle={() => { void handleSaveTitle(); }}
                                    onCancelTitleEdit={cancelTitleEdit}
                                    onStartScheduleEdit={startScheduleEdit}
                                    onChangeScheduleDraft={(patch) => setScheduleDraft((prev) => (prev ? { ...prev, ...patch } : prev))}
                                    onCommitSchedule={(target, draft) => { void handleCommitSchedule(target, draft); }}
                                    onCancelScheduleEdit={cancelScheduleEdit}
                                    onStartAssigneeEdit={startAssigneeEdit}
                                    onAssigneeSearch={setAssigneeSearchInput}
                                    onCommitAssignee={(target, draft) => { void handleCommitAssignee(target, draft); }}
                                    onCancelAssigneeEdit={cancelAssigneeEdit}
                                    completionPrompt={pendingCompleteTask?.anchorToStatus && pendingCompleteTask.item.id === item.id ? {
                                        content: completionContent,
                                        busy: completeTaskConfirmLoading || completingItemId === item.id,
                                        confirmDisabled: completionDisabled,
                                        dismiss: () => setPendingCompleteTask(null),
                                        confirm: () => { void handleConfirmCompleteTask(); },
                                    } : undefined}
                                    onCompleteTask={(target) => { void handleCompleteTask(target); }}
                                    onDelete={(target) => { void handleDeleteTask(target); }}
                                    canDeleteAnyTask={canDeleteAnyTask}
                                    onOpenCard={onOpenCard}
                                    onOpenRequirement={onOpenRequirement ?? (() => undefined)}
                                    urged={taskUrges.ids.has(item.id)}
                                    urgePending={taskUrges.pendingId === item.id}
                                    onUrge={taskUrges.urge}
                                />
                            )} />
                            {draftTask && !showAll ? (
                                <TaskEditRow
                                    draft={draftTask}
                                    currentRequirementId={reqId}
                                    interactionType={newTaskInteractionType}
                                    singleDate={regional && isRegionalSingleDateNode(selectedCardId)}
                                    assigneeOptions={assigneeOptions}
                                    assigneeSelectLoading={assigneeSelectLoading}
                                    saving={createWorkItem.isPending}
                                    onChange={(patch) => setDraftTask((prev) => {
                                        if (!prev) return prev;
                                        const next = { ...prev, ...patch };
                                        persistDraftTask(next);
                                        return next;
                                    })}
                                    onAssigneeSearch={setAssigneeSearchInput}
                                    onSave={() => { void handleCreateTask(); }}
                                    onCancel={resetCreateForm}
                                    onOpenRequirement={onOpenRequirement ?? (() => undefined)}
                                />
                            ) : null}
                        </div>
                    )}
                    </RequirementTaskTransition>
                    {!selectionPending && !showAll && !regionalStartSelected ? (
                        <div className="requirement-task-footer">
                            <button type="button" className="requirement-task-add"
                                aria-label="新建任务" title={createDisabledReason || '新建任务'}
                                disabled={Boolean(createDisabledReason)} onClick={() => addInlineTask(false)}>
                                <span className="requirement-task-add-icon" aria-hidden="true">
                                    <svg width="14" height="14" viewBox="0 0 14 14" fill="none"><path d="M7 2v10M2 7h10" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" /></svg>
                                </span>
                                <span>新建任务</span>
                            </button>
                        </div>
                    ) : null}
                </div>
            </CollapsibleSectionBody>

            <RequirementConfirmDialogV5
                open={pendingDeleteTask !== null}
                onOpenChange={(open) => {
                    if (!open && !deleteWorkItem.isPending) setPendingDeleteTask(null);
                }}
                title="确认删除任务"
                description={`确认删除「${pendingDeleteTask?.title || '该任务'}」？删除后不可恢复。`}
                confirmText="删除"
                cancelText="取消"
                loading={deleteWorkItem.isPending}
                onConfirm={() => void handleConfirmDeleteTask()}
                zIndex={REQUIREMENT_DETAIL_MODAL_Z_INDEX}
            />
            <RequirementConfirmDialogV5
                open={pendingCompleteTask !== null && !pendingCompleteTask.anchorToStatus}
                onOpenChange={(open) => {
                    if (!open && !completeTaskConfirmLoading) setPendingCompleteTask(null);
                }}
                title="确认完成任务"
                description={completionContent}
                confirmText="确认完成"
                cancelText="取消"
                loading={completeTaskConfirmLoading}
                confirmDisabled={completionDisabled}
                onConfirm={() => void handleConfirmCompleteTask()}
                zIndex={REQUIREMENT_DETAIL_MODAL_Z_INDEX}
            />
            <QualityReviewMaterialSelectDialog
                open={pendingQualityMaterialSelect !== null}
                candidates={pendingQualityMaterialSelect?.candidates ?? []}
                loading={completeTaskConfirmLoading}
                zIndex={REQUIREMENT_DETAIL_MODAL_Z_INDEX}
                onOpenChange={(open) => {
                    if (!open && !completeTaskConfirmLoading) setPendingQualityMaterialSelect(null);
                }}
                onConfirm={(artifactId) => { void handleConfirmQualityMaterial(artifactId); }}
            />
            <RequirementConfirmDialogV5
                open={pendingAcceptanceReportWorkItem !== null}
                onOpenChange={(open) => {
                    if (!open) setPendingAcceptanceReportWorkItem(null);
                }}
                title="确认完成任务"
                description="请先完成验收报告"
                confirmText="去填写"
                cancelText="取消"
                onConfirm={() => {
                    const item = pendingAcceptanceReportWorkItem;
                    if (!item) return;
                    setPendingAcceptanceReportWorkItem(null);
                    onOpenCard(itemCardId(item), item.id);
                }}
                zIndex={REQUIREMENT_DETAIL_MODAL_Z_INDEX}
            />
            <RightDrawer
                open={scheduleGanttDrawerOpen}
                onOpenChange={setScheduleGanttDrawerOpen}
                width="min(max(960px, 72vw), calc(100vw - 24px))"
                dataNodeId="requirement-schedule-drawer"
                zIndex={REQUIREMENT_DETAIL_MODAL_Z_INDEX + 2}
            >
                {({ close }) => (
                    <div className="requirement-schedule-drawer">
                        <div className="requirement-schedule-drawer-header">
                            <div className="requirement-schedule-drawer-heading">
                                <h2>需求排期甘特图</h2>
                                {req.title ? <p title={req.title}>{req.title}</p> : null}
                            </div>
                            <div className="flex shrink-0 items-center gap-3">
                                <Tabs
                                    type="capsules"
                                    size="sm"
                                    className="requirement-schedule-drawer-scale"
                                    value={scheduleGanttScale}
                                    onChange={(value) => {
                                        if (value === 'day' || value === 'week' || value === 'month') setScheduleGanttScale(value);
                                    }}
                                >
                                    <Tabs.List aria-label="时间刻度">
                                        <Tabs.Tab value="day">日</Tabs.Tab>
                                        <Tabs.Tab value="week">周</Tabs.Tab>
                                        <Tabs.Tab value="month">月</Tabs.Tab>
                                    </Tabs.List>
                                </Tabs>
                                <button
                                    type="button"
                                    className="requirement-schedule-drawer-close"
                                    aria-label="关闭"
                                    onClick={close}
                                >
                                    <CloseOutlined />
                                </button>
                            </div>
                        </div>
                        <div className="requirement-schedule-drawer-body">
                            <Suspense
                                fallback={<GanttSkeleton />}
                            >
                                <RequirementSchedulePanel
                                    req={req}
                                    selectedCardId={selectedCardId}
                                    enabled={scheduleGanttDrawerOpen}
                                    fillContainer
                                    className="requirement-schedule-drawer-panel"
                                    ganttScale={scheduleGanttScale}
                                    dialogZIndex={REQUIREMENT_DETAIL_MODAL_Z_INDEX + 4}
                                />
                            </Suspense>
                        </div>
                    </div>
                )}
            </RightDrawer>
        </div>
    );
}
