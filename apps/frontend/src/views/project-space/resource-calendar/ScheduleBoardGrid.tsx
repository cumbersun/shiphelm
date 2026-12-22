/**
 * @file src/views/project-space/resource-calendar/ScheduleBoardGrid.tsx
 * @module project-space/resource-calendar（资源日历）
 * @description 看板排期网格：表头日期行、人员排期行、空状态行与滚动容器，被 ResourceCalendarBoard.tsx 引用。
 * @owner miquel-fe
 */
import { useCallback, useEffect, useRef, useState, type CSSProperties, type MouseEvent, type RefObject, type UIEvent, type ReactNode } from 'react';
import type { Dayjs } from 'dayjs';
import type { ScheduleBug, ScheduleDemand, SchedulePerson } from '@/api/scheduleCalendarApi';
import type { UnscheduledDemandTableRow } from './utils';
import { EmptyState } from '@/ui/EmptyState';
import { IconChevronRight } from '@/ui/icons';
import { Skeleton } from '@gate/gate-ui';
import '@/ui/ContentSkeletons.css';
import {
    BOARD_PERSON_COLUMN_WIDTH,
    BOARD_ROW_MIN_HEIGHT,
} from './types';
import {
    formatBoardDateHead,
    isBoardToday,
    isBoardWeekend,
} from './utils';
import { BoardTrackBackdrop, SchedulePersonRow } from './SchedulePersonRow';

interface ScheduleBoardGridProps {
    independentRows?: ReactNode;
    hasIndependentRows?: boolean;
    dates: Dayjs[];
    dateColumnWidth: number;
    todayIndex: number;
    people: SchedulePerson[];
    rangeStart: Dayjs;
    rangeEnd: Dayjs;
    loadingPeople: boolean;
    collapsedDemandKeys: Set<string>;
    scrollRef: RefObject<HTMLDivElement> | null;
    onScroll: (event: UIEvent<HTMLDivElement>) => void;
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
    activeRequirementId?: string;
    activeBugId?: string | null;
    onOpenMission: (missionId: string) => void;
}

export function ScheduleBoardGrid({
    independentRows,
    hasIndependentRows,
    dates,
    dateColumnWidth,
    todayIndex,
    people,
    rangeStart,
    rangeEnd,
    loadingPeople,
    collapsedDemandKeys,
    scrollRef,
    onScroll,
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
}: ScheduleBoardGridProps) {
    const localScrollRef = useRef<HTMLDivElement>(null);
    const boardScrollRef = scrollRef ?? localScrollRef;
    const [canScrollRight, setCanScrollRight] = useState(false);

    const updateScrollRight = useCallback((container: HTMLDivElement) => {
        setCanScrollRight(container.clientWidth > BOARD_PERSON_COLUMN_WIDTH
            && container.scrollWidth - container.clientWidth - container.scrollLeft > 1);
    }, []);

    useEffect(() => {
        const container = boardScrollRef.current;
        if (!container) return;
        const measure = () => updateScrollRight(container);
        const observer = new ResizeObserver(measure);
        observer.observe(container);
        if (container.firstElementChild) observer.observe(container.firstElementChild);
        measure();
        return () => observer.disconnect();
    }, [boardScrollRef, updateScrollRight]);

    const scrollRight = () => {
        const container = boardScrollRef.current;
        if (!container) return;
        const visibleDatesWidth = container.clientWidth - BOARD_PERSON_COLUMN_WIDTH;
        container.scrollTo({
            left: Math.min(container.scrollLeft + Math.round(visibleDatesWidth * 2 / 3), container.scrollWidth - container.clientWidth),
            behavior: window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth',
        });
    };

    return (
        <div className="relative flex min-h-0 min-w-0 flex-1 flex-col">
            <div
                className="resource-calendar-board-scroll"
                ref={boardScrollRef}
                onScroll={event => {
                    updateScrollRight(event.currentTarget);
                    onScroll(event);
                }}
            >
                <div
                    className="resource-calendar-board-grid"
                    style={{
                        '--resource-calendar-date-column-width': `${dateColumnWidth}px`,
                        gridTemplateColumns: `${BOARD_PERSON_COLUMN_WIDTH}px repeat(${dates.length}, ${dateColumnWidth}px)`,
                    } as CSSProperties}
                >
                    <div className="resource-calendar-board-head resource-calendar-board-person-head">人员</div>
                    {dates.map((date) => (
                        <div
                            key={date.format('YYYY-MM-DD')}
                            className={`resource-calendar-board-head resource-calendar-board-day-head ${
                                isBoardToday(date) ? 'resource-calendar-board-day-active resource-calendar-board-day-today' : ''
                            } ${isBoardWeekend(date) ? 'resource-calendar-board-day-weekend' : ''}`}
                        >
                            {formatBoardDateHead(date)}
                        </div>
                    ))}

                    {people.map((person) => (
                        <SchedulePersonRow
                            key={person.userId}
                            person={person}
                            rangeStart={rangeStart}
                            rangeEnd={rangeEnd}
                            dateColumnWidth={dateColumnWidth}
                            todayIndex={todayIndex}
                            visibleBoardDates={dates}
                            collapsedDemandKeys={collapsedDemandKeys}
                            onToggleDemand={onToggleDemand}
                            onDemandHover={onDemandHover}
                            onDemandHoverMove={onDemandHoverMove}
                            onDemandHoverLeave={onDemandHoverLeave}
                            onOpenRequirement={onOpenRequirement}
                            onOpenBug={onOpenBug}
                            onOpenUnscheduledPanel={onOpenUnscheduledPanel}
                            onOpenUnscheduledRequirement={onOpenUnscheduledRequirement}
                            activeRequirementId={activeRequirementId}
                            activeBugId={activeBugId}
                            onOpenMission={onOpenMission}
                        />
                    ))}
                    {independentRows}
                    {people.length === 0 && loadingPeople && !hasIndependentRows ? (
                        <div className="content-skeleton contents" role="status" aria-label="正在加载人员排期" aria-busy="true">
                            {[0, 1, 2].map((row) => <div key={row} className="contents" aria-hidden="true">
                                <div className="resource-calendar-board-person-cell" style={{ minHeight: BOARD_ROW_MIN_HEIGHT }}>
                                    <div className="flex items-center gap-3 px-4 py-5"><Skeleton w={28} h={28} radius={99} /><Skeleton w={row === 1 ? 64 : 88} h={14} /></div>
                                </div>
                                <div className="resource-calendar-board-track" style={{ gridColumn: `2 / span ${dates.length}`, minHeight: BOARD_ROW_MIN_HEIGHT, width: dates.length * dateColumnWidth }}>
                                    <BoardTrackBackdrop dates={dates} dateColumnWidth={dateColumnWidth} todayIndex={-1} />
                                </div>
                            </div>)}
                        </div>
                    ) : people.length === 0 && !hasIndependentRows ? (
                        <div className="contents">
                            <div className="resource-calendar-board-person-cell"><EmptyState className="py-2" label="暂无人员排期" /></div>
                            <div className="resource-calendar-board-track" style={{ gridColumn: `2 / span ${dates.length}`, minHeight: BOARD_ROW_MIN_HEIGHT, width: dates.length * dateColumnWidth }}>
                                <BoardTrackBackdrop dates={dates} dateColumnWidth={dateColumnWidth} todayIndex={-1} />
                            </div>
                        </div>
                    ) : null}
                </div>
            </div>
            {canScrollRight ? (
                <button
                    type="button"
                    className="resource-calendar-board-scroll-right"
                    aria-label="向右查看排期"
                    title="向右查看排期"
                    onClick={scrollRight}
                >
                    <IconChevronRight size={20} stroke={1.5} aria-hidden />
                </button>
            ) : null}
        </div>
    );
}
