/**
 * @file src/views/project-space/project-manage/detail/gantt/projectGanttSvarAdapter.ts
 * @module project-space/project-manage/detail
 * @description 项目排期数据到 SVAR Gantt 任务、刻度与今日线的纯函数适配
 * @owner miquel-fe
 */
import dayjs, { type Dayjs } from 'dayjs';
import type { ProjectScheduleRequirement } from '@/api/requirementApi';
import {
    PROJECT_GANTT_DAY_WIDTH,
    PROJECT_GANTT_REQUIREMENT_ROW_HEIGHT,
    buildProjectGanttRows,
    type ProjectGanttRange,
    type ProjectGanttWeek,
} from './projectGanttModel';

/** SVAR scaleHeight 为每行刻度高度；表头为周、日两行 */
const PROJECT_GANTT_SCALE_ROW_HEIGHT = 30;
const PROJECT_GANTT_SCALE_HEIGHT = PROJECT_GANTT_SCALE_ROW_HEIGHT * 2;
const PROJECT_GANTT_TODAY_CSS = 'project-gantt-today';
const PROJECT_GANTT_WEEKEND_CSS = 'project-gantt-weekend';
const PROJECT_GANTT_WEEKDAY_LABELS = ['日', '一', '二', '三', '四', '五', '六'];

type ProjectGanttTask = {
    id: string;
    parent?: string;
    text: string;
    start: Date;
    end: Date;
    type: 'task';
    open?: boolean;
    rowType: 'requirement' | 'node';
    requirementId: string;
    colorIndex: number;
    nodeCount: number;
    /** 节点行是否为所属需求的最后一个节点，用于绘制树形连接线 */
    isLastNode?: boolean;
    /** 真实排期区间；为空表示未排期，start/end 仅为 SVAR 要求的占位 */
    range: ProjectGanttRange | null;
    plannedStartAt?: string | null;
    plannedEndAt?: string | null;
};

function getRequirementTaskId(requirementId: string) {
    return `requirement-${requirementId}`;
}

/** SVAR 的 end 不含当天，排期结束日需要包含当天，因此 +1 天 */
function toTaskDates(range: ProjectGanttRange | null, domainStart: Dayjs) {
    const start = range?.start ?? domainStart;
    const end = (range?.end ?? domainStart).add(1, 'day');
    return { start: start.toDate(), end: end.toDate() };
}

function buildProjectGanttTasks(
    requirements: ProjectScheduleRequirement[],
    weeks: ProjectGanttWeek[],
    expandedRequirementIds: Set<string>,
): ProjectGanttTask[] {
    const domainStart = weeks[0]?.start ?? dayjs().startOf('day');
    const allRequirementIds = new Set(requirements.map((requirement) => requirement.id));
    let currentRequirementId = '';

    const tasks = buildProjectGanttRows(requirements, allRequirementIds).map((row): ProjectGanttTask => {
        if (row.type === 'requirement') {
            currentRequirementId = row.requirement.id;
            return {
                id: row.key,
                text: row.requirement.title || '未命名需求',
                ...toTaskDates(row.range, domainStart),
                type: 'task',
                open: row.nodeCount > 0 && expandedRequirementIds.has(row.requirement.id),
                rowType: 'requirement',
                requirementId: row.requirement.id,
                colorIndex: row.colorIndex,
                nodeCount: row.nodeCount,
                range: row.range,
                plannedStartAt: row.requirement.plannedStartAt,
                plannedEndAt: row.requirement.plannedEndAt,
            };
        }
        return {
            id: row.key,
            parent: getRequirementTaskId(currentRequirementId),
            text: row.node.nodeTitle || '未命名节点',
            ...toTaskDates(row.range, domainStart),
            type: 'task',
            rowType: 'node',
            requirementId: currentRequirementId,
            colorIndex: row.colorIndex,
            nodeCount: 0,
            range: row.range,
            plannedStartAt: row.node.plannedStartAt,
            plannedEndAt: row.node.plannedEndAt,
        };
    });
    tasks.forEach((task, index) => {
        if (task.rowType === 'node') task.isLastNode = tasks[index + 1]?.rowType !== 'node';
    });
    return tasks;
}

function getProjectGanttVisibleRowCount(requirements: ProjectScheduleRequirement[], expandedRequirementIds: Set<string>) {
    return buildProjectGanttRows(requirements, expandedRequirementIds).length;
}

/** 内容高度：表头 + 可见行 + 上下边框；外层按页签可用高度限制 */
function getProjectGanttContentHeight(visibleRowCount: number) {
    return PROJECT_GANTT_SCALE_HEIGHT + visibleRowCount * PROJECT_GANTT_REQUIREMENT_ROW_HEIGHT + 2;
}

/** 时间轴可视宽度富余时日宽拉伸铺满，不足时保持最小日宽并横向滚动 */
function getProjectGanttCellWidth(timelineWidth: number, weekCount: number) {
    const dayCount = weekCount * 7;
    if (!timelineWidth || dayCount <= 0) return PROJECT_GANTT_DAY_WIDTH;
    return Math.max(PROJECT_GANTT_DAY_WIDTH, Math.floor(timelineWidth / dayCount));
}

/** ISO 周序号（周一为一周起点，含 1 月 4 日的周为第 1 周） */
function getIsoWeekNumber(date: Dayjs) {
    const thursday = date.add(3 - ((date.day() + 6) % 7), 'day');
    const firstThursday = dayjs(new Date(thursday.year(), 0, 4));
    const firstWeekThursday = firstThursday.add(3 - ((firstThursday.day() + 6) % 7), 'day');
    return thursday.diff(firstWeekThursday, 'week') + 1;
}

function formatProjectGanttWeekLabel(date: Date) {
    const weekStart = dayjs(date);
    return `第${getIsoWeekNumber(weekStart)}周 ${weekStart.format('M/D')} - ${weekStart.add(6, 'day').format('M/D')}`;
}

function formatProjectGanttDayLabel(date: Date) {
    const day = dayjs(date);
    return `${day.date()} ${PROJECT_GANTT_WEEKDAY_LABELS[day.day()]}`;
}

/**
 * 日刻度与时间轴日格的类名：周末加底纹；免费版 SVAR 不支持 markers，
 * 今日线借助 highlightTime 给当天格子加类名，由 CSS 绘制竖线与表头「今日」标签。
 */
function getProjectGanttDayCss(date: Date, unit: string, today = dayjs()) {
    if (unit !== 'day') return '';
    const day = dayjs(date);
    const classes: string[] = [];
    if (day.day() === 0 || day.day() === 6) classes.push(PROJECT_GANTT_WEEKEND_CSS);
    if (day.isSame(today, 'day')) classes.push(PROJECT_GANTT_TODAY_CSS);
    return classes.join(' ');
}

export {
    PROJECT_GANTT_SCALE_ROW_HEIGHT,
    PROJECT_GANTT_SCALE_HEIGHT,
    getRequirementTaskId,
    buildProjectGanttTasks,
    getProjectGanttVisibleRowCount,
    getProjectGanttContentHeight,
    getProjectGanttCellWidth,
    formatProjectGanttWeekLabel,
    formatProjectGanttDayLabel,
    getProjectGanttDayCss,
};
export type { ProjectGanttTask };
