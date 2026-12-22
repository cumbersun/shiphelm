import { IconChevronRight } from '@/ui/icons';
/**
 * @file src/views/project-space/resource-calendar/SchedulePersonRow.tsx
 * @module project-space/resource-calendar（资源日历）
 * @description 看板单人员行：人员信息单元格 + 排期轨道（需求条 / 任务条 / 周末底色 / 今日线），同时导出共享的 BoardTrackBackdrop 背景层，被 ResourceCalendarBoard.tsx 引用。
 * @owner miquel-fe
 */
import { useMemo, useState, type MouseEvent } from 'react';
import { ScheduleMissionBar } from './ScheduleMissionBar';
import type { Dayjs } from 'dayjs';
import { Avatar } from '@gate/gate-ui';
import { Tooltip as GateTooltip } from '@gate/gate-ui';
import type { ScheduleBug, ScheduleDemand, SchedulePerson } from '@/api/scheduleCalendarApi';
import { BugList } from './BugList';
import { PERSON_PANEL_TRIGGER_ATTR, PersonDropdownPanel } from './PersonDropdownPanel';
import { UnscheduledDemandList } from './UnscheduledDemandList';
import {
    BOARD_ROW_MIN_HEIGHT,
} from './types';
import {
    canViewScheduleDemand,
    countUnscheduledDemands,
    getAvatarText,
    getPositionedScheduleDemands,
    getPositionedScheduleMissions,
    getScheduleBarStyle,
    getScheduleDemandKey,
    getSchedulePersonRole,
    getScheduleStatusTone,
    getScheduleDemandStatusText,
    getTaskStatusText,
    formatScheduleEstimateDays,
    formatScheduleEstimateValue,
    isBoardWeekend,
    flattenUnscheduledDemandRows,
    packScheduleDemandLanes,
    sortScheduleBugs,
    type UnscheduledDemandTableRow,
} from './utils';

interface SchedulePersonRowProps {
    person: SchedulePerson;
    rangeStart: Dayjs;
    rangeEnd: Dayjs;
    dateColumnWidth: number;
    todayIndex: number;
    visibleBoardDates: Dayjs[];
    collapsedDemandKeys: Set<string>;
    onToggleDemand: (demandKey: string) => void;
    onDemandHover: (
        event: MouseEvent<HTMLElement>,
        demand: ScheduleDemand,
        person: SchedulePerson,
        personRole: string,
        taskCount: number,
    ) => void;
    onDemandHoverMove: (event: MouseEvent<HTMLElement>) => void;
    onDemandHoverLeave: () => void;
    onOpenRequirement: (demand: ScheduleDemand, workItemId?: string) => void;
    onOpenBug: (person: SchedulePerson, bug: ScheduleBug) => void;
    onOpenUnscheduledPanel: (person: SchedulePerson) => void;
    onOpenUnscheduledRequirement: (person: SchedulePerson, row: UnscheduledDemandTableRow) => void;
    /** 详情抽屉当前打开的需求 / BUG，用于在人员下拉面板中高亮 */
    activeRequirementId?: string;
    activeBugId?: string | null;
    onOpenMission: (missionId: string) => void;
}

/**
 * 排期轨道共享背景层：周末列底色 + 今日线（todayIndex 为 -1 时不渲染今日线）。
 */
export function BoardTrackBackdrop({
    dates,
    dateColumnWidth,
    todayIndex,
}: {
    dates: Dayjs[];
    dateColumnWidth: number;
    todayIndex: number;
}) {
    return (
        <>
            <div className="resource-calendar-board-weekend-layer" aria-hidden="true">
                {dates.map((date, index) =>
                    isBoardWeekend(date) ? (
                        <div
                            key={date.format('YYYY-MM-DD')}
                            className="resource-calendar-board-weekend-column"
                            style={{
                                left: index * dateColumnWidth,
                                width: dateColumnWidth,
                            }}
                        />
                    ) : null
                )}
            </div>
            {todayIndex >= 0 ? (
                <div
                    className="resource-calendar-board-today-line"
                    style={{ left: todayIndex * dateColumnWidth + dateColumnWidth / 2 }}
                    aria-hidden="true"
                />
            ) : null}
        </>
    );
}

export function SchedulePersonRow({
    person,
    rangeStart,
    rangeEnd,
    dateColumnWidth,
    todayIndex,
    visibleBoardDates,
    collapsedDemandKeys,
    onToggleDemand,
    onDemandHover,
    onDemandHoverMove,
    onDemandHoverLeave,
    onOpenRequirement,
    onOpenBug,
    onOpenUnscheduledPanel,
    onOpenUnscheduledRequirement,
    activeRequirementId,
    activeBugId,
    onOpenMission,
}: SchedulePersonRowProps) {
    const personId = person.userId;
    const personName = person.username;
    const personRole = getSchedulePersonRole(person);
    const scheduledCount = person.scheduledCount ?? 0;
    const unscheduledCount = countUnscheduledDemands(person.unscheduledDemands ?? []);
    const openBugCount = person.openBugCount ?? 0;
    const [panel, setPanel] = useState<'unscheduled' | 'bug' | null>(null);
    const unscheduledRows = useMemo(() => flattenUnscheduledDemandRows(person.unscheduledDemands ?? []), [person.unscheduledDemands]);
    const sortedBugs = useMemo(() => sortScheduleBugs(person.bugs ?? []), [person.bugs]);
    const togglePanel = (kind: 'unscheduled' | 'bug') => {
        const next = panel === kind ? null : kind;
        setPanel(next);
        if (next === 'unscheduled') onOpenUnscheduledPanel(person);
    };
    const positionedDemands = getPositionedScheduleDemands(person, rangeStart, rangeEnd, collapsedDemandKeys);
    const demandLanes = packScheduleDemandLanes(positionedDemands);
    const positionedMissions = getPositionedScheduleMissions(person, rangeStart, rangeEnd);
    const missionLaneHeight = positionedMissions.length > 0 ? positionedMissions.length * 32 + 8 : 0;
    const rowHeight = Math.max(
        BOARD_ROW_MIN_HEIGHT,
        24 + demandLanes.reduce((sum, lane) => sum + lane.height + 8, 0) + missionLaneHeight,
    );

    return (
        <div className="contents">
            <div className="resource-calendar-board-person-cell" style={{ height: rowHeight, minHeight: rowHeight }}>
                <PersonDropdownPanel
                    scopeId={personId}
                    open={panel !== null}
                    onClose={() => setPanel(null)}
                    title={panel === 'bug' ? '未完成BUG' : '未排期'}
                    count={panel === 'bug' ? (sortedBugs.length || openBugCount) : unscheduledRows.length}
                    anchor={(
                        <div>
                            <div className="resource-calendar-board-person-header">
                                <div className="resource-calendar-board-person-identity">
                                    <Avatar
                                        size={24}
                                        src={person.avatarUrl || null}
                                        rounded
                                        bg={person.avatarUrl ? undefined : 'var(--color-cmpt-button-soft, #f5f6f7)'}
                                        className="resource-calendar-board-avatar justify-center"
                                    >
                                        {!person.avatarUrl && getAvatarText(personName)}
                                    </Avatar>
                                    <span className="resource-calendar-board-person-name">{personName}</span>
                                </div>
                                {openBugCount > 0 ? (
                                    <button
                                        type="button"
                                        className="resource-calendar-bug-tag"
                                        {...{ [PERSON_PANEL_TRIGGER_ATTR]: personId }}
                                        aria-expanded={panel === 'bug'}
                                        onClick={() => togglePanel('bug')}
                                    >
                                        <span>BUG ({openBugCount})</span>
                                    </button>
                                ) : null}
                            </div>
                            <div className="resource-calendar-board-person-meta">
                                <div className="resource-calendar-board-person-stats">
                                    <span>已排期 ({scheduledCount})</span>
                                    {unscheduledCount > 0 ? (
                                        <button
                                            type="button"
                                            className="resource-calendar-board-person-stat-button"
                                            {...{ [PERSON_PANEL_TRIGGER_ATTR]: personId }}
                                            aria-expanded={panel === 'unscheduled'}
                                            onClick={() => togglePanel('unscheduled')}
                                        >
                                            未排期 ({unscheduledCount})
                                        </button>
                                    ) : (
                                        <span>未排期 ({unscheduledCount})</span>
                                    )}
                                </div>
                                <span className="resource-calendar-board-role">{personRole}</span>
                            </div>
                        </div>
                    )}
                >
                    {panel === 'bug' ? (
                        <BugList bugs={sortedBugs} activeBugId={activeBugId} onOpenBug={(bug) => onOpenBug(person, bug)} />
                    ) : (
                        <UnscheduledDemandList
                            rows={unscheduledRows}
                            activeRequirementId={activeRequirementId}
                            onOpenRequirement={(row) => onOpenUnscheduledRequirement(person, row)}
                        />
                    )}
                </PersonDropdownPanel>
            </div>
            <div
                className="resource-calendar-board-track"
                style={{
                    gridColumn: `2 / span ${visibleBoardDates.length}`,
                    height: rowHeight,
                    minHeight: rowHeight,
                    width: visibleBoardDates.length * dateColumnWidth,
                }}
            >
                <BoardTrackBackdrop dates={visibleBoardDates} dateColumnWidth={dateColumnWidth} todayIndex={todayIndex} />
                <div className="resource-calendar-board-bars">
                    {positionedMissions.length > 0 ? (
                        <div className="resource-calendar-mission-lane" style={{ height: missionLaneHeight, minHeight: missionLaneHeight }}>
                            {positionedMissions.map((mission, index) => (
                                <ScheduleMissionBar
                                    key={mission.missionId}
                                    mission={mission}
                                    person={person}
                                    onOpen={onOpenMission}
                                    style={{ position: 'absolute', top: 4 + index * 32, left: mission.startIndex * dateColumnWidth, width: Math.max(mission.spanDays * dateColumnWidth - 4, 24) }}
                                />
                            ))}
                        </div>
                    ) : null}
                    {demandLanes.map((lane, laneIndex) => (
                        <div
                            key={`${personId}-lane-${laneIndex}`}
                            className="resource-calendar-demand-lane"
                            style={{ height: lane.height, minHeight: lane.height }}
                        >
                            {lane.demands.map((positionedDemand) => {
                                const demand = positionedDemand.demand;
                                const demandKey = getScheduleDemandKey(personId, demand.requirementId);
                                const taskCount = positionedDemand.tasks.length;
                                const demandViewable = canViewScheduleDemand(demand);
                                const expanded = !collapsedDemandKeys.has(demandKey);
                                const demandTitle = demandViewable ? demand.title : '******';
                                const demandEstimateValue = demandViewable
                                    ? formatScheduleEstimateValue(demand.totalEstimateDays)
                                    : '';
                                const demandEstimateLabel = demandViewable
                                    ? formatScheduleEstimateDays(demand.totalEstimateDays)
                                    : '';
                                return (
                                    <div
                                        key={demandKey}
                                        className="resource-calendar-demand-wrap"
                                        style={{ minHeight: positionedDemand.height }}
                                    >
                                        <div className="resource-calendar-demand-row">
                                            <div
                                                className="resource-calendar-demand-pos"
                                                style={getScheduleBarStyle(positionedDemand, dateColumnWidth)}
                                            >
                                                <GateTooltip
                                                    label="您不在需求对应业务线，无法查看需求详情"
                                                    disabled={demandViewable}
                                                    position="top"
                                                    withArrow
                                                >
                                                    <div
                                                        role="button"
                                                        tabIndex={demandViewable ? 0 : -1}
                                                        className={`resource-calendar-demand-bar resource-calendar-demand-bar-${getScheduleStatusTone(demand.status)} ${
                                                            demandViewable ? '' : 'resource-calendar-demand-bar-hidden'
                                                        }`}
                                                        aria-label={demandEstimateLabel ? `${demandTitle} ${demandEstimateLabel}` : demandTitle}
                                                        aria-disabled={!demandViewable}
                                                        onMouseEnter={demandViewable ? ((event) => onDemandHover(event, demand, person, personRole, taskCount)) : undefined}
                                                        onMouseMove={onDemandHoverMove}
                                                        onMouseLeave={demandViewable ? onDemandHoverLeave : undefined}
                                                        onClick={() => onOpenRequirement(demand)}
                                                        onKeyDown={(event) => {
                                                            if (!demandViewable) return;
                                                            if (event.key !== 'Enter' && event.key !== ' ') return;
                                                            event.preventDefault();
                                                            onOpenRequirement(demand);
                                                        }}
                                                    >
                                                        <button
                                                            type="button"
                                                            className={`resource-calendar-task-toggle ${expanded ? 'resource-calendar-task-toggle-expanded' : ''}`}
                                                            title={expanded ? '收起任务明细' : '展开任务明细'}
                                                            onClick={(event) => {
                                                                event.stopPropagation();
                                                                onToggleDemand(demandKey);
                                                            }}
                                                        >
                                                            <IconChevronRight className="resource-calendar-task-toggle-icon" size={14} stroke={1.5} aria-hidden />
                                                            <span>{taskCount}</span>
                                                        </button>
                                                        <span className="resource-calendar-demand-status">
                                                            {getScheduleDemandStatusText(demand)}
                                                        </span>
                                                        <span className="resource-calendar-demand-title">{demandTitle}</span>
                                                        {demandEstimateValue ? (
                                                            <span className="resource-calendar-estimate" title={demandEstimateLabel}>
                                                                {demandEstimateValue}
                                                            </span>
                                                        ) : null}
                                                    </div>
                                                </GateTooltip>
                                            </div>
                                        </div>
                                        {expanded && positionedDemand.taskRows.length > 0 ? (
                                            <div className="resource-calendar-task-details">
                                                {positionedDemand.taskRows.map((taskRow, rowIndex) => (
                                                    <div key={`${demandKey}-row-${rowIndex}`} className="resource-calendar-task-detail-row">
                                                        {taskRow.map((task) => {
                                                            const taskTitle = demandViewable ? task.title : '******';
                                                            const taskEstimateValue = demandViewable
                                                                ? formatScheduleEstimateValue(task.estimateDays)
                                                                : '';
                                                            const taskEstimateLabel = demandViewable
                                                                ? formatScheduleEstimateDays(task.estimateDays)
                                                                : '';
                                                            const taskLabel = taskEstimateLabel
                                                                ? `${taskTitle} ${taskEstimateLabel}`
                                                                : taskTitle;
                                                            return (
                                                            <div
                                                                key={task.workItemId}
                                                                className="resource-calendar-task-detail-pos"
                                                                style={getScheduleBarStyle(task, dateColumnWidth)}
                                                            >
                                                                <button
                                                                    type="button"
                                                                    className={`resource-calendar-task-bar resource-calendar-task-bar-${getScheduleStatusTone(task.status)}`}
                                                                    title={taskLabel}
                                                                    aria-disabled={!demandViewable}
                                                                    onClick={() => {
                                                                        if (demandViewable) onOpenRequirement(demand, task.workItemId);
                                                                    }}
                                                                >
                                                                    <span className="resource-calendar-task-status">{getTaskStatusText(task.status)}</span>
                                                                    <span className="resource-calendar-task-title">{taskTitle}</span>
                                                                    {taskEstimateValue ? (
                                                                        <span className="resource-calendar-estimate" title={taskEstimateLabel}>
                                                                            {taskEstimateValue}
                                                                        </span>
                                                                    ) : null}
                                                                </button>
                                                            </div>
                                                            );
                                                        })}
                                                    </div>
                                                ))}
                                            </div>
                                        ) : null}
                                    </div>
                                );
                            })}
                        </div>
                    ))}
                </div>
            </div>
        </div>
    );
}
