/**
 * @file src/views/project-space/project-manage/detail/gantt/components/ProjectGanttChart.tsx
 * @module project-space/project-manage/detail
 * @description 基于 SVAR React Gantt（Willow 主题）的只读项目甘特图
 * @owner miquel-fe
 */
import { useCallback, useEffect, useMemo, useRef, useState, type KeyboardEvent } from 'react';
import dayjs from 'dayjs';
import { Gantt, Willow, registerScaleUnit, type IApi } from '@svar-ui/react-gantt';
import '@svar-ui/react-gantt/all.css';
import type { ProjectScheduleRequirement } from '@/api/requirementApi';
import {
    PROJECT_GANTT_LEFT_MAX_WIDTH,
    PROJECT_GANTT_LEFT_MIN_WIDTH,
    PROJECT_GANTT_LEFT_WIDTH,
    PROJECT_GANTT_REQUIREMENT_ROW_HEIGHT,
    type ProjectGanttWeek,
} from '../projectGanttModel';
import {
    PROJECT_GANTT_SCALE_HEIGHT,
    PROJECT_GANTT_SCALE_ROW_HEIGHT,
    buildProjectGanttTasks,
    formatProjectGanttDayLabel,
    formatProjectGanttWeekLabel,
    getProjectGanttCellWidth,
    getProjectGanttContentHeight,
    getProjectGanttDayCss,
    getProjectGanttVisibleRowCount,
    getRequirementTaskId,
} from '../projectGanttSvarAdapter';
import { ProjectGanttContext, type ProjectGanttContextValue } from '../projectGanttContext';
import { ProjectGanttNameCell } from './ProjectGanttNameCell';
import { ProjectGanttBar } from './ProjectGanttBar';
import './projectGantt.css';

// SVAR 内置 week 以周日为起点，注册以周一为起点的周单位，与原周刻度保持一致
const PROJECT_GANTT_WEEK_UNIT = 'project-week';
const getMondayStart = (date: Date) => {
    const day = dayjs(date).startOf('day');
    return day.subtract((day.day() + 6) % 7, 'day');
};
registerScaleUnit(PROJECT_GANTT_WEEK_UNIT, {
    start: (date) => getMondayStart(date).toDate(),
    end: (date) => getMondayStart(date).add(6, 'day').endOf('day').toDate(),
    isSame: (date1, date2) => getMondayStart(date1).isSame(getMondayStart(date2), 'day'),
    add: (date, num) => dayjs(date).add(num, 'week').toDate(),
    diff: (date1, date2) => dayjs(date1).diff(date2, 'week'),
    smallerCount: { day: 7, hour: 24 * 7 },
});
// 周、日两行刻度：一天一格
const PROJECT_GANTT_SCALES = [
    { unit: PROJECT_GANTT_WEEK_UNIT, step: 1, format: formatProjectGanttWeekLabel },
    { unit: 'day', step: 1, format: formatProjectGanttDayLabel },
];
// 不使用 SVAR 内置的 text 树列，展开按钮与层级缩进由自定义单元格绘制；
// 列宽以最小宽度为基准并铺满左侧面板，面板宽度由 gridWidth 控制
const PROJECT_GANTT_COLUMNS = [{
    id: 'project-gantt-name',
    header: '需求/节点',
    width: PROJECT_GANTT_LEFT_MIN_WIDTH,
    flexgrow: 1,
    sort: false,
    resize: false,
    cell: ProjectGanttNameCell,
}];
const PROJECT_GANTT_KEY_SCROLL_STEP = 40;
// 与 @svar-ui/gantt-store DEFAULT_COMPACT_WIDTH 一致
const PROJECT_GANTT_COMPACT_WIDTH = 650;
// 拖宽左列时为时间轴保留的最小宽度
const PROJECT_GANTT_TIMELINE_MIN_WIDTH = 200;

function highlightDay(date: Date, unit: string) {
    return getProjectGanttDayCss(date, unit);
}

function ProjectGanttChart({
    requirements,
    weeks,
    expandedRequirementIds,
    onToggleRequirement,
    onOpenRequirement,
}: {
    requirements: ProjectScheduleRequirement[];
    weeks: ProjectGanttWeek[];
    expandedRequirementIds: Set<string>;
    onToggleRequirement: (requirementId: string) => void;
    onOpenRequirement: (requirementId: string) => void;
}) {
    const regionRef = useRef<HTMLDivElement>(null);
    const apiRef = useRef<IApi | null>(null);
    const expandedRef = useRef(expandedRequirementIds);
    expandedRef.current = expandedRequirementIds;
    const [timelineWidth, setTimelineWidth] = useState(0);
    // 左列宽度可拖拽；SVAR 重建时以 gridWidth 恢复，拖拽中不更新，避免重建打断拖拽
    const [gridWidth, setGridWidth] = useState(PROJECT_GANTT_LEFT_WIDTH);
    const resizingGridRef = useRef(false);

    const measureTimelineWidth = useCallback(() => {
        const chart = regionRef.current?.querySelector('.wx-chart');
        if (chart) setTimelineWidth(chart.clientWidth);
    }, []);

    // 以 SVAR 时间轴面板的实际宽度（已扣除左列与滚动条）计算铺满所需的周宽
    useEffect(() => {
        const chart = regionRef.current?.querySelector('.wx-chart');
        if (!chart || typeof ResizeObserver === 'undefined') return undefined;
        const observer = new ResizeObserver(() => {
            if (!resizingGridRef.current) setTimelineWidth(chart.clientWidth);
        });
        observer.observe(chart);
        return () => observer.disconnect();
    }, []);

    // react-grid 挂载时按尚未撑开的容器记录可视高度，之后只在其父元素尺寸变化时更新，
    // 首屏可能只渲染前几行；挂载后两帧内把容器高度微调 1px，触发它重新测量
    const [heightNudge, setHeightNudge] = useState(0);
    useEffect(() => {
        let second = 0;
        const first = requestAnimationFrame(() => {
            setHeightNudge(1);
            second = requestAnimationFrame(() => setHeightNudge(0));
        });
        return () => {
            cancelAnimationFrame(first);
            cancelAnimationFrame(second);
        };
    }, [requirements]);

    // 展开状态由 React 维护；SVAR 的任意 prop 变化都会整体重建，所以 tasks 只随数据变化
    const tasks = useMemo(
        () => buildProjectGanttTasks(requirements, weeks, expandedRef.current),
        [requirements, weeks],
    );

    useEffect(() => {
        const api = apiRef.current;
        if (!api) return;
        tasks.forEach((task) => {
            if (task.rowType !== 'requirement' || task.nodeCount === 0) return;
            const expanded = expandedRequirementIds.has(task.requirementId);
            const current = api.getTask(task.id);
            if (current && Boolean(current.open) !== expanded) {
                api.exec('open-task', { id: getRequirementTaskId(task.requirementId), mode: expanded });
            }
        });
    }, [expandedRequirementIds, tasks]);

    const start = useMemo(() => weeks[0]?.start.toDate(), [weeks]);
    const end = useMemo(() => weeks[weeks.length - 1]?.end.add(1, 'day').toDate(), [weeks]);
    const cellWidth = getProjectGanttCellWidth(timelineWidth, weeks.length);
    const contentHeight = getProjectGanttContentHeight(getProjectGanttVisibleRowCount(requirements, expandedRequirementIds));

    const contextValue = useMemo<ProjectGanttContextValue>(
        () => ({ expandedRequirementIds, onToggleRequirement, onOpenRequirement }),
        [expandedRequirementIds, onToggleRequirement, onOpenRequirement],
    );

    // init 也在 SVAR 的重建依赖里，必须保持引用稳定
    const handleInit = useCallback((api: IApi) => {
        apiRef.current = api;
        // 只读展示：禁止选中高亮与编辑表单
        api.intercept('select-task', () => false);
        api.intercept('show-editor', () => false);
        // SVAR 在宽度 ≤650px 时进入单面板紧凑模式并隐藏时间轴；详情抽屉常窄于此，
        // 布局判断按阈值宽度处理，保持左列 + 时间轴并排（时间轴实际宽度不受影响）
        api.intercept('resize-chart', (ev: { ganttWidth?: number }) => {
            if (ev.ganttWidth != null && ev.ganttWidth <= PROJECT_GANTT_COMPACT_WIDTH) {
                ev.ganttWidth = PROJECT_GANTT_COMPACT_WIDTH + 1;
            }
        });
        // 左列拖拽限定宽度范围，且不允许拖到折叠；松手后记录宽度并按新的时间轴宽度重算日格
        api.intercept('resize-grid', (ev: { width: number; inProgress?: boolean }) => {
            const regionWidth = regionRef.current?.clientWidth ?? 0;
            const maxWidth = Math.min(PROJECT_GANTT_LEFT_MAX_WIDTH, regionWidth - PROJECT_GANTT_TIMELINE_MIN_WIDTH);
            ev.width = Math.max(PROJECT_GANTT_LEFT_MIN_WIDTH, Math.min(maxWidth, ev.width));
            resizingGridRef.current = Boolean(ev.inProgress);
            if (!ev.inProgress) {
                setGridWidth(ev.width);
                requestAnimationFrame(measureTimelineWidth);
            }
        });
    }, [measureTimelineWidth]);

    // 区域聚焦时用键盘滚动图表，与原滚动区域行为一致
    const handleKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
        const api = apiRef.current;
        if (!api || event.target !== event.currentTarget) return;
        const { scrollTop = 0, scrollLeft = 0 } = api.getState() as { scrollTop?: number; scrollLeft?: number };
        const page = Math.max(PROJECT_GANTT_REQUIREMENT_ROW_HEIGHT, event.currentTarget.clientHeight - PROJECT_GANTT_SCALE_HEIGHT);
        const offsets: Record<string, { top?: number; left?: number }> = {
            ArrowDown: { top: scrollTop + PROJECT_GANTT_KEY_SCROLL_STEP },
            ArrowUp: { top: scrollTop - PROJECT_GANTT_KEY_SCROLL_STEP },
            PageDown: { top: scrollTop + page },
            PageUp: { top: scrollTop - page },
            Home: { top: 0 },
            End: { top: contentHeight },
            ArrowRight: { left: scrollLeft + PROJECT_GANTT_KEY_SCROLL_STEP },
            ArrowLeft: { left: scrollLeft - PROJECT_GANTT_KEY_SCROLL_STEP },
        };
        const offset = offsets[event.key];
        if (!offset) return;
        event.preventDefault();
        api.exec('scroll-chart', {
            ...(offset.top !== undefined ? { top: Math.max(0, offset.top) } : {}),
            ...(offset.left !== undefined ? { left: Math.max(0, offset.left) } : {}),
        });
    };

    return (
        <div
            ref={regionRef}
            role="region"
            aria-label="项目甘特图"
            tabIndex={0}
            onKeyDown={handleKeyDown}
            className="project-gantt max-w-full overflow-hidden rounded-xl border border-solid border-[var(--project-gantt-line)] bg-[var(--detail-drawer-bg,var(--color-bg-primary))]"
            style={{ height: `calc(min(${contentHeight}px, 100%) - ${heightNudge}px)` }}
        >
            <ProjectGanttContext.Provider value={contextValue}>
                <Willow fonts={false}>
                    <Gantt
                        init={handleInit}
                        tasks={tasks}
                        columns={PROJECT_GANTT_COLUMNS}
                        gridWidth={gridWidth}
                        scales={PROJECT_GANTT_SCALES}
                        start={start}
                        end={end}
                        lengthUnit="day"
                        cellWidth={cellWidth}
                        cellHeight={PROJECT_GANTT_REQUIREMENT_ROW_HEIGHT}
                        scaleHeight={PROJECT_GANTT_SCALE_ROW_HEIGHT}
                        highlightTime={highlightDay}
                        taskTemplate={ProjectGanttBar}
                        autoScale={false}
                        zoom={false}
                        readonly
                    />
                </Willow>
            </ProjectGanttContext.Provider>
        </div>
    );
}

export { ProjectGanttChart };
