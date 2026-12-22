import assert from 'node:assert/strict';
import test from 'node:test';
import type { Requirement, WorkItem } from '@/types/requirementWorkflow';
import {
    buildRequirementScheduleGanttModelFromWorkItems,
    buildWorkItemSchedulePatchFromTaskDateChange,
} from './RequirementScheduleGanttModel.ts';

const requirement = {
    id: 'req-1',
    title: '需求',
    phases: [
        {
            phaseCode: 'design',
            phaseName: '设计',
            phaseOrder: 1,
            cards: [
                {
                    cardId: 'node-a',
                    id: 'node-a',
                    title: '有任务节点',
                    phaseName: '设计',
                    phaseOrder: 1,
                    sortOrder: 1,
                    requirementNodeId: 'node-a-id',
                },
                {
                    cardId: 'node-empty',
                    id: 'node-empty',
                    title: '空节点',
                    phaseName: '设计',
                    phaseOrder: 1,
                    sortOrder: 2,
                    requirementNodeId: 'node-empty-id',
                },
            ],
        },
    ],
    cards: {
        'node-a': {
            id: 'node-a',
            title: '有任务节点',
            phaseName: '设计',
            phaseOrder: 1,
            sortOrder: 1,
            requirementNodeId: 'node-a-id',
        },
        'node-empty': {
            id: 'node-empty',
            title: '空节点',
            phaseName: '设计',
            phaseOrder: 1,
            sortOrder: 2,
            requirementNodeId: 'node-empty-id',
        },
    },
} as unknown as Requirement;

const workItem = {
    id: 'task-1',
    requirementId: 'req-1',
    requirementNodeId: 'node-a-id',
    nodeCode: 'node-a',
    nodeTitle: '有任务节点',
    workItemType: 'requirement',
    title: '子任务',
    assigneeUserId: 'user-1',
    assigneeName: 'Alice',
    status: 'completed',
    plannedStartAt: '2026-06-10',
    plannedEndAt: '2026-06-12',
} as WorkItem;

test('groups gantt rows by nodes that have work items only', () => {
    const model = buildRequirementScheduleGanttModelFromWorkItems(requirement, [workItem], new Date('2026-06-01'));

    assert.equal(model.taskCount, 1);
    assert.deepEqual(model.nodes.map((node) => node.title), ['有任务节点']);
    assert.equal(model.nodes[0].taskCount, 1);
    assert.equal(model.nodes[0].completedCount, 1);
    assert.equal(model.nodes[0].progress, 1);
});

test('keeps node schedule readonly while child tasks remain editable', () => {
    const model = buildRequirementScheduleGanttModelFromWorkItems(requirement, [workItem], new Date('2026-06-01'));

    assert.equal(formatLocalDate(model.nodes[0].startDate), '2026-06-10');
    assert.equal(formatLocalDate(model.nodes[0].endDate), '2026-06-13');

    const nodePatch = buildWorkItemSchedulePatchFromTaskDateChange(model, {
        taskId: model.nodes[0].id,
        startDate: new Date(2026, 5, 14),
        endDate: new Date(2026, 5, 16),
    });
    assert.equal(nodePatch, null);

    const taskPatch = buildWorkItemSchedulePatchFromTaskDateChange(model, {
        taskId: 'task-1',
        startDate: new Date(2026, 5, 14),
        endDate: new Date(2026, 5, 16),
    });
    assert.deepEqual(taskPatch, {
        workItemId: 'task-1',
        plannedStartAt: '2026-06-14T00:00:00+08:00',
        plannedEndAt: '2026-06-15T23:59:59+08:00',
    });
});

test('Shanghai day-end timestamps do not add a day to task and node gantt ranges', () => {
    for (const numeric of [false, true]) {
        const start = '2026-10-13T00:00:00+08:00';
        const end = '2026-10-13T23:59:59+08:00';
        const model = buildRequirementScheduleGanttModelFromWorkItems(requirement, [{
            ...workItem,
            plannedStartAt: numeric ? Date.parse(start) / 1000 : start,
            plannedEndAt: numeric ? Date.parse(end) / 1000 : end,
        }], new Date(2026, 9, 1));
        assert.equal(model.tasks[0].durationDays, 1);
        assert.equal(formatLocalDate(model.tasks[0].startDate), '2026-10-13');
        assert.equal(formatLocalDate(model.tasks[0].endDate), '2026-10-14');
        assert.equal(formatLocalDate(model.nodes[0].endDate), '2026-10-14');
        assert.deepEqual(buildWorkItemSchedulePatchFromTaskDateChange(model, {
            taskId: 'task-1', startDate: new Date(2026, 9, 13), endDate: new Date(2026, 9, 14),
        }), { workItemId: 'task-1', plannedStartAt: start, plannedEndAt: end });
    }
});

function formatLocalDate(date: Date): string {
    const year = date.getFullYear();
    const month = String(date.getMonth() + 1).padStart(2, '0');
    const day = String(date.getDate()).padStart(2, '0');
    return `${year}-${month}-${day}`;
}
