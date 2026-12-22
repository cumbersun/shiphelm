import assert from 'node:assert/strict';
import test from 'node:test';
import dayjs from 'dayjs';
import { buildProjectGanttWeeks } from './projectGanttModel';
import {
    buildProjectGanttTasks,
    formatProjectGanttDayLabel,
    formatProjectGanttWeekLabel,
    getProjectGanttCellWidth,
    getProjectGanttContentHeight,
    getProjectGanttDayCss,
    getProjectGanttVisibleRowCount,
} from './projectGanttSvarAdapter';

const requirements = [
    {
        id: 'requirement-1',
        title: '需求 A',
        plannedStartAt: '2026-09-01',
        plannedEndAt: '2026-09-05',
        nodeSchedules: [
            { nodeId: 'node-1', nodeTitle: '已排期节点', plannedStartAt: '2026-09-02', plannedEndAt: '2026-09-03' },
            { nodeId: 'node-2', nodeTitle: '未排期节点' },
        ],
    },
    { id: 'requirement-2', title: '', nodeSchedules: [] },
];
const weeks = buildProjectGanttWeeks(requirements, dayjs('2026-09-10'));

test('project gantt tasks keep requirement/node hierarchy and default expansion', () => {
    const tasks = buildProjectGanttTasks(requirements, weeks, new Set(['requirement-1']));
    assert.deepEqual(tasks.map((task) => [task.id, task.parent, task.rowType]), [
        ['requirement-requirement-1', undefined, 'requirement'],
        ['node-requirement-1-node-1', 'requirement-requirement-1', 'node'],
        ['node-requirement-1-node-2', 'requirement-requirement-1', 'node'],
        ['requirement-requirement-2', undefined, 'requirement'],
    ]);
    assert.equal(tasks[0].open, true);
    assert.equal(tasks[0].nodeCount, 2);
    assert.equal(tasks[3].open, false);
    assert.equal(tasks[3].text, '未命名需求');
    assert.deepEqual(tasks.map((task) => task.colorIndex), [0, 0, 0, 1]);
});

test('project gantt task end includes the planned end day', () => {
    const [requirement, scheduledNode] = buildProjectGanttTasks(requirements, weeks, new Set());
    assert.equal(dayjs(requirement.start).format('YYYY-MM-DD'), '2026-09-01');
    assert.equal(dayjs(requirement.end).format('YYYY-MM-DD'), '2026-09-06');
    assert.equal(dayjs(scheduledNode.end).format('YYYY-MM-DD'), '2026-09-04');
});

test('unscheduled rows keep a null range on a timeline-start placeholder', () => {
    const tasks = buildProjectGanttTasks(requirements, weeks, new Set());
    const unscheduledNode = tasks[2];
    assert.equal(unscheduledNode.range, null);
    assert.equal(dayjs(unscheduledNode.start).format('YYYY-MM-DD'), weeks[0].start.format('YYYY-MM-DD'));
    assert.equal(tasks[3].range, null);
});

test('visible rows and content height follow expansion', () => {
    assert.equal(getProjectGanttVisibleRowCount(requirements, new Set()), 2);
    assert.equal(getProjectGanttVisibleRowCount(requirements, new Set(['requirement-1'])), 4);
    assert.equal(getProjectGanttContentHeight(4), 60 + 4 * 28 + 2);
});

test('day cells keep the minimum width and stretch to fill wider timelines', () => {
    assert.equal(getProjectGanttCellWidth(0, 4), 48);
    assert.equal(getProjectGanttCellWidth(400, 4), 48);
    assert.equal(getProjectGanttCellWidth(1400, 4), 50);
});

test('week and day labels are Monday based with ISO week numbers', () => {
    assert.equal(formatProjectGanttWeekLabel(new Date(2026, 9, 19)), '第43周 10/19 - 10/25');
    assert.equal(formatProjectGanttWeekLabel(new Date(2025, 11, 29)), '第1周 12/29 - 1/4');
    assert.equal(formatProjectGanttDayLabel(new Date(2026, 9, 23)), '23 五');
    assert.equal(formatProjectGanttDayLabel(new Date(2026, 9, 25)), '25 日');
});

test('day cells mark weekends and today only on the day scale', () => {
    const today = dayjs('2026-10-23');
    assert.equal(getProjectGanttDayCss(new Date(2026, 9, 23), 'day', today), 'project-gantt-today');
    assert.equal(getProjectGanttDayCss(new Date(2026, 9, 24), 'day', today), 'project-gantt-weekend');
    assert.equal(getProjectGanttDayCss(new Date(2026, 9, 22), 'day', today), '');
    assert.equal(getProjectGanttDayCss(new Date(2026, 9, 19), 'project-week', today), '');
});
