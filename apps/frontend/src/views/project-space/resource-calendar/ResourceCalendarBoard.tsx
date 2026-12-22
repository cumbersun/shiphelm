import { usePublishPageSnapshot } from '@/views/codrive-agent/context/pageSnapshot';
import '@/components/advanced-entity/AdvancedFilterPopover.css';
/**
 * @file src/views/project-space/resource-calendar/ResourceCalendarBoard.tsx
 * @module project-space/resource-calendar（资源日历）
 * @description 资源日历排期看板详情页：视图筛选（人员/日期/关键词）、人员排期网格、需求预览与 BUG 抽屉，被 ViewListPage.tsx 引用。
 * @owner miquel-fe
 */
import { independentScheduleRows } from '../task-management/taskProjections';
import { taskMockEnabled, useIndependentTasks, useTaskContext, useTaskOptions } from '../task-management/taskManagementRuntime';
import { IndependentScheduleRows } from '../task-management/IndependentScheduleRows';
import { ResourceCalendarSkeleton } from '@/ui/ContentSkeletons';
import {
    lazy,
    Suspense,
    useCallback,
    useEffect,
    useMemo,
    useRef,
    useState,
    type MouseEvent,
} from 'react';
import {
    Button as GateButton,
    Checkbox as GateCheckbox,
    Skeleton,
    Tooltip as GateTooltip,
    showNotification,
} from '@gate/gate-ui';
import { IconTarget, IconInfoCircle, IconChevronRight } from '@/ui/icons';
import dayjs, { type Dayjs } from 'dayjs';
import { useLocation, useNavigate, useSearchParams } from 'react-router-dom';
import {
    splitSchedulePeopleGroupValues,
    buildScheduleSearchFilter,
    useScheduleDataQuery,
    useScheduleViewQuery,
    useUpdateScheduleViewMutation,
    type ScheduleBug,
    type ScheduleDemand,
    type SchedulePerson,
} from '@/api/scheduleCalendarApi';
import { useBlankAreaClickGuard } from '@/utils/blankAreaClick';
import { SearchInput } from '@/ui';
import styles from '../ProjectSpaceManagementRenewal.module.css';
import { MANAGEMENT_LIST_SECTION_CLASS_NAME, MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME, MANAGEMENT_LIST_SEARCH_INPUT_STYLES } from '@/components/advanced-entity/managementListStyles';
import { BugDetailPreviewDrawer } from '@/views/project-space/bugs/BugDetailPreviewDrawer';
import { buildBugDetailFullPagePath } from '@/views/project-space/bugs/bugDetailPreview';
import { RequirementDetailPreviewDrawer } from '@/views/requirement-lifecycle/RequirementDetailPreviewDrawer';
import {
    buildRequirementDetailFullPagePath,
    buildRequirementWorkItemExecutionPath,
    mergeRequirementDrawerShareSearchParams,
    readOpenedRequirementId,
    resolveRequirementDetailPreviewAction,
} from '@/views/requirement-lifecycle/requirementDetailPreview';
import {
    BOARD_COMPACT_DATE_COLUMN_WIDTH,
    BOARD_MAX_VISIBLE_DAYS,
    BOARD_PERSON_COLUMN_WIDTH,
    BOARD_RELAXED_DATE_COLUMN_WIDTH,
    EMPTY_SCHEDULE_PEOPLE,
    type ActiveScheduleRequirementPreview,
    type BoardDensity,
    type ScheduleDemandHoverState,
} from './types';
import {
    canViewScheduleDemand,
    flattenUnscheduledDemandRows,
    type UnscheduledDemandTableRow,
    clearScheduleDemandHoverTimer,
    createScheduleDemandHoverState,
    getScheduleViewDateRange,
    getScheduleViewInitialOptions,
    getScheduleViewPeopleValues,
    isBoardToday,
    isSameScheduleFilterSnapshot,
    normalizeScheduleFilterSnapshot,
    schedulePersonToOption,
    shouldHideScheduleDemandHover,
    sortScheduleBugs,
} from './utils';
import { BoardDateRangeFilter } from './BoardDateRangeFilter';
import { PeopleGroupSelect } from './PeopleGroupSelect';
import { ScheduleBoardGrid } from './ScheduleBoardGrid';
import { ScheduleDemandHoverFloating } from './ScheduleDemandHover';

const TaskDrawer = lazy(() => import('../task-management/TaskDrawer').then(module => ({ default: module.TaskDrawer })));

function ResourceCalendarBoardBreadcrumbSeparator() {
    return (
        <span className="resource-calendar-board-breadcrumb-separator" aria-hidden="true">
            <IconChevronRight size={16} stroke={1.5} />
        </span>
    );
}

interface ResourceCalendarBoardProps {
    viewId: string;
    spaceId?: string;
    onBack: () => void;
}

export function ResourceCalendarBoard({
    viewId,
    spaceId,
    onBack,
}: ResourceCalendarBoardProps) {
    const taskContext = useTaskContext(spaceId);
    const independentQuery = useIndependentTasks(taskContext, taskMockEnabled);
    const taskOptions = useTaskOptions(taskContext);
    const navigate = useNavigate();
    const location = useLocation();
    const [searchParams, setSearchParams] = useSearchParams();
    const viewQuery = useScheduleViewQuery(viewId);
    const updateViewMutation = useUpdateScheduleViewMutation();
    const effectiveView = viewQuery.data;
    const fallbackDateRange: [Dayjs, Dayjs] = [dayjs().startOf('day'), dayjs().startOf('day').add(27, 'day')];
    const [showCompleted, setShowCompleted] = useState(() => {
        try {
            const stored = window.localStorage.getItem(`aicp:resource-calendar:view-${viewId}`);
            if (stored) {
                const parsed = JSON.parse(stored);
                return parsed.showCompleted ?? false;
            }
        } catch {
            // Ignore storage errors
        }
        return false;
    });
    const [boardDensity, setBoardDensity] = useState<BoardDensity>(() => {
        try {
            const stored = window.localStorage.getItem(`aicp:resource-calendar:view-${viewId}`);
            if (stored) {
                const parsed = JSON.parse(stored);
                return (parsed.boardDensity === 'compact' || parsed.boardDensity === 'relaxed') ? parsed.boardDensity : 'compact';
            }
        } catch {
            // Ignore storage errors
        }
        return 'compact';
    });
    const [peopleFilterIds, setPeopleFilterIds] = useState<string[] | null>(null);
    const [dateRange, setDateRange] = useState<[Dayjs, Dayjs] | null>(null);
    const [boardKeyword, setBoardKeyword] = useState('');
    const [collapsedDemandKeys, setCollapsedDemandKeys] = useState<Set<string>>(() => new Set());
    // 从未排期面板打开时，需求详情抽屉可在该人员的未排期需求间上一条/下一条切换
    const [previewRequirementIds, setPreviewRequirementIds] = useState<string[]>([]);
    const [activeBugId, setActiveBugId] = useState<string | null>(null);
    const [previewBugIds, setPreviewBugIds] = useState<string[]>([]);
    const previewRequirementId = readOpenedRequirementId(searchParams);
    const previewWorkItemId = searchParams.get('workItemId')?.trim() || undefined;
    const activeRequirementPreview: ActiveScheduleRequirementPreview | null = previewRequirementId
        ? { requirementId: previewRequirementId, workItemId: previewWorkItemId }
        : null;
    const [hoverDemand, setHoverDemand] = useState<ScheduleDemandHoverState | null>(null);
    const [showTodayShortcut, setShowTodayShortcut] = useState(false);
    const hoverDemandTimerRef = useRef<number | null>(null);
    const pendingHoverDemandRef = useRef<ScheduleDemandHoverState | null>(null);
    const boardScrollRef = useRef<HTMLDivElement | null>(null);
    const dateColumnWidth = boardDensity === 'compact'
        ? BOARD_COMPACT_DATE_COLUMN_WIDTH
        : BOARD_RELAXED_DATE_COLUMN_WIDTH;
    const activePeopleFilterIds = peopleFilterIds ?? [];
    const peopleFilter = splitSchedulePeopleGroupValues(activePeopleFilterIds);
    const originalPeopleFilterIds = effectiveView ? getScheduleViewPeopleValues(effectiveView) : [];
    const originalDateRange = effectiveView ? getScheduleViewDateRange(effectiveView) ?? fallbackDateRange : null;
    const originalFilterSnapshot = normalizeScheduleFilterSnapshot(originalPeopleFilterIds, originalDateRange);
    const currentFilterSnapshot = normalizeScheduleFilterSnapshot(activePeopleFilterIds, dateRange);
    const isBoardFilterDirty = Boolean(
        effectiveView
        && peopleFilterIds
        && dateRange
        && !isSameScheduleFilterSnapshot(currentFilterSnapshot, originalFilterSnapshot),
    );
    const calendarQuery = {
        spaceId,
        keyword: boardKeyword,
        startDate: dateRange?.[0]?.format('YYYY-MM-DD'),
        endDate: dateRange?.[1]?.format('YYYY-MM-DD'),
        userIds: peopleFilter.userIds,
        groupIds: peopleFilter.groupIds,
        includeCompleted: showCompleted,
    };
    const calendarReady = Boolean(effectiveView?.id === viewId && peopleFilterIds && dateRange);
    usePublishPageSnapshot({
        filters: { scheduleViewId: viewId, ...calendarQuery },
        object: activeBugId ? { type: 'bug', id: activeBugId } : undefined,
        read: calendarReady ? { tool: 'codrive.schedule.query', args: {
            scope: 'resource_calendar', view_id: viewId, filter: buildScheduleSearchFilter(calendarQuery), page: 1, limit: 20,
        } } : { unavailable: '资源日历视图尚未加载' },
    });
    const scheduleDataQuery = useScheduleDataQuery(calendarQuery, { enabled: calendarReady });
    const schedulePeople = scheduleDataQuery.data?.people ?? EMPTY_SCHEDULE_PEOPLE;
    const projectedMissionIds = useMemo(
        () => new Set(schedulePeople.flatMap((person) => (person.missions ?? []).map((mission) => mission.missionId))),
        [schedulePeople],
    );
    const independentTasksWithoutScheduleProjection = useMemo(
        () => taskMockEnabled ? (independentQuery.data ?? []).filter((task) => !projectedMissionIds.has(task.id)) : [],
        [independentQuery.data, projectedMissionIds],
    );
    // 群组带入的未排期成员也已在看板展示，必须补入人员搜索候选。
    const boardPeopleFilterOptions = useMemo(
        () => schedulePeople.map(schedulePersonToOption),
        [schedulePeople],
    );
    const initialPeopleFilterOptions = useMemo(
        () => [...(effectiveView ? getScheduleViewInitialOptions(effectiveView) : []), ...boardPeopleFilterOptions],
        [effectiveView, boardPeopleFilterOptions],
    );
    const visibleBoardDates = useMemo(() => {
        const start = dateRange?.[0] ?? fallbackDateRange[0];
        const end = dateRange?.[1] ?? fallbackDateRange[1];
        const dayCount = Math.min(Math.max(end.diff(start, 'day') + 1, 1), BOARD_MAX_VISIBLE_DAYS);
        return Array.from({ length: dayCount }, (_, index) => start.add(index, 'day'));
    }, [dateRange]);
    const boardRangeStart = visibleBoardDates[0] ?? fallbackDateRange[0];
    const boardRangeEnd = visibleBoardDates[visibleBoardDates.length - 1] ?? fallbackDateRange[1];
    const independentUserIds = peopleFilter.groupIds.length ? [...new Set([...peopleFilter.userIds, ...schedulePeople.map(person => person.userId)])] : peopleFilter.userIds;
    const visibleIndependentRows = independentScheduleRows(independentTasksWithoutScheduleProjection, { start: boardRangeStart.format('YYYY-MM-DD'), end: boardRangeEnd.format('YYYY-MM-DD'), userIds: independentUserIds, restrictUsers: Boolean(peopleFilter.groupIds.length || peopleFilter.userIds.length), keyword: boardKeyword, includeCompleted: showCompleted });
    const visiblePeopleCount = new Set([...schedulePeople.map(person => person.userId), ...visibleIndependentRows.map(row => row.task.assigneeId)]).size;
    const todayIndex = visibleBoardDates.findIndex((date) => isBoardToday(date));

    const updateTodayShortcutVisibility = useCallback(() => {
        const scrollContainer = boardScrollRef.current;
        if (!scrollContainer || todayIndex < 0) {
            setShowTodayShortcut(false);
            return;
        }
        const todayCenter = BOARD_PERSON_COLUMN_WIDTH + todayIndex * dateColumnWidth + dateColumnWidth / 2;
        const visibleLeft = scrollContainer.scrollLeft + BOARD_PERSON_COLUMN_WIDTH;
        const visibleRight = scrollContainer.scrollLeft + scrollContainer.clientWidth;
        setShowTodayShortcut(todayCenter < visibleLeft || todayCenter > visibleRight);
    }, [dateColumnWidth, todayIndex]);

    const handleBoardScroll = useCallback(() => {
        const scrollContainer = boardScrollRef.current;
        if (scrollContainer) {
            scrollContainer.style.setProperty('--resource-calendar-scroll-left', `${scrollContainer.scrollLeft}px`);
        }
        updateTodayShortcutVisibility();
    }, [updateTodayShortcutVisibility]);

    const scrollBoardToToday = useCallback((behavior: ScrollBehavior = 'smooth') => {
        const scrollContainer = boardScrollRef.current;
        if (!scrollContainer || todayIndex < 0) return;
        const todayCenter = BOARD_PERSON_COLUMN_WIDTH + todayIndex * dateColumnWidth + dateColumnWidth / 2;
        scrollContainer.scrollTo({
            left: Math.max(todayCenter - scrollContainer.clientWidth / 2, 0),
            behavior,
        });
        window.requestAnimationFrame(updateTodayShortcutVisibility);
    }, [dateColumnWidth, todayIndex, updateTodayShortcutVisibility]);

    // Load initial filter state from view if no localStorage data
    // Load initial filter state from view defaults
    useEffect(() => {
        if (!effectiveView) return;
        setPeopleFilterIds(getScheduleViewPeopleValues(effectiveView));
        setDateRange(getScheduleViewDateRange(effectiveView) ?? fallbackDateRange);
    }, [
        effectiveView?.id,
        effectiveView?.filter?.timeRangeStart,
        effectiveView?.filter?.timeRangeEnd,
        effectiveView?.filter?.scopePersonIds?.join(','),
        effectiveView?.filter?.scopeGroupIds?.join(','),
    ]);


    useEffect(() => {
        try {
            window.localStorage.setItem(`aicp:resource-calendar:view-${viewId}`, JSON.stringify({
                showCompleted,
                boardDensity,
            }));
        } catch {
            // Ignore storage errors
        }
    }, [viewId, showCompleted, boardDensity]);

    useEffect(() => {
        if (todayIndex < 0) {
            setShowTodayShortcut(false);
            return;
        }
        const animationFrame = window.requestAnimationFrame(() => {
            scrollBoardToToday('auto');
        });
        return () => window.cancelAnimationFrame(animationFrame);
    }, [scrollBoardToToday, todayIndex, viewId]);

    const toggleDemandExpanded = (demandKey: string) => {
        setCollapsedDemandKeys((current) => {
            const next = new Set(current);
            if (next.has(demandKey)) {
                next.delete(demandKey);
            } else {
                next.add(demandKey);
            }
            return next;
        });
    };

    const scheduleDemandHover = (
        event: MouseEvent<HTMLElement>,
        demand: ScheduleDemand,
        person: SchedulePerson,
        personRole: string,
        taskCount: number,
    ) => {
        const hoverState = createScheduleDemandHoverState(event, demand, person, personRole, taskCount);
        clearScheduleDemandHoverTimer(hoverDemandTimerRef);
        pendingHoverDemandRef.current = hoverState;
        hoverDemandTimerRef.current = window.setTimeout(() => {
            setHoverDemand(hoverState);
            pendingHoverDemandRef.current = null;
            hoverDemandTimerRef.current = null;
        }, 800);
    };

    const hideDemandHover = () => {
        clearScheduleDemandHoverTimer(hoverDemandTimerRef);
        pendingHoverDemandRef.current = null;
        setHoverDemand(null);
    };

    const blankClickGuard = useBlankAreaClickGuard();

    const handleDemandHoverMove = (event: MouseEvent<HTMLElement>) => {
        if (shouldHideScheduleDemandHover(event, hoverDemand) || shouldHideScheduleDemandHover(event, pendingHoverDemandRef.current)) {
            hideDemandHover();
        }
    };

    const openRequirementPreview = (demand: ScheduleDemand, workItemId?: string) => {
        if (!canViewScheduleDemand(demand)) return;
        resolveRequirementDetailPreviewAction({
            requirementId: demand.requirementId,
            navigate,
            buildFullPagePath: (requirementId) => workItemId
                ? buildRequirementWorkItemExecutionPath(requirementId, workItemId, {
                    preserveCurrentSearch: true,
                    searchParams: spaceId ? { spaceId } : undefined,
                })
                : buildRequirementDetailFullPagePath(requirementId, {
                    preserveCurrentSearch: true,
                    searchParams: spaceId ? { spaceId } : undefined,
                }),
            openDrawer: () => {
                setSearchParams(
                    (prev) => mergeRequirementDrawerShareSearchParams(prev, {
                        previewRequirementId: demand.requirementId,
                        workItemId: workItemId ?? null,
                    }),
                    { replace: true },
                );
            },
        });
    };

    const openBarRequirementPreview = (demand: ScheduleDemand, workItemId?: string) => {
        setPreviewRequirementIds([]);
        openRequirementPreview(demand, workItemId);
    };

    const openUnscheduledRequirementPreview = (person: SchedulePerson, row: UnscheduledDemandTableRow) => {
        setPreviewRequirementIds(
            flattenUnscheduledDemandRows(person.unscheduledDemands ?? [])
                .filter((item) => canViewScheduleDemand(item))
                .map((item) => item.requirementId),
        );
        openRequirementPreview({
            requirementId: row.requirementId,
            title: row.title,
            status: row.status,
            phase: row.phase,
            canView: row.canView,
        });
    };

    const switchRequirementPreview = (requirementId: string) => {
        setSearchParams(
            (prev) => mergeRequirementDrawerShareSearchParams(prev, {
                previewRequirementId: requirementId,
                workItemId: null,
            }),
            { replace: true },
        );
    };

    const refreshScheduleData = useCallback(() => {
        void scheduleDataQuery.refetch();
    }, [scheduleDataQuery]);

    // 打开未排期面板时刷新一次，避免在其他页面排期后面板仍是旧数据
    const openUnscheduledPanel = useCallback(() => {
        refreshScheduleData();
    }, [refreshScheduleData]);

    const closeRequirementPreview = () => {
        setPreviewRequirementIds([]);
        setSearchParams(
            (prev) => mergeRequirementDrawerShareSearchParams(prev, {
                previewRequirementId: null,
                workItemId: null,
            }),
            { replace: true },
        );
        refreshScheduleData();
    };

    const handleResetBoardFilter = () => {
        if (!effectiveView) return;
        setPeopleFilterIds(getScheduleViewPeopleValues(effectiveView));
        setDateRange(getScheduleViewDateRange(effectiveView) ?? fallbackDateRange);
    };

    const handleSaveBoardFilter = async () => {
        if (!effectiveView || !dateRange) return;
        await updateViewMutation.mutateAsync({
            id: effectiveView.id,
            input: {
                filter: {
                    timeRangeStart: currentFilterSnapshot.timeRangeStart,
                    timeRangeEnd: currentFilterSnapshot.timeRangeEnd,
                    scopePersonIds: currentFilterSnapshot.scopePersonIds,
                    scopeGroupIds: currentFilterSnapshot.scopeGroupIds,
                },
            },
        });
        showNotification({ type: 'success', message: '筛选条件已保存' });
    };

    const openBugDetail = (person: SchedulePerson, bug: ScheduleBug) => {
        setPreviewBugIds(sortScheduleBugs(person.bugs ?? []).map((item) => item.bugId));
        setActiveBugId(bug.bugId);
    };

    const closeBugDetail = () => {
        setActiveBugId(null);
        setPreviewBugIds([]);
    };

    /**
     * 点看板空白：一次把详情抽屉全部收起（需求/任务详情、BUG 详情）。人员下拉面板在抽屉打开期间保留，抽屉收起后再点外部才收起。
     * 判据与需求管理共用，见 utils/blankAreaClick.ts。
     */
    const handleBoardBlankClick = (event: MouseEvent<HTMLDivElement>) => {
        if (!activeRequirementPreview && !activeBugId) return;
        if (!blankClickGuard.shouldClose(event)) return;
        if (activeRequirementPreview) closeRequirementPreview();
        closeBugDetail();
    };

    const openBugFullPage = () => {
        if (!activeBugId) return;
        const params = new URLSearchParams();
        params.set('returnTo', `${location.pathname}${location.search}`);
        if (spaceId) params.set('spaceId', spaceId);
        navigate(buildBugDetailFullPagePath(activeBugId, params));
    };

    if (viewQuery.isLoading && !effectiveView) {
        return (
            <div className={`resource-calendar-detail relative flex min-h-0 min-w-0 flex-1 flex-col ${styles.page} project-space-renewal-page`}>
                <div className={styles.surface}>
                    <div className="resource-calendar-board-titlebar flex items-center gap-3">
                        <GateButton type="text" size="xs" className="resource-calendar-board-breadcrumb-parent" onClick={onBack}>资源日历</GateButton>
                        <ResourceCalendarBoardBreadcrumbSeparator />
                        <span className="content-skeleton" aria-hidden="true"><Skeleton w={144} h={20} /></span>
                    </div>
                    <div className="resource-calendar-detail-body flex min-h-0 min-w-0 flex-1">
                        <section className={`${MANAGEMENT_LIST_SECTION_CLASS_NAME} resource-calendar-detail-card !gap-0 !p-0 !border-0`}>
                            <ResourceCalendarSkeleton />
                        </section>
                    </div>
                </div>
            </div>
        );
    }

    return (
        <div
            className={`resource-calendar-detail relative flex min-h-0 min-w-0 flex-1 flex-col ${styles.page} project-space-renewal-page`}
            onMouseDown={blankClickGuard.onMouseDown}
            onClick={handleBoardBlankClick}
        >
            <div className={styles.surface}>
            {isBoardFilterDirty ? (
                <div className="resource-calendar-board-dirty-banner">
                    <div className="flex min-w-0 items-center gap-2">
                        <IconInfoCircle size={14} stroke={1.5} aria-hidden className="resource-calendar-board-dirty-icon" />
                        <span className="truncate">当前视图存在本地变更</span>
                        <button
                            type="button"
                            className="resource-calendar-board-dirty-link"
                            disabled={updateViewMutation.isPending}
                            onClick={handleResetBoardFilter}
                        >
                            重置
                        </button>
                    </div>
                    {effectiveView?.enableWrite ? (
                        <GateButton
                            size="xs"
                            type="primary"
                            className="resource-calendar-board-dirty-save"
                            loading={updateViewMutation.isPending}
                            onClick={handleSaveBoardFilter}
                        >
                            保存
                        </GateButton>
                    ) : null}
                </div>
            ) : null}

            <div className="resource-calendar-board-titlebar flex flex-wrap items-center justify-between gap-3">
                <div className="flex min-w-0 items-center gap-2">
                    <GateButton
                        type="text"
                        size="xs"
                        className="resource-calendar-board-breadcrumb-parent"
                        onClick={onBack}
                    >
                        资源日历
                    </GateButton>
                    <ResourceCalendarBoardBreadcrumbSeparator />
                    <h1 className="resource-calendar-board-title m-0 truncate">
                        {effectiveView?.name ?? (viewQuery.isFetching ? '加载排期视图…' : '排期视图')}
                    </h1>
                </div>
                <div className="resource-calendar-board-titlebar-actions">
                    <GateCheckbox
                        checked={showCompleted}
                        label="显示已完成任务"
                        size={16}
                        textSize={14}
                        className="resource-calendar-board-checkbox"
                        onChange={(event) => setShowCompleted(event.target.checked)}
                    />
                    <div className="resource-calendar-board-density-tabs" role="tablist" aria-label="看板紧凑度">
                        {([['compact', '紧凑'], ['relaxed', '宽松']] as const).map(([key, label]) => (
                            <button
                                key={key}
                                type="button"
                                role="tab"
                                aria-selected={boardDensity === key}
                                className={`resource-calendar-board-density-tab ${
                                    boardDensity === key ? 'resource-calendar-board-density-tab-active' : ''
                                }`}
                                onClick={() => setBoardDensity(key)}
                            >
                                {label}
                            </button>
                        ))}
                    </div>
                </div>
            </div>

            <div className="resource-calendar-detail-body flex min-h-0 min-w-0 flex-1">
                <section className={`${MANAGEMENT_LIST_SECTION_CLASS_NAME} resource-calendar-detail-card !gap-0 !p-0 !border-0`}>
                    <div className="resource-calendar-board mt-0">
                        <div className="resource-calendar-board-toolbar">
                            <div className="resource-calendar-board-toolbar-controls">
                                <SearchInput
                                    type="search"
                                    className={`${MANAGEMENT_LIST_SEARCH_INPUT_CLASS_NAME} resource-calendar-board-search`}
                                    styles={MANAGEMENT_LIST_SEARCH_INPUT_STYLES}
                                    iconVariant="management-list"
                                    size="xs"
                                    h={32}
                                    placeholder="搜索排期条"
                                    value={boardKeyword}
                                    onClear={() => setBoardKeyword('')}
                                    onChange={(event) => setBoardKeyword(event.target.value)}
                                />
                            </div>
                        </div>

                        <div className="applied-filter-summary" role="group" aria-label="已应用筛选条件">
                            <div className="applied-filter-summary-bar">
                                <span className="applied-filter-label">已筛选</span>
                                <div className="flex min-w-0 flex-1 flex-wrap items-center gap-2">
                                    <div className="w-max shrink-0">
                                        <BoardDateRangeFilter value={dateRange} onChange={setDateRange} triggerVariant="summary" />
                                    </div>
                                    <PeopleGroupSelect
                                        value={activePeopleFilterIds}
                                        placeholder="全部人员"
                                        spaceId={spaceId}
                                        initialOptions={initialPeopleFilterOptions}
                                        pinnedOptions={boardPeopleFilterOptions}
                                        scheduledDateRange={dateRange}
                                        triggerVariant="summary"
                                        showOptionGroups
                                        allowOptionDeselect
                                        onChange={setPeopleFilterIds}
                                    />
                                </div>
                            </div>
                        </div>

                        <ScheduleBoardGrid
                            hasIndependentRows={visibleIndependentRows.length > 0}
                            independentRows={<IndependentScheduleRows tasks={independentTasksWithoutScheduleProjection} start={boardRangeStart.format('YYYY-MM-DD')} end={boardRangeEnd.format('YYYY-MM-DD')} datesCount={visibleBoardDates.length} width={dateColumnWidth} restrictUsers={Boolean(peopleFilter.groupIds.length || peopleFilter.userIds.length)} userIds={independentUserIds} keyword={boardKeyword} includeCompleted={showCompleted} names={Object.fromEntries([...schedulePeople.map(person => [person.userId, person.username]), ...(taskOptions.data?.users ?? []).map(user => [user.value, user.label])])} onOpen={id => setSearchParams(previous => { const next = new URLSearchParams(previous); next.set('independentTask', id); return next; }, { replace: true })} />}
                            dates={visibleBoardDates}
                            dateColumnWidth={dateColumnWidth}
                            todayIndex={todayIndex}
                            people={schedulePeople}
                            rangeStart={boardRangeStart}
                            rangeEnd={boardRangeEnd}
                            loadingPeople={scheduleDataQuery.isLoading}
                            collapsedDemandKeys={collapsedDemandKeys}
                            scrollRef={boardScrollRef}
                            onScroll={handleBoardScroll}
                            onToggleDemand={toggleDemandExpanded}
                            onDemandHover={scheduleDemandHover}
                            onDemandHoverMove={handleDemandHoverMove}
                            onDemandHoverLeave={hideDemandHover}
                            onOpenRequirement={openBarRequirementPreview}
                            onOpenBug={openBugDetail}
                            onOpenUnscheduledPanel={openUnscheduledPanel}
                            onOpenUnscheduledRequirement={openUnscheduledRequirementPreview}
                            activeRequirementId={activeRequirementPreview?.requirementId}
                            activeBugId={activeBugId}
                            onOpenMission={id => setSearchParams(previous => { const next = new URLSearchParams(previous); next.set('independentTask', id); return next; }, { replace: true })}
                        />

                        <div className="resource-calendar-board-floating-actions">
                            {showTodayShortcut ? (
                                <GateTooltip label="回到今日" position="top" withArrow>
                                    <button
                                        type="button"
                                        className="resource-calendar-board-today-shortcut"
                                        aria-label="回到今日"
                                        onClick={() => scrollBoardToToday()}
                                    >
                                        <IconTarget size={16} stroke={1.5} aria-hidden />
                                    </button>
                                </GateTooltip>
                            ) : null}
                            <div className="resource-calendar-board-count">在视图 {visiblePeopleCount} 人</div>
                        </div>
                    </div>
                </section>
            </div>
            {searchParams.get('independentTask') && <Suspense fallback={null}><TaskDrawer context={taskContext} taskId={searchParams.get('independentTask')!} onClose={() => setSearchParams(previous => { const next = new URLSearchParams(previous); next.delete('independentTask'); return next; }, { replace: true })} /></Suspense>}
            {hoverDemand ? <ScheduleDemandHoverFloating hoverState={hoverDemand} /> : null}
            <RequirementDetailPreviewDrawer
                open={Boolean(activeRequirementPreview)}
                requirementId={activeRequirementPreview?.requirementId ?? null}
                initialWorkItemId={activeRequirementPreview?.workItemId}
                onOpenChange={(open) => {
                    if (!open) closeRequirementPreview();
                }}
                onClosePreview={closeRequirementPreview}
                requirementIds={previewRequirementIds}
                onRequirementIdChange={switchRequirementPreview}
                showNavigation={previewRequirementIds.length > 1}
                zIndex={1002}
            />
            <BugDetailPreviewDrawer
                open={Boolean(activeBugId)}
                bugId={activeBugId}
                bugIds={previewBugIds}
                onBugIdChange={setActiveBugId}
                onOpenChange={(open) => {
                    if (!open) closeBugDetail();
                }}
                spaceId={spaceId}
                onOpenFullPage={openBugFullPage}
                removeScrollLock
            />
            </div>
        </div>
    );
}
