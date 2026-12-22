import { DetailVisible, markDetail } from '@/lib/analytics/navigationUsage';
import { trackUsage, useUsageExposure } from '@/lib/analytics/usage';
import { useWorkbenchOnboarding } from './onboarding/hooks/useWorkbenchOnboarding';
import { WORKBENCH_EVENTS } from '@/lib/analytics';
import { reportWorkbenchEvent } from '@/lib/analytics/workbench';
import { useWorkbenchExposure } from './board/useWorkbenchExposure';
import { WorkbenchExpandIcon } from './board/WorkbenchExpandIcon';
/**
 * @file src/views/workbench/WorkbenchBoardPage.tsx
 * @module workbench
 * @description 工作台看板与实体详情抽屉编排。
 * @owner miquel-fe
 */
import { getTaskGateway, useTaskContext, useRefreshTasks } from '@/views/project-space/task-management/taskManagementRuntime';
import { readSelectedProjectSpaceId } from '@/store/selectedProjectSpaceId';
import type { TaskDraft } from '@/views/project-space/task-management/taskManagementModel';
import { lazy, memo, Suspense, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
    DragDropProvider,
    DragOverlay,
    KeyboardSensor,
    PointerSensor,
    useDraggable,
    useDroppable,
    type DragEndEvent,
    type DragOverEvent,
    type DragStartEvent,
} from '@dnd-kit/react';
import { PointerActivationConstraints } from '@dnd-kit/dom';
import { RotateCcw } from 'lucide-react';
import { IconBug } from '@/ui/icons';
import { ManagementTabs } from '@/components/advanced-entity/ManagementTabs';
import { Button, Tooltip, showNotification, hideNotification } from '@gate/gate-ui';
import { MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME, MANAGEMENT_LIST_SEARCH_INPUT_STYLES, MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME } from '@/components/advanced-entity/managementListStyles';
import '@/ui/detailSectionActionButton.css';
import { useSearchParams } from 'react-router-dom';
import {
    workbenchBoardQueryKey,
    fetchWorkbenchBoardColumnPage,
    patchWorkbenchWorkItem,
    transitionWorkbenchCard,
    useWorkbenchBoardQuery,
    type BoardCard,
    type BoardAssignee,
    type BoardColumn,
    type BoardResponse,
    type BoardStatus,
} from '@/api/workbenchApi';
import { SidebarChevronDownIcon } from '@/components/sidebar/SidebarMenuGroup';
import { RequirementDocumentIcon } from '@/views/requirement-lifecycle/RequirementDocumentIcon';
import { WORKBENCH_QUICK_FILTERS, WORKBENCH_DEFAULT_QUICK_FILTER, type WorkbenchQuickFilter, type WorkbenchCollapsedGroups } from './board/workbenchFilterContracts';
import { SearchInput } from '@/ui/SearchInput';
import { EmptyState } from '@/ui/EmptyState';
import { useUsersQuery, type LifecycleUser } from '@/api/requirementApi';
import { patchBug, updateBugStatus } from '@/api/bugApi';
import { fetchWorkItem } from '@/api/workItemsApi';
import { RequirementDetailPreviewDrawer } from '@/views/requirement-lifecycle/RequirementDetailPreviewDrawer';
import { resolveWorkItemFlowNodeId } from '@/views/requirement-lifecycle/requirementReviewFlow';
import { BOARD_COLUMNS } from './board/boardModel';
import { WorkbenchCard, WorkbenchCardDragPreview } from './board/WorkbenchCard';
import { workbenchCardProgress } from './board/workbenchProgressPresentation';
import { isWorkbenchBoardSnapshotMatch } from './board/workbenchInteractions';
import { WorkbenchVirtualRows, type WorkbenchVirtualRow } from './board/WorkbenchVirtualRows';
import { consolidateWorkbenchColumnGroups, getWorkbenchTransitionFailureMessage, isWorkbenchBugRetrospectiveDrop, mergeWorkbenchBoardColumnPage, optimisticallyMoveWorkbenchCard, reconcileSavedWorkbenchCardTitle, resolveWorkbenchCardOpenTarget, resolveWorkbenchDrop, scrollWorkbenchCardIntoView, updateOptimisticWorkbenchCardAssignee, updateOptimisticWorkbenchCardSchedule, updateOptimisticWorkbenchCardTitle, updateOptimisticWorkbenchCardVersion, WORKBENCH_LOCATED_CARD_HIGHLIGHT_DURATION_MS } from './board/workbenchInteractions';
import type { WorkbenchTransitionFeedback, WorkbenchTransitionRequest } from './board/workbenchInteractionContracts';
import { WorkbenchPageFrame } from './board/WorkbenchPageFrame';
import { WorkbenchBoardSkeleton } from './board/WorkbenchSkeleton';
import { WorkbenchQuickFilter as WorkbenchQuickFilterControl } from './board/WorkbenchQuickFilter';

import { initialMode, modePreference, modes, searchWorkbenchColumns, filterWorkbenchFocusColumns, type WorkbenchMode } from './board/workbenchViewModel';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { WorkbenchListView } from './board/WorkbenchListView';
import { WorkbenchCalendarView } from './board/WorkbenchCalendarView';
import './workbenchViews.css';
import { WorkbenchMoreMenu } from './board/WorkbenchMoreMenu';
import { DEFAULT_WORKBENCH_PREFERENCES, useWorkbenchPreferences, type WorkbenchPreferences } from './board/workbenchPreferences';

const TaskDrawer = lazy(() => import('@/views/project-space/task-management/TaskDrawer').then(module => ({ default: module.TaskDrawer })));
const EMPTY_USERS: LifecycleUser[] = [];

function workbenchGroupKey(status: BoardStatus, group: BoardColumn['groups'][number]) {
    const identity = group.kind === 'production_bug' || group.kind === 'unlinked_bug' ? group.kind : group.source === 'independent' || group.cards[0]?.source === 'independent' ? '__independent__' : (group.requirementId || '__unlinked__');
    return `${status}:${identity}`;
}

const WORKBENCH_DND_SENSORS = [
    PointerSensor.configure({
        activationConstraints: [new PointerActivationConstraints.Distance({ value: 6 })],
    }),
    KeyboardSensor,
];
const BugDetailPreviewDrawer = lazy(() =>
    import('@/views/project-space/bugs/BugDetailPreviewDrawer').then((module) => ({ default: module.BugDetailPreviewDrawer })),
);
const ProjectDetailDrawer = lazy(() =>
    import('@/views/project-space/project-manage/detail/ProjectDetailDrawer').then((module) => ({ default: module.ProjectDetailDrawer })),
);

interface BoardColumnViewProps {
    column: BoardColumn;
    activeCard: BoardCard | null;
    transitionFeedback: WorkbenchTransitionFeedback;
    locateCardId: string | null;
    locatedCardId: string | null;
    users: LifecycleUser[];
    onOpen: (card: BoardCard) => void;
    onOpenRequirement: (requirementId: string) => void;
    collapsedGroups: WorkbenchCollapsedGroups;
    onColumnExpandedChange: (column: BoardColumn, expanded: boolean) => void;
    onGroupExpandedChange: (groupKey: string, expanded: boolean) => void;
    onTitleChange: (card: BoardCard, title: string) => void;
    onScheduleChange: (card: BoardCard, scheduleStart: string | undefined, scheduleEnd: string | undefined) => Promise<unknown>;
    onAssigneeChange: (card: BoardCard, assignee: BoardAssignee | BoardAssignee[]) => Promise<unknown>;
    onCardLocated: (cardId: string) => void;
    onLoadMore: (status: BoardStatus, cursor: string) => void;
    loadingMore: boolean;
    loadMorePaused: boolean;
    loadMoreFailed: boolean;
}

const DraggableWorkbenchCard = memo(function DraggableWorkbenchCard({ card, users, onOpen, onTitleChange, onScheduleChange, onAssigneeChange, transitionFeedback, located, scheduleDropdownPosition, onInteractionChange }: { card: BoardCard; users: LifecycleUser[]; onOpen: (card: BoardCard) => void; onTitleChange: (card: BoardCard, title: string) => void; onScheduleChange: (card: BoardCard, scheduleStart: string | undefined, scheduleEnd: string | undefined) => Promise<unknown>; onAssigneeChange: (card: BoardCard, assignee: BoardAssignee | BoardAssignee[]) => Promise<unknown>; transitionFeedback: WorkbenchTransitionFeedback; located: boolean; scheduleDropdownPosition: 'bottom-start' | 'bottom-end'; onInteractionChange: (id: string, active: boolean) => void }) {
    const boardLocked = transitionFeedback.phase === 'pending';
    const transitioning = boardLocked && transitionFeedback.cardId === card.id;
    const targetLabel = transitioning ? BOARD_COLUMNS.find((item) => item.status === transitionFeedback.targetStatus)?.label : undefined;
    const { ref, isDragging } = useDraggable({
        id: card.id,
        data: { card },
        type: 'workbench-card',
        disabled: (card.status === 'completed' && card.kind !== 'bug') || boardLocked || card.canEdit === false,
    });
    const dragDisabled = (card.status === 'completed' && card.kind !== 'bug') || boardLocked || card.canEdit === false;
    const acceptanceEntry = card.source === 'independent' && card.taskType === 'acceptance';
    return (
        <div
            ref={ref}
            data-workbench-card-id={card.id}
            role="group"
            tabIndex={acceptanceEntry && !boardLocked ? 0 : dragDisabled ? -1 : 0}
            aria-keyshortcuts={acceptanceEntry ? 'Enter Space' : undefined}
            onKeyDown={event => {
                if (!acceptanceEntry || boardLocked || event.target !== event.currentTarget || (event.key !== 'Enter' && event.key !== ' ')) return;
                event.preventDefault();
                event.stopPropagation();
                onOpen(card);
            }}
            aria-label={dragDisabled ? `${card.title || '未命名工作项'}，不可拖动` : `${card.title || '未命名工作项'}，可拖动卡片`}
            className={`rounded-[8px] outline-none ${isDragging ? '' : 'focus-visible:ring-2 focus-visible:ring-[var(--color-text-text-brand,var(--app-accent))] focus-visible:ring-offset-1'} ${dragDisabled ? '' : isDragging ? 'cursor-grabbing' : 'cursor-grab active:cursor-grabbing'}`}
        >
            <WorkbenchCard card={card} users={users} onOpen={onOpen} onTitleChange={onTitleChange} onScheduleChange={onScheduleChange} onAssigneeChange={onAssigneeChange} onInteractionChange={onInteractionChange} dragging={isDragging} transitioning={transitioning} transitionLabel={targetLabel ? `正在移至${targetLabel}` : undefined} located={located} scheduleDropdownPosition={scheduleDropdownPosition} />
        </div>
    );
});

const BoardColumnView = memo(function BoardColumnView({ column, activeCard, transitionFeedback, locateCardId, locatedCardId, users, onOpen, onOpenRequirement, collapsedGroups, onColumnExpandedChange, onGroupExpandedChange, onTitleChange, onScheduleChange, onAssigneeChange, onCardLocated, onLoadMore, loadingMore, loadMorePaused, loadMoreFailed }: BoardColumnViewProps) {
    const meta = BOARD_COLUMNS.find((item) => item.status === column.status)!;
    const columnCollapsed = column.groups.length > 0 && column.groups.every(group => collapsedGroups.has(workbenchGroupKey(column.status, group)));
    const columnToggleLabel = columnCollapsed ? '展开本列任务' : '收起本列任务';
    const isSource = activeCard?.status === column.status;
    const isAllowed = Boolean(resolveWorkbenchDrop(activeCard, column.status));
    const isInvalidTarget = Boolean(activeCard && !isSource && !isAllowed);
    const receivingCardId = transitionFeedback.phase === 'pending' && transitionFeedback.targetStatus === column.status
        ? transitionFeedback.cardId
        : null;
    const isReceiving = Boolean(receivingCardId);
    const laneDragStateClass = isInvalidTarget
        ? 'cursor-not-allowed border-transparent'
        : 'border-transparent';
    const laneContentStateClass = isInvalidTarget ? 'opacity-30' : 'opacity-100';
    const { ref } = useDroppable({ id: `workbench-column-${column.status}`, data: { status: column.status }, type: 'workbench-column', accept: 'workbench-card' });
    const scrollRef = useRef<HTMLDivElement>(null);
    const loadMoreRef = useRef<HTMLDivElement>(null);
    const [locationTailSpace, setLocationTailSpace] = useState(0);
    const [editingCards, setEditingCards] = useState<Set<string>>(() => new Set());
    const onInteractionChange = useCallback((id: string, active: boolean) => {
        setEditingCards(previous => {
            if (previous.has(id) === active) return previous;
            const next = new Set(previous);
            if (active) next.add(id); else next.delete(id);
            return next;
        });
    }, []);
    type LaneRow = { group: BoardColumn['groups'][number]; groupKey: string; expanded: boolean; gap: number; card?: BoardCard; lastCard?: boolean };
    const rows = useMemo<WorkbenchVirtualRow<LaneRow>[]>(() => column.groups.flatMap((group, groupIndex) => {
        const groupKey = workbenchGroupKey(column.status, group);
        const expanded = !collapsedGroups.has(groupKey);
        const gap = groupIndex ? 16 : 0;
        const items: WorkbenchVirtualRow<LaneRow>[] = [{ key: `group:${groupKey}`, height: 32 + gap, value: { group, groupKey, expanded, gap } }];
        if (expanded) group.cards.forEach((card, index) => {
            const lastCard = index === group.cards.length - 1;
            items.push({ key: card.id, height: 74 + (card.kind === 'bug' && card.parentRequirementId && card.parentRequirementTitle ? 26 : 0) + (workbenchCardProgress(card) ? 30 : 0) + (lastCard ? 8 : 4), value: { group, groupKey, expanded, gap: 0, card, lastCard } });
        });
        return items;
    }), [column.groups, column.status, collapsedGroups]);
    const pinnedKeys = [...editingCards, ...(activeCard ? [activeCard.id] : []), ...(receivingCardId ? [receivingCardId] : [])];
    const handleLocated = useCallback((id: string) => {
        if (scrollWorkbenchCardIntoView(scrollRef.current, id, 'auto')) onCardLocated(id);
    }, [onCardLocated]);

    useLayoutEffect(() => {
        const root = scrollRef.current;
        if (!root) return;

        const syncScrollbarGutter = () => {
            const gutterWidth = Math.max(0, root.offsetWidth - root.clientWidth);
            root.style.setProperty('--workbench-scrollbar-gutter', `${gutterWidth}px`);
        };
        syncScrollbarGutter();

        const observer = new ResizeObserver(syncScrollbarGutter);
        observer.observe(root);
        window.addEventListener('resize', syncScrollbarGutter);
        return () => {
            observer.disconnect();
            window.removeEventListener('resize', syncScrollbarGutter);
        };
    }, [column.groups]);

    useLayoutEffect(() => {
        if (!locateCardId) {
            if (locationTailSpace !== 0) setLocationTailSpace(0);
            return;
        }
        const root = scrollRef.current;
        if (!root) return;
        const nextTailSpace = Math.max(0, Math.ceil((root.clientHeight - 80) / 2));
        if (locationTailSpace !== nextTailSpace) {
            setLocationTailSpace(nextTailSpace);
        }
    }, [locateCardId, locationTailSpace]);

    useEffect(() => {
        const root = scrollRef.current;
        const target = loadMoreRef.current;
        if (!root || !target || !column.hasMore || !column.nextCursor || loadingMore || loadMorePaused || loadMoreFailed) return;
        const observer = new IntersectionObserver((entries) => {
            if (entries.some((entry) => entry.isIntersecting)) onLoadMore(column.status, column.nextCursor!);
        }, { root, rootMargin: '0px 0px 320px 0px' });
        observer.observe(target);
        return () => observer.disconnect();
    }, [column.hasMore, column.nextCursor, column.status, loadMoreFailed, loadMorePaused, loadingMore, onLoadMore]);

    return (
        <section
            ref={ref}
            aria-label={meta.label}
            aria-busy={isReceiving || undefined}
            aria-disabled={isInvalidTarget || undefined}
            className={`workbench-lane relative flex min-h-0 flex-col rounded-[12px] border-0 bg-[var(--workbench-lane-background)] transition-[border-color,background-color,box-shadow] duration-150 ${laneDragStateClass}`}
        >
            {isReceiving ? (
                <span aria-hidden="true" className="pointer-events-none absolute inset-x-0 top-0 z-20 h-0.5 overflow-hidden rounded-t-xl bg-[color-mix(in_srgb,var(--app-accent)_16%,transparent)]">
                    <span className="block h-full w-1/3 animate-pulse rounded-full bg-[var(--app-accent)]" />
                </span>
            ) : null}
            {/* Header and cards share a scrollport so cards pass behind the sticky glass. */}
            <div ref={scrollRef} className={`workbench-lane-scroll min-h-0 flex-1 overflow-y-auto transition-opacity duration-150 ${laneContentStateClass}`}>
                <button type="button" data-status={column.status}
                    className="workbench-lane-header flex h-[42px] min-h-[42px] w-full shrink-0 cursor-pointer items-center justify-between gap-2 border-0 text-left disabled:cursor-default"
                    aria-label={columnToggleLabel} aria-expanded={!columnCollapsed}
                    title={`${meta.label}：${meta.hint}；${columnToggleLabel}`}
                    disabled={column.groups.length === 0}
                    onClick={() => onColumnExpandedChange(column, columnCollapsed)}>
                    <span className="flex items-center gap-1 text-[14px] font-semibold leading-[18px] text-[var(--color-text-text-primary)]">
                        <span aria-hidden="true" className="workbench-lane-status-dot me-1" />
                        {meta.label}
                        <span className="inline-flex h-5 min-w-5 items-center justify-center rounded-full border-0 bg-[var(--color-bg-tertiary)] px-1.5 text-[12px] font-medium tabular-nums leading-[12px] text-[var(--color-text-text-secondary)]">{column.count}</span>
                    </span>
                    <span className="workbench-lane-header-actions">
                        {column.status === 'completed' ? <span title={meta.hint} className="workbench-lane-completed-hint whitespace-nowrap text-[12px] font-normal text-[var(--color-text-text-secondary)]">近一周</span> : null}
                        <span aria-hidden="true" className="workbench-lane-collapse-button flex size-8 items-center justify-center text-[var(--color-text-text-secondary)]">
                            <SidebarChevronDownIcon className={columnCollapsed ? 'rotate-180' : undefined} />
                        </span>
                    </span>
                </button>
                <div className="workbench-lane-content flex min-h-[calc(100%-42px)] flex-col gap-4">
                    {column.groups.length === 0 ? <div className="flex flex-1 items-center justify-center"><EmptyState variant="compact" className="py-0" /></div> : <WorkbenchVirtualRows rows={rows} scrollRef={scrollRef} pinnedKeys={pinnedKeys} locateKey={locateCardId ?? undefined} onLocated={handleLocated} renderRow={({ value: { group, groupKey, expanded, gap, card, lastCard } }) => card ? (
                        <div className="workbench-group-segment workbench-group-card" data-group-end={lastCard || undefined}>
                            <DraggableWorkbenchCard card={card} users={users} onOpen={onOpen} onTitleChange={onTitleChange} onScheduleChange={onScheduleChange} onAssigneeChange={onAssigneeChange} onInteractionChange={onInteractionChange} transitionFeedback={transitionFeedback} located={locatedCardId === card.id} scheduleDropdownPosition={column.status === 'completed' ? 'bottom-end' : 'bottom-start'} />
                        </div>
                    ) : (
                        <div style={{ paddingTop: gap }}>
                            <div className="workbench-group-segment workbench-group-heading isolate flex h-[32px] shrink-0 items-center gap-2 self-stretch px-2 text-[13px] font-normal leading-[18px] text-[var(--color-text-text-primary)]" data-group-end={!expanded || group.cards.length === 0 || undefined}>
                                <div className="relative z-[1] flex h-[18px] min-w-0 flex-1 items-center gap-1">
                                {group.kind === 'production_bug' || group.kind === 'unlinked_bug' ? (
                                    <IconBug size={14} stroke={1.5} aria-hidden="true" className="shrink-0 text-[var(--color-icon-icon-tertiary)]" />
                                ) : <RequirementDocumentIcon size={14} className="shrink-0 text-[var(--color-icon-icon-tertiary)]" />}
                                {group.requirementId ? (
                                    <button type="button" title={group.requirementTitle} onClick={() => { reportWorkbenchEvent(WORKBENCH_EVENTS.REQUIREMENT_TITLE_CLICK, { req_title: group.requirementTitle }); onOpenRequirement(group.requirementId!); }} className="min-w-0 flex-1 cursor-pointer truncate border-0 bg-transparent p-0 text-start text-inherit transition-colors hover:text-[var(--color-text-text-secondary)] focus-visible:outline focus-visible:outline-2 focus-visible:outline-[var(--color-text-text-brand)]">{group.requirementTitle}</button>
                                ) : <span className="min-w-0 flex-1 truncate" title={group.requirementTitle}>{group.requirementTitle}</span>}
                                </div>
                                <button type="button" aria-label={`${expanded ? '收起' : '展开'}${group.requirementTitle}`} aria-expanded={expanded} className="workbench-group-collapse-button relative z-0 order-2 flex size-[16px] flex-none cursor-pointer items-center justify-center rounded border-0 bg-transparent p-0 text-[var(--color-text-text-secondary,var(--app-text-muted))] hover:bg-[var(--color-bg-secondary)] focus-visible:outline focus-visible:outline-2 focus-visible:outline-[var(--app-accent)]" onClick={() => onGroupExpandedChange(groupKey, !expanded)}>
                                    <SidebarChevronDownIcon className={expanded ? undefined : 'rotate-180'} />
                                </button>
                            </div>
                        </div>
                    )} />}

                    {column.hasMore || loadingMore ? (
                        <div ref={loadMoreRef} className="flex h-8 items-center justify-center text-xs text-[var(--color-text-text-tertiary)]">
                            {loadingMore ? <span role="status" className="inline-flex items-center gap-1.5"><span className="size-1.5 animate-pulse rounded-full bg-[var(--app-accent)]" />加载更多</span> : loadMoreFailed && column.nextCursor ? (
                                <button type="button" className="cursor-pointer text-[var(--app-accent)]" onClick={() => onLoadMore(column.status, column.nextCursor!)}>加载失败，点击重试</button>
                            ) : null}
                        </div>
                    ) : null}
                    {locationTailSpace > 0 ? (
                        <div
                            aria-hidden="true"
                            data-workbench-location-spacer
                            className="pointer-events-none"
                            style={{ height: locationTailSpace }}
                        />
                    ) : null}
                </div>
            </div>
        </section>
    );
});

const WORKBENCH_QUICK_FILTER_STORAGE_KEY = 'workbench-board-quick-filter';
const WORKBENCH_COLLAPSED_GROUPS_STORAGE_KEY = 'workbench-board-collapsed-groups';
function readStoredQuickFilter(): WorkbenchQuickFilter {
    try {
        const stored = window.localStorage.getItem(WORKBENCH_QUICK_FILTER_STORAGE_KEY);
        return WORKBENCH_QUICK_FILTERS.find((filter) => filter === stored) ?? WORKBENCH_DEFAULT_QUICK_FILTER;
    } catch {
        return WORKBENCH_DEFAULT_QUICK_FILTER;
    }
}

function readStoredCollapsedGroups(): WorkbenchCollapsedGroups {
    try {
        const stored: unknown = JSON.parse(window.localStorage.getItem(WORKBENCH_COLLAPSED_GROUPS_STORAGE_KEY) ?? '[]');
        if (Array.isArray(stored) && stored.every((key) => typeof key === 'string')) {
            return new Set(stored);
        }
    } catch {
        /* Invalid or unavailable storage; groups default to expanded. */
    }
    return new Set();
}

export function WorkbenchBoardPage() {
    const currentUserId = useCurrentUserStore(state => state.user?.userId);
    const [preferences, savePreferences] = useWorkbenchPreferences(currentUserId);
    const { showCompleted, showAllTasks } = preferences;
    const [focusTime, setFocusTime] = useState(Date.now);
    useEffect(() => {
        const update = () => setFocusTime(Date.now());
        const timer = window.setInterval(update, 60_000);
        window.addEventListener('focus', update);
        return () => { window.clearInterval(timer); window.removeEventListener('focus', update); };
    }, []);
    // 本期不开放阶段筛选，忽略之前保存的开启状态。
    const currentStageOnly = false;
    const queryClient = useQueryClient();
    const [searchParams, setSearchParams] = useSearchParams();
    const taskContext = useTaskContext(searchParams.get('spaceId') || readSelectedProjectSpaceId());
    const refreshTasks = useRefreshTasks();
    const patchIndependent = async (id: string, patch: Partial<TaskDraft>, expectedUpdatedAt?: string) => {
        const gateway = await getTaskGateway();
        const original = await gateway.get(taskContext, id);
        // 工作台 mission 时间为 RFC3339（秒），详情为 RFC3339Nano；按看板提供的精度比较。
        const sameVersion = original.updatedAt === expectedUpdatedAt
            || (expectedUpdatedAt !== undefined && /:\d{2}(?:Z|[+-]\d{2}:\d{2})$/.test(expectedUpdatedAt)
                && Math.floor(Date.parse(original.updatedAt) / 1000) === Date.parse(expectedUpdatedAt) / 1000);
        if (expectedUpdatedAt && !sameVersion) throw new Error('任务已更新，请刷新后重试');
        if (original.taskType === 'acceptance' && patch.status === 'completed' && !original.acceptance?.result) {
            throw new Error('请先选择验收结果，再将任务标记为已完成');
        }
        const result = await gateway.update({ ...taskContext, spaceId: original.spaceId }, id, original.version, { ...original, ...patch });
        await refreshTasks();
        return result;
    };
    const [preferredMode, setMode] = useState<WorkbenchMode>(initialMode);
    const { step: tourStep } = useWorkbenchOnboarding();
    const mode: WorkbenchMode = tourStep === 1 ? 'board' : tourStep === 2 ? 'list' : tourStep === 3 ? 'calendar' : preferredMode;
    const [keyword, setKeyword] = useState('');
    const searching = Boolean(keyword.trim());
    const modeEntry = useRef('initial');
    function selectMode(next: WorkbenchMode) {
        if (next !== mode) {
            modeEntry.current = 'manual';
            trackUsage('workbench_mode_switch', { from_mode: mode, to_mode: next });
        }
        setMode(next);
        try { localStorage.setItem(modePreference, next); } catch { /* In-memory mode is sufficient. */ }
    }
    const [quickFilter, setQuickFilter] = useState<WorkbenchQuickFilter>(readStoredQuickFilter);
    useEffect(() => {
        try {
            window.localStorage.setItem(WORKBENCH_QUICK_FILTER_STORAGE_KEY, quickFilter);
        } catch {
            /* localStorage unavailable; keep filtering in memory. */
        }
    }, [quickFilter]);
    const [filterQueryActive, setFilterQueryActive] = useState(false);
    const [collapsedGroups, setCollapsedGroups] = useState<WorkbenchCollapsedGroups>(readStoredCollapsedGroups);
    useEffect(() => {
        try {
            window.localStorage.setItem(WORKBENCH_COLLAPSED_GROUPS_STORAGE_KEY, JSON.stringify([...collapsedGroups]));
        } catch {
            /* localStorage unavailable; keep expansion state in memory. */
        }
    }, [collapsedGroups]);
    const onGroupExpandedChange = useCallback((groupKey: string, expanded: boolean) => {
        setCollapsedGroups((current) => {
            const next = new Set(current);
            if (expanded) next.delete(groupKey); else next.add(groupKey);
            return next;
        });
    }, []);
    const onColumnExpandedChange = useCallback((column: BoardColumn, expanded: boolean) => {
        setCardLocationRequest(null);
        setCollapsedGroups(current => {
            const next = new Set(current);
            for (const group of column.groups) {
                const key = workbenchGroupKey(column.status, group);
                if (expanded) next.delete(key); else next.add(key);
            }
            return next;
        });
    }, []);
    const filterSessionRef = useRef(0);
    const paginationSessionRef = useRef(0);
    const boardQuery = useWorkbenchBoardQuery(quickFilter, currentStageOnly);
    // Keep the previous board only as a read-only visual placeholder for a filter change.
    // Never copy it into the new filter's query cache or use it for exposure reporting.
    const lastBoardRef = useRef<BoardResponse>();
    useLayoutEffect(() => {
        if (boardQuery.data) lastBoardRef.current = boardQuery.data;
    }, [boardQuery.data]);
    useEffect(() => {
        if (!boardQuery.isFetching && boardQuery.isSuccess) setFilterQueryActive(false);
    }, [quickFilter, currentStageOnly, boardQuery.isFetching, boardQuery.isSuccess]);
    const displayedBoard = boardQuery.data ?? (filterQueryActive ? lastBoardRef.current : undefined);
    const showingPreviousBoard = Boolean(displayedBoard && displayedBoard !== boardQuery.data);
    const filterPending = filterQueryActive && boardQuery.isFetching;
    const filterFailed = filterQueryActive && boardQuery.isError && !boardQuery.isFetching;
    useWorkbenchExposure({ data: boardQuery.data, isFetching: boardQuery.isFetching, isError: boardQuery.isError, tab: 'board', filter: quickFilter });
    const detailSourceRef = useRef({ lane: '', task_kind: '' });
    const usersQuery = useUsersQuery({ status: 'active', page: 1, pageSize: 100 });
    const [activeCard, setActiveCard] = useState<BoardCard | null>(null);
    const [overStatus, setOverStatus] = useState<BoardStatus | null>(null);
    const [dragOverlayWidth, setDragOverlayWidth] = useState<number>();
    const [loadMoreErrorStatus, setLoadMoreErrorStatus] = useState<BoardStatus | null>(null);
    const loadingColumnRef = useRef<BoardStatus | null>(null);
    const resetPagination = useCallback(() => {
        paginationSessionRef.current += 1;
        loadingColumnRef.current = null;
        setLoadMoreErrorStatus(null);
    }, []);
    const refreshBoardMembership = useCallback(() => {
        resetPagination();
        return queryClient.invalidateQueries({ queryKey: ['workbench', 'board'] });
    }, [queryClient, resetPagination]);
    const refreshBoard = useCallback(() => {
        resetPagination();
        void boardQuery.refetch();
    }, [boardQuery.refetch, resetPagination]);
    const [transitionFeedback, setTransitionFeedback] = useState<WorkbenchTransitionFeedback>({ phase: 'idle' });
    const [cardLocationRequest, setCardLocationRequest] = useState<{ cardId: string; targetStatus: BoardStatus } | null>(null);
    const [locatedCardId, setLocatedCardId] = useState<string | null>(null);
    const locatedCardTimerRef = useRef<number | null>(null);
    const requirementId = searchParams.get('requirement');
    const detail = requirementId
        ? {
            requirementId,
            workItemId: searchParams.get('workItem') || undefined,
            commentId: searchParams.get('comment') || undefined,
            parentCommentId: searchParams.get('parentComment') || undefined,
        }
        : null;
    const detailWorkItemId = detail?.workItemId;
    const detailWorkItemQuery = useQuery({
        queryKey: ['work-item', detailWorkItemId],
        queryFn: () => fetchWorkItem(detailWorkItemId!),
        enabled: Boolean(detailWorkItemId),
    });
    const operationDetail = detailWorkItemQuery.data?.taskKind === 'operation';
    const operationNodeId = operationDetail ? resolveWorkItemFlowNodeId(detailWorkItemQuery.data!) : '';
    // 点击和直达链接统一在此分流；操作任务转为需求节点后才挂载，避免闪现任务/验收页。
    const canOpenDetail = !detailWorkItemId || (detailWorkItemQuery.isFetchedAfterMount
        && detailWorkItemQuery.isSuccess && !operationDetail);
    useEffect(() => {
        if (!detailWorkItemId || !detailWorkItemQuery.isFetchedAfterMount) return;
        if (!operationDetail && !detailWorkItemQuery.isError) return;
        if (!detailWorkItemQuery.isError && operationNodeId) {
            setSearchParams((current) => {
                const next = new URLSearchParams(current);
                next.set('cardId', operationNodeId);
                for (const key of ['workItem', 'workItemId', 'comment', 'parentComment']) next.delete(key);
                return next;
            }, { replace: true });
            return;
        }
        showNotification(detailWorkItemQuery.isError
            ? { type: 'error', message: '任务加载失败，请重试' }
            : { type: 'information', message: '该操作任务缺少节点信息，无法定位需求节点' });
        setSearchParams((current) => {
            const next = new URLSearchParams(current);
            for (const key of ['requirement', 'workItem', 'workItemId', 'cardId', 'comment', 'parentComment', 'requirementFullscreen']) next.delete(key);
            return next;
        }, { replace: true });
    }, [detailWorkItemId, detailWorkItemQuery.isFetchedAfterMount, detailWorkItemQuery.isError, operationDetail, operationNodeId, setSearchParams]);
    const bugDetailId = searchParams.get('bug');
    const projectDetailId = searchParams.get('project');
    const titleMutation = useMutation({
        mutationFn: async ({ card, title }: { card: BoardCard; title: string; quickFilter: WorkbenchQuickFilter }) => {
            if (!title.trim()) throw new Error('标题不能为空');
            if (card.source === 'independent') return patchIndependent(card.id, { title }, card.updatedAt);
            if (card.kind === 'bug') {
                if (!card.bug?.id) throw new Error('缺少 Bug 信息');
                return patchBug(card.bug.id, { title });
            }
            return patchWorkbenchWorkItem(card.id, { title, expected_updated_at: card.updatedAt });
        },
        onMutate: async ({ card, title, quickFilter }) => {
            const queryKey = workbenchBoardQueryKey(quickFilter, currentStageOnly);
            await queryClient.cancelQueries({ queryKey });
            const previousBoard = queryClient.getQueryData<BoardResponse>(queryKey);
            if (previousBoard) {
                queryClient.setQueryData<BoardResponse>(
                    queryKey,
                    updateOptimisticWorkbenchCardTitle(previousBoard, card.id, title),
                );
            }
            return { previousBoard, queryKey };
        },
        onError: (_error, _request, context) => {
            if (context?.previousBoard) queryClient.setQueryData(context.queryKey, context.previousBoard);
            showNotification({ type: 'error', message: '标题保存失败，已恢复原标题' });
        },
        onSuccess: (result, request, context) => {
            const queryKey = context?.queryKey ?? workbenchBoardQueryKey(request.quickFilter, currentStageOnly);
            queryClient.setQueryData<BoardResponse>(queryKey, (current) => current
                ? reconcileSavedWorkbenchCardTitle(current, request.card, request.title, result.updatedAt)
                : current);
            if (request.card.kind === 'bug') {
                void queryClient.invalidateQueries({ queryKey: ['bug-detail', request.card.bug?.id] });
                void refreshBoardMembership();
            }
        },
    });
    const scheduleMutation = useMutation({
        mutationFn: async ({ card, scheduleStart, scheduleEnd }: { card: BoardCard; scheduleStart: string | undefined; scheduleEnd: string | undefined; quickFilter: WorkbenchQuickFilter; inlineFeedback?: boolean }) => card.source === 'independent' ? patchIndependent(card.id, { startDate: scheduleStart?.slice(0, 10) ?? null, endDate: scheduleEnd?.slice(0, 10) ?? null }, card.updatedAt) : patchWorkbenchWorkItem(card.id, {
            ...(card.kind === 'task' && card.taskKind === 'operation' ? {} : { planned_start_at: scheduleStart ?? null }),
            planned_end_at: scheduleEnd ?? null,
            expected_updated_at: card.updatedAt,
        }),
        onMutate: async ({ card, scheduleStart, scheduleEnd, quickFilter }) => {
            const queryKey = workbenchBoardQueryKey(quickFilter, currentStageOnly);
            await queryClient.cancelQueries({ queryKey });
            const previousBoard = queryClient.getQueryData<BoardResponse>(queryKey);
            if (previousBoard) {
                queryClient.setQueryData<BoardResponse>(
                    queryKey,
                    updateOptimisticWorkbenchCardSchedule(previousBoard, card.id, scheduleStart, scheduleEnd),
                );
            }
            return { previousBoard, queryKey };
        },
        onError: (_error, request, context) => {
            if (context?.previousBoard) queryClient.setQueryData(context.queryKey, context.previousBoard);
            if (!request.inlineFeedback) showNotification({ type: 'error', message: '排期保存失败，已恢复原排期' });
        },
        onSuccess: (result, request, context) => {
            reportWorkbenchEvent(WORKBENCH_EVENTS.SCHEDULE_UPDATE_RESULT, { entity_type: request.card.kind, schedule_state: request.scheduleStart || request.scheduleEnd ? 'scheduled' : 'unscheduled' });
            const queryKey = context?.queryKey ?? workbenchBoardQueryKey(request.quickFilter, currentStageOnly);
            queryClient.setQueryData<BoardResponse>(queryKey, (current) => current
                ? updateOptimisticWorkbenchCardSchedule(current, request.card.id, request.scheduleStart, request.scheduleEnd, result.updatedAt)
                : current);
            void refreshBoardMembership();
        },
    });
    const assigneeMutation = useMutation({
        mutationFn: async ({ card, assignee }: { card: BoardCard; assignee: BoardAssignee | BoardAssignee[]; quickFilter: WorkbenchQuickFilter; inlineFeedback?: boolean }) => {
            if (card.kind === 'bug') {
                if (!card.bug?.id) throw new Error('缺少 Bug 信息');
                const assignees = Array.isArray(assignee) ? assignee : [assignee];
                return patchBug(card.bug.id, { assigneeUserIds: assignees.map(user => user.id) });
            }
            const taskAssignee = Array.isArray(assignee) ? assignee[0] : assignee;
            if (card.source === 'independent') return patchIndependent(card.id, { assigneeId: taskAssignee.id }, card.updatedAt);
            return patchWorkbenchWorkItem(card.id, {
                assignee_user_id: taskAssignee.id,
                expected_updated_at: card.updatedAt,
            });
        },
        onMutate: async ({ card, assignee, quickFilter }) => {
            const queryKey = workbenchBoardQueryKey(quickFilter, currentStageOnly);
            await queryClient.cancelQueries({ queryKey });
            const previousBoard = queryClient.getQueryData<BoardResponse>(queryKey);
            if (previousBoard) {
                queryClient.setQueryData<BoardResponse>(
                    queryKey,
                    updateOptimisticWorkbenchCardAssignee(previousBoard, card.id, assignee),
                );
            }
            return { previousBoard, queryKey };
        },
        onError: (_error, request, context) => {
            if (context?.previousBoard) queryClient.setQueryData(context.queryKey, context.previousBoard);
            if (!request.inlineFeedback) showNotification({ type: 'error', message: '负责人更新失败，已恢复原负责人' });
        },
        onSuccess: (result, request, context) => {
            const queryKey = context?.queryKey ?? workbenchBoardQueryKey(request.quickFilter, currentStageOnly);
            queryClient.setQueryData<BoardResponse>(queryKey, (current) => current
                ? updateOptimisticWorkbenchCardAssignee(current, request.card.id, request.assignee, result.updatedAt)
                : current);
            if (request.card.kind === 'bug') void queryClient.invalidateQueries({ queryKey: ['bug-detail', request.card.bug?.id] });
            void refreshBoardMembership();
        },
    });
    const transition = useMutation({
        mutationFn: async ({ cardId, targetStatus, expectedUpdatedAt, source, bugId, bugStatus }: WorkbenchTransitionRequest & { quickFilter: WorkbenchQuickFilter; session: number; analyticsCard: Pick<BoardCard, 'kind' | 'taskKind'> }) => {
            if (bugId && bugStatus) return updateBugStatus(bugId, { status: bugStatus });
            if (source !== 'independent') return transitionWorkbenchCard(cardId, targetStatus, expectedUpdatedAt);
            if (targetStatus === 'pending_review') throw new Error('临时任务不支持待完成状态');
            return patchIndependent(cardId, { status: targetStatus }, expectedUpdatedAt);
        },
        onMutate: async (request) => {
            const queryKey = workbenchBoardQueryKey(request.quickFilter, currentStageOnly);
            await queryClient.cancelQueries({ queryKey });
            const previousBoard = queryClient.getQueryData<BoardResponse>(queryKey);
            if (previousBoard) {
                queryClient.setQueryData<BoardResponse>(queryKey, optimisticallyMoveWorkbenchCard(previousBoard, request, new Date().toISOString()));
            }
            if (request.session === filterSessionRef.current) setTransitionFeedback({ phase: 'pending', cardId: request.cardId, sourceStatus: request.sourceStatus, targetStatus: request.targetStatus });
            return { previousBoard, queryKey };
        },
        onSuccess: (result, request, context) => {
            reportWorkbenchEvent(WORKBENCH_EVENTS.CARD_DRAG_DROP_RESULT, { entity_type: request.analyticsCard.kind, task_kind: request.analyticsCard.taskKind ?? '', from_lane: request.sourceStatus, to_lane: request.targetStatus, changed: true, reorder_only: false });
            const queryKey = context?.queryKey ?? workbenchBoardQueryKey(request.quickFilter, currentStageOnly);
            queryClient.setQueryData<BoardResponse>(queryKey, (current) => current
                ? updateOptimisticWorkbenchCardVersion(current, request.cardId, result.updatedAt)
                : current);
            if (request.bugId) void queryClient.invalidateQueries({ queryKey: ['bug-detail', request.bugId] });
            void refreshBoardMembership();
            const targetLabel = BOARD_COLUMNS.find((item) => item.status === request.targetStatus)?.label ?? '目标泳道';
            showNotification({ type: 'success', message: `已移至「${targetLabel}」` });
        },
        onError: (error, request, context) => {
            if (request.session === filterSessionRef.current) {
                setCardLocationRequest((current) => current?.cardId === request.cardId ? null : current);
                setLocatedCardId((current) => current === request.cardId ? null : current);
            }
            if (context?.previousBoard) queryClient.setQueryData(context.queryKey, context.previousBoard);
            const sourceLabel = BOARD_COLUMNS.find((item) => item.status === request.sourceStatus)?.label ?? '原泳道';
            const targetLabel = BOARD_COLUMNS.find((item) => item.status === request.targetStatus)?.label ?? '目标泳道';
            showNotification({ type: 'warning', message: getWorkbenchTransitionFailureMessage(error, sourceLabel, targetLabel) });
            void refreshBoardMembership();
        },
        onSettled: (_data, _error, request) => {
            if (request.session !== filterSessionRef.current) return;
            setTransitionFeedback({ phase: 'idle' });
        },
    });
    const loadMore = useMutation({
        mutationFn: ({ status, cursor, quickFilter, currentStageOnly }: { status: BoardStatus; cursor: string; quickFilter: WorkbenchQuickFilter; currentStageOnly: boolean; session: number }) => fetchWorkbenchBoardColumnPage(status, cursor, quickFilter, currentStageOnly),
        onMutate: ({ status }) => { setLoadMoreErrorStatus((current) => current === status ? null : current); },
        onSuccess: (page, variables) => {
            if (variables.session !== paginationSessionRef.current) return;
            const board = queryClient.getQueryData<BoardResponse>(workbenchBoardQueryKey(variables.quickFilter, variables.currentStageOnly));
            if (board && !isWorkbenchBoardSnapshotMatch(board, page)) {
                resetPagination();
                void queryClient.invalidateQueries({ queryKey: workbenchBoardQueryKey(variables.quickFilter, variables.currentStageOnly) });
                return;
            }
            queryClient.setQueryData<BoardResponse>(workbenchBoardQueryKey(variables.quickFilter, variables.currentStageOnly), (current) => {
                const column = current?.columns.find((item) => item.status === variables.status);
                if (!current || column?.nextCursor !== variables.cursor) return current;
                return mergeWorkbenchBoardColumnPage(current, page);
            });
        },
        onError: (_error, variables) => {
            if (variables.session !== paginationSessionRef.current) return;
            if (_error instanceof Error && _error.message.includes('BOARD_SNAPSHOT_STALE')) {
                resetPagination();
                void queryClient.invalidateQueries({ queryKey: workbenchBoardQueryKey(variables.quickFilter, variables.currentStageOnly) });
                return;
            }
            setLoadMoreErrorStatus(variables.status);
            if (mode === 'board') showNotification({ type: 'warning', message: '更多卡片加载失败，请稍后再试' });
        },
        onSettled: (_data, _error, variables) => { if (variables.session === paginationSessionRef.current) loadingColumnRef.current = null; },
    });

    const columnsByStatus = useMemo(
        () => new Map((displayedBoard?.columns ?? []).map((column) => [column.status, consolidateWorkbenchColumnGroups(column)])),
        [displayedBoard],
    );
    const allColumns = useMemo(
        () => BOARD_COLUMNS.filter(({ status }) => showCompleted || status !== 'completed').map(({ status }) => columnsByStatus.get(status) ?? { status, count: 0, groups: [] }),
        [columnsByStatus, showCompleted],
    );
    const focusColumns = useMemo(() => showAllTasks ? allColumns : filterWorkbenchFocusColumns(allColumns, focusTime), [allColumns, showAllTasks, focusTime]);
    const columns = useMemo(() => searchWorkbenchColumns(focusColumns, keyword), [focusColumns, keyword]);
    const independentDetailId = searchParams.get('independentTask');
    const onDetailVisible = useCallback((type: string, openedId: string) => {
        const expectedIds: Record<string, string | null | undefined> = {
            mission: independentDetailId, bug: bugDetailId, project: projectDetailId,
            task: detailWorkItemId, requirement: detailWorkItemId ? undefined : requirementId,
        };
        if (expectedIds[type] !== openedId) return;
        const openedEntity = type === 'mission' ? 'task' : type;
        const sourceCard = columns.flatMap(column => column.groups.flatMap(group => group.cards)).find(card => card.id === openedId || card.bug?.id === openedId);
        reportWorkbenchEvent(WORKBENCH_EVENTS.DETAIL_OPEN, {
            entity_type: openedEntity,
            task_kind: sourceCard?.taskKind ?? detailWorkItemQuery.data?.taskKind ?? detailSourceRef.current.task_kind,
            lane: sourceCard?.status ?? detailSourceRef.current.lane,
            target: `${openedEntity}_drawer`,
        });
    }, [independentDetailId, bugDetailId, projectDetailId, detailWorkItemId, requirementId, columns, detailWorkItemQuery.data?.taskKind]);
    const groupKeys = allColumns.flatMap(column => column.groups.map(group => workbenchGroupKey(column.status, group)));
    const previousGroupKeysRef = useRef<string[]>([]);
    useEffect(() => {
        const previousGroupKeys = previousGroupKeysRef.current;
        const wereAllGroupsCollapsed = previousGroupKeys.length > 0
            && previousGroupKeys.every(key => collapsedGroups.has(key));
        if (wereAllGroupsCollapsed && groupKeys.some(key => !collapsedGroups.has(key))) {
            setCollapsedGroups(current => new Set([...current, ...groupKeys]));
        }
        previousGroupKeysRef.current = groupKeys;
    }, [groupKeys, collapsedGroups]);
    const collapsed = groupKeys.length > 0 && groupKeys.every(key => collapsedGroups.has(key));
    const toggleAllGroups = () => {
        setCardLocationRequest(null);
        setCollapsedGroups(current => {
            const next = new Set(current);
            for (const key of groupKeys) {
                if (collapsed) next.delete(key); else next.add(key);
            }
            return next;
        });
    };
    const users = usersQuery.data?.list ?? EMPTY_USERS;

    const loadNextColumn = useCallback((status: BoardStatus, cursor: string) => {
        if (showingPreviousBoard || boardQuery.isFetching || activeCard || transitionFeedback.phase === 'pending' || loadingColumnRef.current) return;
        loadingColumnRef.current = status;
        loadMore.mutate({ status, cursor, quickFilter, currentStageOnly, session: paginationSessionRef.current });
    }, [activeCard, loadMore, transitionFeedback.phase, quickFilter, currentStageOnly, boardQuery.isFetching, showingPreviousBoard]);

    // Calendar and search need all pages, including matches outside the initially loaded lanes.
    const lastCalendarPage = useRef('');
    useEffect(() => {
        const next = allColumns.find(column => column.hasMore && column.nextCursor);
        if ((mode !== 'calendar' && !searching) || !next?.nextCursor) {
            lastCalendarPage.current = '';
            return;
        }
        if (showingPreviousBoard || boardQuery.isFetching || activeCard || transitionFeedback.phase === 'pending'
            || loadMoreErrorStatus || loadMore.isPending || loadingColumnRef.current || scheduleMutation.isPending) return;
        const pageKey = JSON.stringify([quickFilter, paginationSessionRef.current, next.status, next.nextCursor]);
        if (lastCalendarPage.current === pageKey) return;
        lastCalendarPage.current = pageKey;
        loadNextColumn(next.status, next.nextCursor);
    }, [allColumns, mode, searching, showingPreviousBoard, boardQuery.isFetching, activeCard, transitionFeedback.phase,
        loadMoreErrorStatus, loadMore.isPending, scheduleMutation.isPending, quickFilter, loadNextColumn]);

    const pendingIndependentOpen = useRef<symbol | null>(null);
    useEffect(() => () => { pendingIndependentOpen.current = null; }, [searchParams]);

    const updateParams = useCallback((updates: Record<string, string | undefined>) => {
        pendingIndependentOpen.current = null;
        const next = new URLSearchParams(searchParams);
        Object.entries(updates).forEach(([key, value]) => value ? next.set(key, value) : next.delete(key));
        setSearchParams(next, { replace: false });
    }, [searchParams, setSearchParams]);

    const openDetail = useCallback((target: Record<string, string | undefined>) => {
        updateParams({
            independentTask: undefined, requirement: undefined, workItem: undefined, workItemId: undefined,
            bug: undefined, project: undefined, cardId: undefined, comment: undefined, parentComment: undefined,
            requirementFullscreen: undefined, bugFullscreen: undefined, projectFullscreen: undefined,
            ...target,
        });
    }, [updateParams]);

    const openCard = useCallback((card: BoardCard) => {
        reportWorkbenchEvent(WORKBENCH_EVENTS.CARD_CLICK, { lane: card.status });
        detailSourceRef.current = { lane: card.status, task_kind: card.taskKind ?? '' };
        if (card.source === 'independent') {
            const request = Symbol();
            pendingIndependentOpen.current = request;
            void getTaskGateway().then(gateway => gateway.get(taskContext, card.id)).then(task => {
                if (pendingIndependentOpen.current === request) {
                    markDetail({ type: 'mission', id: card.id }, 'workbench');
                    openDetail({ independentTask: card.id, spaceId: task.spaceId });
                }
            }).catch(() => {
                if (pendingIndependentOpen.current === request) showNotification({ type: 'error', message: '任务加载失败，请重试' });
            });
            return;
        }
        const target = resolveWorkbenchCardOpenTarget(card);
        if (!target) {
            showNotification({ type: 'information', message: card.kind === 'bug' ? '当前工作项缺少 Bug 信息，无法打开详情' : '该工作项未关联需求，暂无可展示的详情' });
            return;
        }
        if (target.kind === 'bug') {
            markDetail({ type: 'bug', id: target.bugId }, 'workbench');
            openDetail({ bug: target.bugId, comment: target.commentId });
            return;
        }
        markDetail({ type: target.workItemId ? 'task' : 'requirement', id: target.workItemId || target.requirementId }, 'workbench');
        openDetail({ requirement: target.requirementId, workItem: target.workItemId, comment: target.commentId });
    }, [openDetail, taskContext]);

    const closeDetail = () => {
        void refreshBoardMembership();
        updateParams({ requirement: undefined, workItem: undefined, cardId: undefined, comment: undefined, parentComment: undefined });
    };

    const showRequirementDetail = () => {
        updateParams({ workItem: undefined, comment: undefined, parentComment: undefined });
    };

    const closeBugDetail = () => {
        void refreshBoardMembership();
        updateParams({ bug: undefined, bugFullscreen: undefined, comment: undefined, parentComment: undefined });
    };

    const closeProjectDetail = () => {
        updateParams({ project: undefined, comment: undefined, parentComment: undefined });
    };

    const finishDrag = useCallback(() => {
        setActiveCard(null);
        setOverStatus(null);
        setDragOverlayWidth(undefined);
    }, []);
    const finishCardLocation = useCallback((cardId: string) => {
        setLocatedCardId(cardId);
        if (locatedCardTimerRef.current !== null) window.clearTimeout(locatedCardTimerRef.current);
        locatedCardTimerRef.current = window.setTimeout(() => {
            setCardLocationRequest((current) => current?.cardId === cardId ? null : current);
            setLocatedCardId((current) => current === cardId ? null : current);
            locatedCardTimerRef.current = null;
        }, WORKBENCH_LOCATED_CARD_HIGHLIGHT_DURATION_MS);
    }, []);
    useEffect(() => () => {
        if (locatedCardTimerRef.current !== null) window.clearTimeout(locatedCardTimerRef.current);
    }, []);

    const startCardDrag = useCallback((event: DragStartEvent) => {
        if (showingPreviousBoard || transitionFeedback.phase === 'pending') return;
        const source = event.operation.source;
        const card = source?.data.card as BoardCard | undefined;
        if (!card) return;
        reportWorkbenchEvent(WORKBENCH_EVENTS.CARD_DRAG_START, { entity_type: card.kind, task_kind: card.taskKind ?? '', from_lane: card.status });
        setActiveCard(card);
        setOverStatus(null);
        setDragOverlayWidth(source?.element?.getBoundingClientRect().width);
    }, [transitionFeedback.phase, showingPreviousBoard]);
    const overCardColumn = useCallback((event: DragOverEvent) => {
        const target = event.operation.target;
        const targetCard = target?.data.card as BoardCard | undefined;
        setOverStatus((target?.data.status as BoardStatus | undefined) ?? targetCard?.status ?? null);
    }, []);
    const changeCardStatus = useCallback((card: BoardCard, targetStatus: BoardStatus) => {
        if (showingPreviousBoard) return false;
        const request = resolveWorkbenchDrop(card, targetStatus);
        if (!request) return false;
        setCardLocationRequest({ cardId: request.cardId, targetStatus: request.targetStatus });
        transition.mutate({ ...request, quickFilter, session: filterSessionRef.current, analyticsCard: { kind: card.kind, taskKind: card.taskKind } });
        return true;
    }, [transition, quickFilter, showingPreviousBoard]);
    const finishCardDrag = useCallback((event: DragEndEvent) => {
        const card = (event.operation.source?.data.card as BoardCard | undefined) ?? activeCard;
        const targetCard = event.operation.target?.data.card as BoardCard | undefined;
        const target = (event.operation.target?.data.status as BoardStatus | undefined) ?? targetCard?.status ?? overStatus;
        const drop = resolveWorkbenchDrop(card, target);
        finishDrag();
        if (event.canceled) return;
        if (!drop) {
            if (card && target === card.status) reportWorkbenchEvent(WORKBENCH_EVENTS.CARD_DRAG_DROP_RESULT, { entity_type: card.kind, task_kind: card.taskKind ?? '', from_lane: card.status, to_lane: card.status, changed: false, reorder_only: false });
            if (card && target && target !== card.status && !resolveWorkbenchDrop(card, target)) {
                showNotification({ type: 'warning', message: isWorkbenchBugRetrospectiveDrop(card, target) ? '生产、灰度Bug请在Bug详情页补充复盘字段与更新状态' : target === 'pending_review' && card.kind !== 'bug' ? '待完成由系统检测到交付物后自动进入' : '当前状态不支持该移动' });
            }
            return;
        }
        changeCardStatus(card!, drop.targetStatus);
    }, [activeCard, changeCardStatus, finishDrag, overStatus]);
    const changeQuickFilter = (next: WorkbenchQuickFilter) => {
        if (next === quickFilter) return;
        filterSessionRef.current += 1;
        reportWorkbenchEvent(WORKBENCH_EVENTS.FILTER_SELECT, { filter_key: next });
        setFilterQueryActive(true);
        setQuickFilter(next);
        resetPagination();
        setCardLocationRequest(null);
        setLocatedCardId(null);
        finishDrag();
        setTransitionFeedback({ phase: 'idle' });
    };
    const changePreferences = (next: WorkbenchPreferences) => {
        setCardLocationRequest(null);
        setLocatedCardId(null);
        finishDrag();
        savePreferences({ ...next, currentStageOnly: false });
    };
    const refreshFromMenu = async () => {
        resetPagination();
        const result = await boardQuery.refetch();
        showNotification({ type: result.isError ? 'error' : 'success', message: result.isError ? '刷新失败，请重试' : '工作台已刷新' });
    };
    const changePreferencesRef = useRef(changePreferences);
    changePreferencesRef.current = changePreferences;
    const preferencesOwnerRef = useRef(currentUserId);
    preferencesOwnerRef.current = currentUserId;
    const resetPreferences = () => {
        const previous = { ...preferences };
        const owner = currentUserId;
        changePreferences({ ...DEFAULT_WORKBENCH_PREFERENCES });
        showNotification({ id: 'workbench-reset-preferences', type: 'success', position: 'top-center', autoClose: 5000,
            message: <span className="flex items-center gap-3">已恢复默认显示设置<button type="button" className="pointer-events-auto cursor-pointer rounded-full px-2 py-1 text-[var(--color-text-text-primary)] hover:bg-[var(--color-bg-secondary)]" onClick={() => {
                if (preferencesOwnerRef.current === owner) changePreferencesRef.current(previous);
                hideNotification('workbench-reset-preferences');
            }}>撤销</button></span> });
    };
    const retry = refreshBoard;
    const isError = boardQuery.isError;
    useUsageExposure('workbench_mode_view', displayedBoard && (!isError || filterQueryActive) ? mode : undefined,
        { mode, entry: tourStep !== null && tourStep >= 1 && tourStep <= 3 ? 'tour' : modeEntry.current });
    const filterEmpty = quickFilter !== 'all' && boardQuery.isSuccess && !boardQuery.isFetching
        && focusColumns.every(column => column.count === 0);
    const filterFeedback = filterPending
        ? (showingPreviousBoard ? '正在更新筛选，暂时显示上次结果' : '正在更新筛选…')
        : filterFailed ? (showingPreviousBoard ? '筛选更新失败，当前显示上次结果' : '筛选更新失败')
            : filterEmpty ? '当前筛选下暂无数据' : '';

    const searchPending = searching && (boardQuery.isFetching || allColumns.some(column => column.hasMore));
    const searchControl = <SearchInput className={MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME}
        styles={MANAGEMENT_LIST_SEARCH_INPUT_STYLES} iconVariant="management-list" size="xs" h={32}
        htmlType="search" aria-label="搜索工作项" placeholder="搜索标题 / 编号 / 需求"
        value={keyword} onChange={event => setKeyword(event.currentTarget.value)} onClear={() => setKeyword('')}
        loading={searchPending && !loadMoreErrorStatus} />;
    const filterControl = <WorkbenchQuickFilterControl value={quickFilter} pending={filterPending} onChange={changeQuickFilter} />;
    const searchFeedback = searching ? loadMoreErrorStatus ? '搜索结果尚未加载完整，请重试'
        : searchPending ? '正在搜索全部事项…' : columns.some(column => column.count > 0)
            ? `找到 ${columns.reduce((total, column) => total + column.count, 0)} 项` : '未找到匹配事项' : '';

    return (
        <DetailVisible.Provider value={onDetailVisible}>
            {searchParams.get('independentTask') && <Suspense fallback={null}><TaskDrawer context={taskContext} taskId={searchParams.get('independentTask')!} onClose={() => updateParams({ independentTask: undefined, comment: undefined, parentComment: undefined })} /></Suspense>}
            <WorkbenchPageFrame actions={<WorkbenchMoreMenu tourOpen={tourStep === 5} preferences={preferences} onChange={changePreferences}
                onRefresh={() => void refreshFromMenu()} onReset={resetPreferences} refreshing={boardQuery.isFetching}
                disabled={titleMutation.isPending || scheduleMutation.isPending || assigneeMutation.isPending || transition.isPending || !!activeCard} />}>
                <nav className="workbench-view-toolbar flex min-h-10 shrink-0 flex-wrap items-center gap-x-3 gap-y-1" aria-label="工作台视图">
                    <ManagementTabs
                        ariaLabel="展示模式"
                        items={Object.entries(modes).map(([value, label]) => ({ value, label }))}
                        value={mode}
                        onChange={value => selectMode(value as WorkbenchMode)}
                    />
                    <div className="workbench-filter-feedback" role="status" aria-live="polite">
                        <span title={filterFeedback || searchFeedback}>{filterFeedback || searchFeedback}</span>
                        {searching && loadMoreErrorStatus && <button type="button" onClick={retry}>重试搜索</button>}
                        {filterFailed && <button type="button" onClick={retry}>重试筛选</button>}
                        {filterEmpty && <button type="button" onClick={() => changeQuickFilter('all')}>清除筛选</button>}
                    </div>
                </nav>
                {mode === 'board' && <div className="wbv-view-tools" role="group" aria-label="看板工具栏">
                    {searchControl}{filterControl}<div className="wbv-spacer" />
                    <Tooltip label={collapsed ? '一键展开' : '一键收起'} position="top" events={{ hover: true, focus: true, touch: false }}>
                            <button
                                type="button"
                                aria-label={collapsed ? '一键展开' : '一键收起'}
                                aria-expanded={!collapsed}
                                className={`${MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME} workbench-collapse-button me-1`}
                                disabled={showingPreviousBoard}
                                onClick={toggleAllGroups}
                            >
                                <WorkbenchExpandIcon size={14} collapsed={collapsed} />
                            </button>
                        </Tooltip>
                </div>}
                {isError && !(filterQueryActive && displayedBoard) ? (
                <div className="flex h-full flex-col items-center justify-center gap-3"><EmptyState label="数据加载失败" className="py-0" /><Button onClick={retry} leftSection={<RotateCcw size={14} />}>重新加载</Button></div>
            ) : (
                !displayedBoard && boardQuery.isLoading ? <WorkbenchBoardSkeleton /> : mode !== 'board' ? (
                    <div className="wbv-panel" aria-busy={filterPending || undefined}>
                        {mode === 'list' ? <WorkbenchListView userId={currentUserId} readOnly={showingPreviousBoard} toolbar={<>{searchControl}{filterControl}</>} columns={columns} users={users} onOpen={openCard}
                            onOpenRequirement={(requirementId, title, status) => {
                                reportWorkbenchEvent(WORKBENCH_EVENTS.REQUIREMENT_TITLE_CLICK, { req_title: title });
                                markDetail({ type: 'requirement', id: requirementId }, 'workbench');
                                detailSourceRef.current = { lane: status, task_kind: '' };
                                openDetail({ requirement: requirementId });
                            }}
                            busy={scheduleMutation.isPending || assigneeMutation.isPending}
                            saveOwners={(card, assignee) => assigneeMutation.mutateAsync({ card, assignee, quickFilter, inlineFeedback: true })}
                            saveSchedule={(card, scheduleStart, scheduleEnd) => scheduleMutation.mutateAsync({ card, scheduleStart, scheduleEnd, quickFilter, inlineFeedback: true })} />
                            : <WorkbenchCalendarView readOnly={showingPreviousBoard} searchControl={searchControl} filterControl={filterControl} scope={quickFilter} columns={columns} onOpen={openCard} busy={scheduleMutation.isPending}
                                loading={boardQuery.isFetching || showingPreviousBoard} loadFailed={!!loadMoreErrorStatus}
                                save={(card, scheduleStart, scheduleEnd) => scheduleMutation.mutateAsync({ card, scheduleStart, scheduleEnd, quickFilter, inlineFeedback: true })} />}
                        {columns.filter(c => c.hasMore && c.nextCursor).map(c => <button className="wbv-control" key={c.status}
                            disabled={loadMore.isPending || boardQuery.isFetching} onClick={() => loadNextColumn(c.status, c.nextCursor!)}>
                            {loadMoreErrorStatus === c.status ? '加载失败，点击重试：' : loadMore.isPending && loadMore.variables?.status === c.status ? '正在加载：' : '加载更多'}{BOARD_COLUMNS.find(s => s.status === c.status)?.label}事项</button>)}
                    </div>
                ) : (
                    <DragDropProvider sensors={WORKBENCH_DND_SENSORS} onDragStart={startCardDrag} onDragOver={overCardColumn} onDragEnd={finishCardDrag}>
                        <div className="workbench-board-frame min-h-0 flex-1 overflow-hidden" data-previous-results={showingPreviousBoard || undefined} aria-busy={filterPending || undefined} {...(showingPreviousBoard ? { inert: '' } : {})}><div className="h-full overflow-x-auto overflow-y-hidden"><div className={`workbench-board-grid grid h-full box-border ${showCompleted ? 'min-w-[1080px] grid-cols-4' : 'min-w-[810px] grid-cols-3'}`}>
                            {columns.map((column) => (
                                <BoardColumnView
                                    key={column.status}
                                    column={column}
                                    collapsedGroups={collapsedGroups}
                                    onColumnExpandedChange={onColumnExpandedChange}
                                    onGroupExpandedChange={onGroupExpandedChange}
                                    activeCard={activeCard}
                                    transitionFeedback={transitionFeedback}
                                    locateCardId={cardLocationRequest?.targetStatus === column.status ? cardLocationRequest.cardId : null}
                                    locatedCardId={locatedCardId}
                                    users={users}
                                    onOpen={openCard}
                                    onOpenRequirement={(requirementId) => { markDetail({ type: 'requirement', id: requirementId }, 'workbench'); detailSourceRef.current = { lane: column.status, task_kind: '' }; openDetail({ requirement: requirementId }); }}
                                    onTitleChange={(card, title) => titleMutation.mutate({ card, title, quickFilter })}
                                    onScheduleChange={(card, scheduleStart, scheduleEnd) => scheduleMutation.mutateAsync({ card, scheduleStart, scheduleEnd, quickFilter })}
                                    onAssigneeChange={(card, assignee) => assigneeMutation.mutateAsync({ card, assignee, quickFilter })}
                                    onCardLocated={finishCardLocation}
                                    onLoadMore={loadNextColumn}
                                    loadingMore={loadMore.isPending && loadMore.variables?.session === paginationSessionRef.current && loadMore.variables?.status === column.status}
                                    loadMorePaused={showingPreviousBoard || boardQuery.isFetching || Boolean(activeCard) || transitionFeedback.phase === 'pending'}
                                    loadMoreFailed={loadMoreErrorStatus === column.status}
                                />
                            ))}
                        </div></div></div>
                        <DragOverlay dropAnimation={{ duration: 180, easing: 'cubic-bezier(0.2, 0, 0, 1)' }}>
                            {(source) => {
                                const card = source.data.card as BoardCard | undefined;
                                return card ? (
                                    <div style={{ width: dragOverlayWidth }}>
                                        <WorkbenchCardDragPreview card={card} />
                                    </div>
                                ) : null;
                            }}
                        </DragOverlay>
                    </DragDropProvider>
                )
                )}
            </WorkbenchPageFrame>

            {canOpenDetail && <RequirementDetailPreviewDrawer
                open={Boolean(detail)}
                requirementId={detail?.requirementId}
                initialSelectedCardId={searchParams.get('cardId') || undefined}
                initialWorkItemId={detail?.workItemId}
                initialCommentId={detail?.commentId}
                initialParentCommentId={detail?.parentCommentId}
                closeInitialWorkItemOnExit
                onInitialWorkItemBackToRequirement={showRequirementDetail}
                requirementIds={[]}
                showNavigation={false}
                width="70vw"
                closeOnClickOutside
                withOverlay
                overlayStyle={{ background: 'transparent' }}
                onOpenChange={(open) => { if (!open) closeDetail(); }}
            />}
            <Suspense fallback={null}>
                <BugDetailPreviewDrawer
                    open={Boolean(bugDetailId)}
                    bugId={bugDetailId}
                    initialCommentId={bugDetailId ? searchParams.get('comment') || undefined : undefined}
                    initialParentCommentId={bugDetailId ? searchParams.get('parentComment') || undefined : undefined}
                    showNavigation={false}
                    width="70vw"
                    closeOnClickOutside
                    withOverlay
                    overlayStyle={{ background: 'transparent' }}
                    onOpenChange={(open) => { if (!open) closeBugDetail(); }}
                />
                <ProjectDetailDrawer
                    open={Boolean(projectDetailId)}
                    projectId={projectDetailId}
                    initialCommentId={projectDetailId ? searchParams.get('comment') || undefined : undefined}
                    initialParentCommentId={projectDetailId ? searchParams.get('parentComment') || undefined : undefined}
                    onClose={closeProjectDetail}
                    onOpenProject={(id) => { markDetail({ type: 'project', id }, 'workbench'); updateParams({ project: id, comment: undefined, parentComment: undefined }); }}
                />
            </Suspense>
        </DetailVisible.Provider>
    );
}
