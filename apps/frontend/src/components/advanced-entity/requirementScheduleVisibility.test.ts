import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import { normalizeRequirementNodeSchedules } from './queryViewPageModel';

const requirementScheduleCellSource = readFileSync(
    new URL('./RequirementScheduleCell.tsx', import.meta.url),
    'utf8',
);

test('keeps only requirement nodes that have a planned date', () => {
    const schedules = normalizeRequirementNodeSchedules([
        {
            nodeTitle: '需求策划',
            requirementNodeId: 'node-planning',
            users: [{ id: 'user-a', username: 'Tyresa' }],
        },
        {
            nodeTitle: '需求方案设计',
            requirementNodeId: 'node-design',
            plannedStartAt: '2026-08-06T00:00:00Z',
            plannedEndAt: '2026-08-07T00:00:00Z',
            users: [{ id: 'user-a', username: 'Tyresa' }],
        },
        {
            nodeTitle: '需求开发',
            requirementNodeId: 'node-development',
            users: [],
        },
    ]);

    assert.deepEqual(schedules.map((schedule) => schedule.requirementNodeId), ['node-design']);
});

test('shows only the pending-schedule prompt when no scheduled node remains', () => {
    assert.match(requirementScheduleCellSource, /if \(schedules\.length === 0\)/);
    assert.match(requirementScheduleCellSource, />待排期<\/span>/);
});
