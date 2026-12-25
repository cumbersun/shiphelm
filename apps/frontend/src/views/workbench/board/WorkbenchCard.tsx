import { RequirementReviewAiIcon } from '@/views/requirement-lifecycle/RequirementReviewAiIcon';
import { ConcentricRing as GateLoading } from '@/ui/ConcentricRing';
import { memo, useEffect, useRef, useState, type MouseEvent as ReactMouseEvent, type ReactNode } from 'react';
import { useDebounce } from 'ahooks';
import dayjs from 'dayjs';
import { UserRound } from 'lucide-react';
import { Avatar, Input as GateInput, Select as GateSelect, MultiSelect as GateMultiSelect, type MultiSelectProps, SelectItemCheckIcon, Tooltip, showNotification } from '@gate/gate-ui';
import { DatePickerDesktop, DateRangePickerDesktop, type DatePickerDesktopProps, type DateRangePickerRef } from '@/ui/DatePicker';
import type { BoardAssignee, BoardCard } from '@/api/workbenchApi';
import { useUsersQuery, type LifecycleUser } from '@/api/requirementApi';
import { Tag } from '@/ui/Tag';
import { IconEye, IconMinus } from '@/ui/icons';
import { RequirementDocumentIcon } from '@/views/requirement-lifecycle/RequirementDocumentIcon';
import { SidebarMenuItemIcon } from '@/components/sidebar/SidebarMenuItemIcon';
import { RequirementPriorityIcon } from '@/views/requirement-lifecycle/RequirementFieldValue';
import { BugSeverityIcon } from '@/views/project-space/bugs/bugSidebarShared';
import { useUserPickerOrder } from '@/ui/useUserPickerOrder';
import { taskProgressResultLabels, taskProgressStatusLabel, taskProgressTone } from '@/utils/taskProgressPresentation';
import { bugDiscoveryPhaseLabel } from './workbenchBugPresentation';
import { formatSchedule, isWorkbenchCardOverdue, toDateInput } from './boardModel';
import { serializeWorkItemScheduleDate } from '@/views/requirement-lifecycle/workItemScheduleDate';
import { workbenchCardProgress } from './workbenchProgressPresentation';

function WorkbenchIconTag({ label, tooltip = label, children, preview }: { label: string; tooltip?: string; children: ReactNode; preview: boolean }) {
    const tag = (
        <span role="img" aria-label={tooltip} tabIndex={preview ? undefined : 0} className="workbench-card-chip workbench-card-icon-tag">
            {children}
            <span className="truncate text-[var(--color-text-text-secondary)]">{label}</span>
        </span>
    );
    return preview ? tag : (
        <Tooltip label={tooltip} position="top" events={{ hover: true, focus: true, touch: false }} withinPortal>
            {tag}
        </Tooltip>
    );
}

function WorkbenchCardType({ card, preview = false }: { card: BoardCard; preview?: boolean }) {
    const isBug = card.kind === 'bug';
    const label = isBug ? '缺陷' : card.source === 'independent' ? '临时任务' : '任务';
    const icon = <span role="img" aria-label={label} tabIndex={preview ? undefined : 0}
        className={`ml-1.5 inline-flex size-4 shrink-0 items-center justify-center ${isBug ? 'text-[var(--app-info)]' : 'text-[var(--app-success)]'}`}>
        {isBug ? <SidebarMenuItemIcon itemKey="/project-space/bugs" fallback={null} /> : <RequirementDocumentIcon />}
    </span>;
    return preview ? icon : <Tooltip label={label} position="top" events={{ hover: true, focus: true, touch: false }} withinPortal>{icon}</Tooltip>;
}

function WorkbenchCardIndicators({ card, preview = false }: { card: BoardCard; preview?: boolean }) {
    const priority = card.priority;
    const priorityLabel = priority ? `优先级 ${priority}` : '未设置优先级';
    let priorityIcon;
    if (priority === 'P0' || priority === 'P1' || priority === 'P2' || priority === 'P3') {
        priorityIcon = <RequirementPriorityIcon priority={priority} />;
    } else if (priority === 'P4') {
        priorityIcon = <BugSeverityIcon severity="trivial" />;
    } else {
        priorityIcon = <IconMinus size={16} aria-hidden />;
    }

    return (
        <>
            <WorkbenchIconTag label={priority || '未设置'} tooltip={priorityLabel} preview={preview}>
                {priorityIcon}
            </WorkbenchIconTag>
        </>
    );
}

function WorkbenchBugPhase({ phase, preview = false }: { phase?: string; preview?: boolean }) {
    const label = bugDiscoveryPhaseLabel(phase);
    return (
        <WorkbenchIconTag label={label} tooltip={`发现阶段：${label}`} preview={preview}>
            <IconEye size={14} stroke={1.5} aria-hidden className={phase === 'prod' ? 'text-[var(--color-text-text-error)]' : undefined} />
        </WorkbenchIconTag>
    );
}

function isAIReviewCard(card: BoardCard) {
    return card.kind === 'task' && card.source !== 'independent' && card.workItemType?.trim().toLowerCase() === 'review';
}

function referenceDayForCard(card: BoardCard) {
    if (card.taskType !== 'acceptance') return dayjs().format('YYYY-MM-DD');
    return new Intl.DateTimeFormat('en-CA', {
        timeZone: 'Asia/Shanghai', year: 'numeric', month: '2-digit', day: '2-digit',
    }).format(new Date());
}

function WorkbenchAISchedule() {
    return (
        <Tooltip label="AI节点无需排期" position="top" events={{ hover: true, focus: true, touch: true }}>
            <span tabIndex={0} aria-label="AI节点无需排期" onClick={stop} onPointerDown={stop} className="workbench-card-chip shrink-0 cursor-help gap-1 px-1 leading-[1.3] text-[var(--color-text-text-secondary)] focus-visible:outline focus-visible:outline-2 focus-visible:outline-[var(--color-text-text-primary)]">
                <RequirementReviewAiIcon />
                <span>无需排期</span>
            </span>
        </Tooltip>
    );
}

interface WorkbenchCardProps {
    card: BoardCard;
    users: LifecycleUser[];
    onOpen: (card: BoardCard) => void;
    onTitleChange: (card: BoardCard, title: string) => void;
    onScheduleChange: (card: BoardCard, scheduleStart: string | undefined, scheduleEnd: string | undefined) => Promise<unknown>;
    onAssigneeChange: (card: BoardCard, assignee: BoardAssignee | BoardAssignee[]) => Promise<unknown>;
    onInteractionChange?: (id: string, active: boolean) => void;
    dragging?: boolean;
    preview?: boolean;
    transitioning?: boolean;
    transitionLabel?: string;
    located?: boolean;
    scheduleDropdownPosition?: 'bottom-start' | 'bottom-end';
}

function WorkbenchAssigneeSelect({ multiple, value = [], onChange, ...props }: Omit<MultiSelectProps, 'defaultValue'> & { multiple: boolean }) {
    return multiple
        ? <GateMultiSelect {...props} value={value} onChange={onChange} />
        : <GateSelect {...props} targetComponent={props.targetComponent ? (target) => props.targetComponent!({ ...target, value }) : undefined}
            value={value[0] ?? null} onChange={(id: string | null) => { if (id) onChange?.([id]); }} />;
}

function stop(event: ReactMouseEvent) {
    event.stopPropagation();
}

function scheduleTextClass(schedule: string) {
    return schedule === '设置排期'
        ? 'text-[var(--color-icon-icon-tertiary,#A0A3A7)]'
        : 'text-[var(--color-icon-icon-secondary,#484B51)]';
}

function WorkbenchCalendarIcon() {
    return (
        <svg className="h-[14px] w-[14px] shrink-0 text-[var(--color-icon-icon-tertiary,#A0A3A7)]" viewBox="0 0 14 14" fill="none" aria-hidden="true">
            <path d="M5.19189 2.39152H8.80811V1.47095H9.85856V2.39152H11.6667C11.9566 2.39152 12.1919 2.6268 12.1919 2.91675V11.6667C12.1919 11.9567 11.9566 12.192 11.6667 12.192H2.33333C2.0434 12.192 1.80812 11.9567 1.80811 11.6667V2.91675C1.80811 2.6268 2.04338 2.39152 2.33333 2.39152H4.14144V1.47095H5.19189V2.39152ZM2.85856 11.1415H11.1414V3.44198H9.85856V4.38761H8.80811V3.44198H5.19189V4.38761H4.14144V3.44198H2.85856V11.1415ZM9.33333 9.85864H4.66667V8.80819H9.33333V9.85864Z" fill="currentColor" />
        </svg>
    );
}

function WorkbenchOverdueTag() {
    return (
        <Tag
            variant="status"
            tone="p0"
            className="!h-[14px] !w-[38px] shrink-0 !gap-1 !rounded-[2px] !px-1 !py-0 !text-[10px] !font-normal !leading-[1.3]"
        >
            已超期
        </Tag>
    );
}

function TaskProgressRecommendation({ card }: { card: BoardCard }) {
    const progress = workbenchCardProgress(card);
    if (!progress) return null;
    const invalidBug = card.kind === 'bug' && progress.calculationState !== 'VALID';
    const pendingLabel = progress.calculationState === 'DATA_ERROR' ? '判断信息异常' : '正在更新判断';
    const tone = taskProgressTone(invalidBug ? 'NONE' : progress.urgency);
    const updating = progress.calculationState === 'WAITING_AI_RESULT';
    return (
        <div
            data-testid="task-progress-recommendation"
            className="mx-[6px] flex h-[24px] min-w-0 items-center gap-[8px] rounded-[4px] px-[8px] py-[5px] leading-[1.3]"
            style={{ backgroundColor: tone.stripBackground, color: tone.color }}
            title={invalidBug ? pendingLabel : `${taskProgressResultLabels[progress.resultType] ?? progress.resultType}：${progress.actionText}\n${progress.reasonText}`}
        >
            <span className="flex shrink-0 items-center gap-[4px] text-[11px] font-medium">
                <span aria-hidden className="size-[4px] shrink-0 rounded-full bg-current" />
                {invalidBug ? pendingLabel : taskProgressStatusLabel(progress)}
            </span>
            {!invalidBug ? <span className="min-w-0 truncate text-[10px] text-[var(--color-icon-icon-secondary)]">{progress.actionText || (card.kind === 'task' ? '按计划推进' : '')}</span> : null}
            {updating ? <span className="shrink-0 text-[10px]" aria-label="判断更新中">更新中</span> : null}
        </div>
    );
}

function WorkbenchExecutors({ card }: { card: BoardCard }) {
    const users = [...new Map((card.assignees ?? (card.assignee.id ? [card.assignee] : []))
        .filter(user => user.id).map(user => [user.id, user])).values()];
    return <span className="flex items-center -space-x-[4px]" aria-label={users.length ? `执行人：${users.map(user => user.name).join('、')}` : '暂无执行人'}>
        {users.slice(0, 3).map(user => <Avatar key={user.id} data-executor-id={user.id} src={user.avatarUrl} name={user.name} alt={user.name} size={20} rounded
            className="shrink-0 border-[1.5px] border-solid border-[var(--color-bg-primary)]" />)}
        {users.length > 3 ? <span className="flex size-5 shrink-0 items-center justify-center rounded-full border-[1.5px] border-solid border-[var(--color-bg-primary)] bg-[var(--color-cmpt-bluefunct-bg)] text-[10px] text-[var(--color-text-text-brand)]">+{users.length - 3}</span> : null}
        {!users.length ? <span className="flex size-5 items-center justify-center text-[var(--color-text-text-tertiary)]"><UserRound size={12} /></span> : null}
    </span>;
}

function WorkbenchRecommendationRank({ card }: { card: BoardCard }) {
    const rank = card.recommendationRank;
    if (!rank || rank < 1 || rank > 10) return null;
    return <span aria-label={`推荐处理顺序 ${rank}`} className="absolute right-0 top-0 rounded-bl-[8px] bg-[var(--color-bg-tertiary)] px-[4px] text-[12px] leading-[16px] text-[var(--color-text-text-primary)]">#{rank}</span>;
}

export const WorkbenchCardDragPreview = memo(function WorkbenchCardDragPreview({ card }: { card: BoardCard }) {
    const schedule = formatSchedule(card.scheduleStart, card.scheduleEnd, card.kind === 'task' && card.source !== 'independent' ? card.taskKind : undefined);
    const overdue = !isAIReviewCard(card) && isWorkbenchCardOverdue(card, referenceDayForCard(card));

    return (
        <article
            aria-hidden="true"
            className="workbench-card-drag-preview relative pointer-events-none flex min-h-[74px] flex-col gap-1.5 overflow-hidden rounded-[8px] border border-solid border-[var(--color-text-text-brand,var(--app-accent))] bg-[var(--color-cmpt-bluefunct-bg,#ebf6ff)] px-2 pb-3 pt-2 shadow-[0_4px_14px_rgba(0,0,0,0.08)] [contain:layout_paint_style]"
        >
            <WorkbenchRecommendationRank card={card} />
            {card.kind === 'bug' && card.parentRequirementId && card.parentRequirementTitle ? <div className="h-5 truncate px-1.5 text-[12px] text-[var(--color-text-text-secondary)]" title={card.parentRequirementTitle}>{card.parentRequirementTitle}</div> : null}
            <div className="flex h-[28px] min-h-[28px] max-h-[28px] min-w-0 items-center gap-1 pr-1.5">
                <WorkbenchCardType card={card} preview />
                <span className="flex h-7 min-w-0 flex-1 items-center truncate px-1.5 py-[5px] text-[13px] font-normal leading-[1.3] text-[var(--color-text-text-primary)]">
                    {card.title || '未命名工作项'}
                </span>
                {overdue ? <WorkbenchOverdueTag /> : null}
            </div>
            <TaskProgressRecommendation card={card} />
            <div className="flex h-5 min-w-0 items-center gap-1 px-1.5">
                <WorkbenchCardIndicators card={card} preview />
                {card.kind === 'bug' ? <WorkbenchBugPhase phase={card.bug?.discoveryPhase} preview /> : isAIReviewCard(card) ? <WorkbenchAISchedule /> : <span className={`workbench-card-chip max-w-[112px] shrink-0 gap-0.5 px-1 leading-[1.3] ${scheduleTextClass(schedule)}`}>
                    <WorkbenchCalendarIcon />
                    <span className="whitespace-nowrap">{schedule === '设置排期' ? '未排期' : schedule.replace(' - ', '-')}</span>
                </span>}
                <span className="ml-auto shrink-0"><WorkbenchExecutors card={card} /></span>
            </div>
        </article>
    );
});

export const WorkbenchCard = memo(function WorkbenchCard({ card, users, onOpen, onTitleChange, onScheduleChange, onAssigneeChange, dragging = false, preview = false, transitioning = false, transitionLabel = '状态更新中', located = false, scheduleDropdownPosition = 'bottom-start', onInteractionChange }: WorkbenchCardProps) {
    const assigneeLabel = (card.assignees ? card.assignees.map(user => user.name).join('、') : card.assignee.name) || '暂无执行人';
    const isCompleted = card.status === 'completed';
    const isOperationTask = card.kind === 'task' && card.source !== 'independent' && card.taskKind === 'operation';
    const disabled = (isCompleted && card.source !== 'independent' && card.kind !== 'bug') || transitioning || card.canEdit === false;
    const [editing, setEditing] = useState(false);
    const [title, setTitle] = useState(card.title);
    const [assigneeOpen, setAssigneeOpen] = useState(false);
    const [assigneeSearch, setAssigneeSearch] = useState('');
    const debouncedAssigneeSearch = useDebounce(assigneeSearch.trim(), { wait: 300 });
    const [start, setStart] = useState(toDateInput(card.scheduleStart));
    const [end, setEnd] = useState(toDateInput(card.scheduleEnd));
    const [scheduleDraft, setScheduleDraft] = useState<[Date | null, Date | null]>(() => [
        card.scheduleStart ? dayjs(toDateInput(card.scheduleStart)).toDate() : null,
        card.scheduleEnd ? dayjs(toDateInput(card.scheduleEnd)).toDate() : null,
    ]);
    const [saving, setSaving] = useState(false);
    const [scheduleOpen, setScheduleOpen] = useState(false);
    const interacting = editing || assigneeOpen || scheduleOpen || saving;
    useEffect(() => {
        onInteractionChange?.(card.id, interacting);
        return () => onInteractionChange?.(card.id, false);
    }, [card.id, interacting, onInteractionChange]);
    const schedulePickerRef = useRef<DateRangePickerRef>(null);

    useEffect(() => setTitle(card.title), [card.title]);
    useEffect(() => {
        const nextStart = toDateInput(card.scheduleStart);
        const nextEnd = toDateInput(card.scheduleEnd);
        setStart(nextStart);
        setEnd(nextEnd);
        setScheduleDraft([
            nextStart ? dayjs(nextStart).toDate() : null,
            nextEnd ? dayjs(nextEnd).toDate() : null,
        ]);
    }, [card.scheduleEnd, card.scheduleStart]);
    const persistTitle = () => {
        const next = title.trim();
        if (!next) showNotification({ type: 'error', message: '标题不能为空' });
        if (!next || next === card.title) {
            setTitle(card.title);
            setEditing(false);
            return;
        }
        setTitle(next);
        setEditing(false);
        onTitleChange(card, next);
    };

    const persistSchedule = async (dates: [Date | null, Date | null] | null) => {
        if (isAIReviewCard(card)) return;
        const nextStart = isOperationTask ? start : dates?.[0] ? dayjs(dates[0]).format('YYYY-MM-DD') : '';
        const nextEnd = dates?.[1] ? dayjs(dates[1]).format('YYYY-MM-DD') : '';
        const previousStart = start;
        const previousEnd = end;
        setStart(nextStart);
        setEnd(nextEnd);
        schedulePickerRef.current?.closeDropdown();
        setSaving(true);
        try {
            await onScheduleChange(
                card,
                isOperationTask ? card.scheduleStart : serializeWorkItemScheduleDate(nextStart, 'start') ?? undefined,
                serializeWorkItemScheduleDate(nextEnd, 'end') ?? undefined,
            );
        } catch {
            setStart(previousStart);
            setEnd(previousEnd);
        } finally {
            setSaving(false);
        }
    };

    const schedule = formatSchedule(start, end, card.kind === 'task' && card.source !== 'independent' ? card.taskKind : undefined);
    const overdue = !isAIReviewCard(card) && isWorkbenchCardOverdue({
        ...card,
        scheduleStart: start || undefined,
        scheduleEnd: end || undefined,
    }, referenceDayForCard(card));
    const savedScheduleValue: [Date | null, Date | null] = [
        start ? dayjs(start).toDate() : null,
        end ? dayjs(end).toDate() : null,
    ];
    // 单日期和起止日期共用原有触发器、清空入口及弹层行为。
    const schedulePickerProps = {
        locale: 'en',
        inputFormat: 'MM/DD',
        hideIcons: true,
        withinPortal: true,
        zIndex: 1300,
        dropdownPosition: scheduleDropdownPosition,
        popoverOffset: 4,
        disabled: disabled || saving,
        h: 'auto',
        w: 'auto',
        onDropdownClose: () => setScheduleOpen(false),
        onDropdownOpen: () => {
            setScheduleOpen(true);
            setScheduleDraft(savedScheduleValue);
            setAssigneeOpen(false);
            setAssigneeSearch('');
        },
        footerSection: (
            <div className="px-6 pb-6 pt-2" onMouseDown={(event) => event.stopPropagation()} onClick={(event) => event.stopPropagation()}>
                <button
                    type="button"
                    disabled={saving}
                    className="h-8 rounded-md border-0 bg-[var(--color-bg-tertiary)] px-3 text-sm text-[var(--color-text-text-primary)] transition-colors hover:bg-[var(--color-bg-secondary)] disabled:opacity-50"
                    onClick={() => void persistSchedule(null)}
                >
                    未排期
                </button>
            </div>
        ),
        targetComponent: ({ 'data-dropdown-open': dropdownOpen }) => (
            <button
                type="button"
                draggable={false}
                disabled={disabled || saving}
                aria-expanded={Boolean(dropdownOpen)}
                className={`workbench-card-chip workbench-card-schedule w-auto min-w-0 cursor-pointer gap-0.5 border-0 px-1 leading-[1.3] transition-colors focus-visible:outline focus-visible:outline-2 focus-visible:outline-[var(--app-accent)] disabled:cursor-default ${scheduleTextClass(schedule)}`}
            >
                <WorkbenchCalendarIcon />
                <Tooltip
                    label={schedule === '设置排期' ? '未排期' : schedule.replace(' - ', '-')}
                    withinPortal
                    zIndex={1300}
                >
                    <span className="whitespace-nowrap">{schedule === '设置排期' ? '未排期' : schedule.replace(' - ', '-')}</span>
                </Tooltip>
            </button>
        ),
    } satisfies Omit<DatePickerDesktopProps, 'value' | 'onChange'>;
    const hasAssigneeSearch = assigneeSearch.trim().length > 0;
    const assigneeSearchReady = hasAssigneeSearch && debouncedAssigneeSearch === assigneeSearch.trim();
    const searchedUsersQuery = useUsersQuery(
        { status: 'ACTIVE', keyword: debouncedAssigneeSearch, page: 1, pageSize: 20 },
        { enabled: assigneeOpen && assigneeSearchReady, staleTime: 5 * 60_000 },
    );
    const visibleUsers = hasAssigneeSearch
        ? (assigneeSearchReady ? searchedUsersQuery.data?.list ?? [] : [])
        : users;
    const assigneeSearching = hasAssigneeSearch && (!assigneeSearchReady || searchedUsersQuery.isFetching);
    const { orderOptions, rememberPicks } = useUserPickerOrder();
    const selectedAssigneeIds = card.kind === 'bug'
        ? card.assigneeUserIds ?? card.assignees?.map(user => user.id) ?? (card.assignee.id ? [card.assignee.id] : [])
        : (card.assignee.id ? [card.assignee.id] : []);
    const selectedAssignees = selectedAssigneeIds.map(id => {
        const assignee = card.assignees?.find(user => user.id === id) ?? (card.assignee.id === id ? card.assignee : undefined);
        const user = users.find(user => user.id === id);
        return { value: id, label: assignee?.name || user?.username || id, avatarUrl: assignee?.avatarUrl || user?.avatarUrl };
    });
    // 已选经办人补齐并置顶，避免不在用户列表第一页时遗漏回显。
    const assigneeOptions = orderOptions(
        [...(card.kind === 'bug' ? selectedAssignees : []), ...visibleUsers.map((user) => ({ value: user.id, label: user.username, avatarUrl: user.avatarUrl || undefined }))],
        { selectedIds: selectedAssigneeIds, searching: hasAssigneeSearch },
    );
    return (
        <article
            aria-hidden={preview || undefined}
            aria-busy={transitioning || undefined}
            onClick={() => { if (!preview && !transitioning) onOpen(card); }}
            className={`workbench-card group relative flex min-h-[74px] flex-col gap-1.5 overflow-hidden rounded-[8px] after:content-[''] after:pointer-events-none after:absolute after:inset-0 after:rounded-[inherit] after:[outline:inherit] after:[outline-offset:inherit] border-0 outline outline-1 -outline-offset-1 bg-[var(--workbench-card-background)] px-2 pb-3 pt-2 transition-[background-color,outline-color,box-shadow,opacity] duration-150 [contain-intrinsic-size:74px] [contain:layout_paint_style] ${preview ? 'pointer-events-none outline-[var(--color-text-text-brand,var(--app-accent))] shadow-[var(--app-shadow-floating)]' : `outline-[var(--color-line-divider-strong)] hover:outline-[var(--color-icon-icon-secondary)] ${disabled ? 'cursor-default' : 'cursor-grab active:cursor-grabbing'}`} ${located ? '!outline-[var(--color-line-border-strong,#dfe0e2)] !bg-[var(--color-bg-secondary,#fafafa)]' : ''} ${transitioning ? '!cursor-wait !outline-[var(--color-line-border-strong,#dfe0e2)] !bg-[var(--color-bg-secondary,#fafafa)]' : ''} ${dragging ? 'opacity-35' : ''}`}
        >
            <WorkbenchRecommendationRank card={card} />
            {card.kind === 'bug' && card.parentRequirementId && card.parentRequirementTitle ? <div className="h-5 truncate px-1.5 text-[12px] text-[var(--color-text-text-secondary)]" title={card.parentRequirementTitle}>{card.parentRequirementTitle}</div> : null}
            <div className="flex h-[28px] min-w-0 items-center gap-1 pr-1.5">
                <WorkbenchCardType card={card} preview={preview} />
                {editing ? (
                    <div
                        className="flex h-[28px] min-h-[28px] max-h-[28px] min-w-0 flex-1 items-center"
                        onClick={stop}
                    >
                        <input
                            autoFocus value={title} disabled={saving} draggable={false} aria-label="编辑工作项名称"
                            className="box-border h-[28px] min-h-[28px] max-h-[28px] min-w-0 flex-1 rounded-[4px] border border-solid border-[var(--color-text-text-primary,#070808)] bg-[var(--color-cmpt-input,#f5f6f7)] px-1.5 py-[5px] text-[12px] font-normal leading-[16px] text-[var(--color-text-text-primary)] outline-none"
                            onChange={(event) => setTitle(event.target.value)}
                            onBlur={persistTitle}
                            onKeyDown={(event) => {
                                if (event.key === 'Enter') event.currentTarget.blur();
                                if (event.key === 'Escape') { setTitle(card.title); setEditing(false); }
                            }}
                        />
                    </div>
                ) : (
                    <div className="flex h-[28px] min-h-[28px] max-h-[28px] min-w-0 flex-1 items-center">
                        <button
                            type="button" draggable={false}
                            title={card.title || '未命名工作项'}
                            className="box-border flex h-[28px] min-h-[28px] max-h-[28px] w-fit max-w-full min-w-0 items-center truncate rounded-[4px] border-0 bg-transparent px-1.5 py-[5px] text-left text-[12px] font-normal leading-[16px] text-[var(--color-text-text-primary)] transition-colors hover:bg-[var(--color-cmpt-input,#f5f6f7)]"
                            onClick={(event) => { stop(event); if (!disabled && !preview) { setTitle(card.title); setEditing(true); } }}
                        >
                            <span className="min-w-0 truncate">{card.title || '未命名工作项'}</span>
                        </button>
                    </div>
                )}
                {overdue && !editing ? <WorkbenchOverdueTag /> : null}
            </div>

            <TaskProgressRecommendation card={card} />
            <div className="flex h-5 min-w-0 items-center gap-1 px-1.5">
                <WorkbenchCardIndicators card={card} />
                {card.kind === 'bug' ? <WorkbenchBugPhase phase={card.bug?.discoveryPhase} /> : isAIReviewCard(card) ? <WorkbenchAISchedule /> : <div className="max-w-[112px] shrink-0" onClick={stop}>
                    {isOperationTask ? <DatePickerDesktop
                        {...schedulePickerProps}
                        ref={schedulePickerRef}
                        value={savedScheduleValue[1]}
                        onChange={(date) => void persistSchedule(date ? [null, date] : null)}
                    /> : <DateRangePickerDesktop
                        {...schedulePickerProps}
                        ref={schedulePickerRef}
                        value={scheduleDraft}
                        allowSingleDateInRange
                        onChange={(dates) => {
                            setScheduleDraft(dates);
                            if (dates[0] && dates[1]) void persistSchedule(dates);
                        }}
                    />}
                </div>}
                <div className="ml-auto h-5 shrink-0" onClick={stop}>
                    {assigneeOpen ? <WorkbenchAssigneeSelect
                        multiple={card.kind === 'bug'}
                        value={selectedAssigneeIds}
                        data={assigneeOptions.map(({ value, label }) => ({ value, label }))}
                        dropdownOpened={assigneeOpen}
                        onDropdownOpen={() => {
                            schedulePickerRef.current?.closeDropdown();
                            setAssigneeOpen(true);
                        }}
                        onDropdownClose={() => {
                            setAssigneeOpen(false);
                            setAssigneeSearch('');
                        }}
                        dropdownPosition="bottom-end"
                        middlewares={{ shift: true, flip: true }}
                        withinPortal
                        zIndex={1300}
                        popoverWidth={240}
                        maxDropdownHeight={280}
                        allowDeselect={false}
                        noDefaultIcon
                        noDefaultCheckIcon
                        classNames={{
                            dropdown: '!p-0',
                            options: '!flex !flex-col !gap-0 !py-0 !pl-2 !pr-0',
                            option: '!flex !h-10 !min-h-10 !items-center !rounded-md !px-2 !py-0 hover:!bg-[var(--color-bg-tertiary)] data-[combobox-selected]:!bg-[var(--color-bg-tertiary)]',
                        }}
                        nothingFound={hasAssigneeSearch && searchedUsersQuery.isError
                            ? '人员搜索失败，请重试'
                            : assigneeSearching ? <GateLoading size={16} /> : '暂无匹配人员'}
                        topSection={(
                            <div className="p-2 pb-0">
                                <GateInput
                                    size="xs"
                                    h={32}
                                    value={assigneeSearch}
                                    placeholder="搜索负责人"
                                    autoFocus
                                    onMouseDown={(event) => event.stopPropagation()}
                                    onClick={(event) => event.stopPropagation()}
                                    onChange={(event) => setAssigneeSearch(event.target.value)}
                                />
                            </div>
                        )}
                        renderOption={({ option, checked }) => {
                            const optionValue = typeof option === 'string' ? option : option.value;
                            const optionLabel = typeof option === 'string' ? option : option.label ?? option.value;
                            const avatarUrl = assigneeOptions.find((item) => item.value === optionValue)?.avatarUrl
                                ?? users.find((item) => item.id === optionValue)?.avatarUrl;
                            return (
                                <span className="flex w-full min-w-0 items-center gap-2">
                                    {avatarUrl
                                        ? <img src={avatarUrl} alt="" className="size-5 shrink-0 rounded-full object-cover" />
                                        : <span className="flex size-5 shrink-0 items-center justify-center rounded-full bg-[var(--color-bg-info)] text-[var(--app-accent)]"><UserRound size={12} /></span>}
                                    <span className="min-w-0 flex-1 truncate text-sm">{optionLabel}</span>
                                    <span className="inline-flex size-4 shrink-0 items-center justify-center text-[var(--color-text-text-primary)]">
                                        <SelectItemCheckIcon checked={Boolean(checked)} size={16} />
                                    </span>
                                </span>
                            );
                        }}
                        targetComponent={({ onClick, dropdownOpened, disabled: targetDisabled }) => (
                            <button
                                type="button"
                                draggable={false}
                                aria-label="负责人"
                                aria-expanded={Boolean(dropdownOpened)}
                                title={assigneeLabel}
                                disabled={targetDisabled || disabled || saving}
                                className="flex h-5 cursor-pointer items-center justify-center rounded-full border-0 bg-transparent p-0 transition-[box-shadow,filter] hover:brightness-95 hover:shadow-[0_0_0_2px_var(--color-bg-tertiary)] focus-visible:outline-none focus-visible:shadow-[0_0_0_2px_var(--app-accent)] aria-expanded:shadow-[0_0_0_2px_var(--app-accent-soft)] disabled:cursor-default"
                                onClick={(event) => {
                                    event.stopPropagation();
                                    onClick(event);
                                }}
                            >
                                <WorkbenchExecutors card={card} />
                            </button>
                        )}
                        onChange={async (userIds) => {
                            if (!userIds.length || (card.kind !== 'bug' && userIds[0] === card.assignee.id)) return;
                            const nextAssignees: BoardAssignee[] = userIds.map(id => {
                                const option = assigneeOptions.find(item => item.value === id) ?? selectedAssignees.find(item => item.value === id);
                                return { id, name: option?.label || id, avatarUrl: option?.avatarUrl };
                            });
                            rememberPicks(userIds.filter(id => !selectedAssigneeIds.includes(id)), assigneeOptions);
                            setAssigneeOpen(false);
                            setAssigneeSearch('');
                            setSaving(true);
                            try {
                                await onAssigneeChange(card, card.kind === 'bug' ? nextAssignees : nextAssignees[0]);
                            } catch {
                                // The board-level mutation restores the previous card and shows the error.
                            } finally {
                                setSaving(false);
                            }
                        }}
                    /> : (
                        <button
                            type="button"
                            draggable={false}
                            aria-label="负责人"
                            aria-expanded="false"
                            title={assigneeLabel}
                            disabled={disabled || saving}
                            className="flex h-5 cursor-pointer items-center justify-center rounded-full border-0 bg-transparent p-0 transition-[box-shadow,filter] hover:brightness-95 hover:shadow-[0_0_0_2px_var(--color-bg-tertiary)] focus-visible:outline-none focus-visible:shadow-[0_0_0_2px_var(--app-accent)] aria-expanded:shadow-[0_0_0_2px_var(--app-accent-soft)] disabled:cursor-default"
                            onClick={(event) => {
                                event.stopPropagation();
                                schedulePickerRef.current?.closeDropdown();
                                setAssigneeOpen(true);
                            }}
                        >
                            <WorkbenchExecutors card={card} />
                        </button>
                    )}
                </div>
            </div>
            {transitioning ? <>
                <span role="status" className="sr-only">{transitionLabel}</span>
                <span aria-hidden="true" className="absolute inset-x-0 top-0 h-0.5 overflow-hidden bg-[color-mix(in_srgb,var(--app-accent)_18%,transparent)]">
                    <span className="block h-full w-1/2 animate-pulse rounded-full bg-[var(--app-accent)]" />
                </span>
            </> : null}
        </article>
    );
});
