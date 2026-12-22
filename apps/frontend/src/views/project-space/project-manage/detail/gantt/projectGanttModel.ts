/**
 * @file src/views/project-space/project-manage/detail/gantt/projectGanttModel.ts
 * @module project-space/project-manage/detail
 * @description 项目排期甘特图纯函数与类型
 * @owner miquel-fe
 */
import dayjs, { type Dayjs } from 'dayjs';
import type { ProjectScheduleNode, ProjectScheduleRequirement } from '@/api/requirementApi';

const PROJECT_GANTT_LEFT_WIDTH = 280;
const PROJECT_GANTT_LEFT_MIN_WIDTH = 200;
const PROJECT_GANTT_LEFT_MAX_WIDTH = 560;
const PROJECT_GANTT_DAY_WIDTH = 48;
const PROJECT_GANTT_REQUIREMENT_ROW_HEIGHT = 28;
const PROJECT_GANTT_NODE_ROW_HEIGHT = 28;

const PROJECT_GANTT_PALETTE = [
    { bar: '#d3913a', soft: '#fff3df', border: '#d68000', progress: '#d68000', text: '#1f2937' },
    { bar: '#655ce8', soft: '#eef0ff', border: '#655ce8', progress: '#655ce8', text: '#ffffff' },
    { bar: '#2f8df5', soft: '#eaf3ff', border: '#2f8df5', progress: '#2f8df5', text: '#ffffff' },
    { bar: '#14a38b', soft: '#e6f7f3', border: '#14a38b', progress: '#14a38b', text: '#ffffff' },
] as const;

type ProjectGanttRange = {
    start: Dayjs;
    end: Dayjs;
};

type ProjectGanttWeek = {
    start: Dayjs;
    end: Dayjs;
    label: string;
};

type ProjectGanttRow =
    | {
        type: 'requirement';
        key: string;
        requirement: ProjectScheduleRequirement;
        range: ProjectGanttRange | null;
        colorIndex: number;
        expanded: boolean;
        nodeCount: number;
    }
    | {
        type: 'node';
        key: string;
        node: ProjectScheduleNode;
        range: ProjectGanttRange | null;
        colorIndex: number;
    };

function parseProjectScheduleDate(value?: string | null) {
    if (!value) return null;
    const parsed = dayjs(value);
    return parsed.isValid() ? parsed.startOf('day') : null;
}

function getProjectScheduleRange(item: { plannedStartAt?: string | null; plannedEndAt?: string | null }): ProjectGanttRange | null {
    const start = parseProjectScheduleDate(item.plannedStartAt);
    const end = parseProjectScheduleDate(item.plannedEndAt) ?? start;
    if (!start && !end) return null;
    const safeStart = start ?? end!;
    const safeEnd = end ?? safeStart;
    return safeEnd.isBefore(safeStart, 'day')
        ? { start: safeEnd, end: safeStart }
        : { start: safeStart, end: safeEnd };
}

function getMondayOfWeek(date: Dayjs) {
    return date.startOf('day').subtract((date.day() + 6) % 7, 'day');
}

function buildProjectGanttWeeks(requirements: ProjectScheduleRequirement[], today = dayjs()): ProjectGanttWeek[] {
    const ranges: ProjectGanttRange[] = [{ start: today.startOf('day'), end: today.startOf('day') }];
    requirements.forEach((requirement) => {
        const requirementRange = getProjectScheduleRange(requirement);
        if (requirementRange) ranges.push(requirementRange);
        (requirement.nodeSchedules ?? []).forEach((node) => {
            const nodeRange = getProjectScheduleRange(node);
            if (nodeRange) ranges.push(nodeRange);
        });
    });

    const minStart = ranges.reduce((min, range) => (range.start.isBefore(min) ? range.start : min), ranges[0].start);
    const maxEnd = ranges.reduce((max, range) => (range.end.isAfter(max) ? range.end : max), ranges[0].end);
    const start = getMondayOfWeek(minStart);
    const endWeekStart = getMondayOfWeek(maxEnd);
    const weekCount = Math.max(4, endWeekStart.diff(start, 'week') + 1);

    return Array.from({ length: weekCount }, (_, index) => {
        const weekStart = start.add(index, 'week');
        const weekEnd = weekStart.add(6, 'day');
        return {
            start: weekStart,
            end: weekEnd,
            label: `${weekStart.format('M/D')} - ${weekEnd.format('M/D')}`,
        };
    });
}

function buildProjectGanttRows(requirements: ProjectScheduleRequirement[], expandedRequirementIds: Set<string>): ProjectGanttRow[] {
    return requirements.flatMap((requirement, requirementIndex) => {
        const nodeSchedules = requirement.nodeSchedules ?? [];
        const rows: ProjectGanttRow[] = [{
            type: 'requirement',
            key: `requirement-${requirement.id}`,
            requirement,
            range: getProjectScheduleRange(requirement),
            colorIndex: requirementIndex,
            expanded: expandedRequirementIds.has(requirement.id),
            nodeCount: nodeSchedules.length,
        }];

        if (expandedRequirementIds.has(requirement.id)) {
            rows.push(...nodeSchedules.map((node, nodeIndex): ProjectGanttRow => ({
                type: 'node',
                key: `node-${requirement.id}-${node.nodeId || nodeIndex}`,
                node,
                range: getProjectScheduleRange(node),
                colorIndex: requirementIndex,
            })));
        }

        return rows;
    });
}

function formatGanttDay(date: Dayjs) {
    return date.format('M.D');
}

function formatGanttRange(range: ProjectGanttRange) {
    return `${formatGanttDay(range.start)}-${formatGanttDay(range.end)}`;
}

export {
    PROJECT_GANTT_LEFT_WIDTH,
    PROJECT_GANTT_LEFT_MIN_WIDTH,
    PROJECT_GANTT_LEFT_MAX_WIDTH,
    PROJECT_GANTT_DAY_WIDTH,
    PROJECT_GANTT_REQUIREMENT_ROW_HEIGHT,
    PROJECT_GANTT_NODE_ROW_HEIGHT,
    PROJECT_GANTT_PALETTE,
    parseProjectScheduleDate,
    getProjectScheduleRange,
    buildProjectGanttWeeks,
    buildProjectGanttRows,
    formatGanttDay,
    formatGanttRange,
};
export type { ProjectGanttRange, ProjectGanttWeek, ProjectGanttRow };
