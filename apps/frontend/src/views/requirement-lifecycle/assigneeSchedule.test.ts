import assert from 'node:assert/strict';
import test from 'node:test';
import {
    buildAssigneeSchedulePickerValue,
    expandOccupiedRangesToDateSet,
    getAssigneeScheduleQueryRange,
    mapOccupiedRequirementsByDate,
    normalizeAssigneeScheduleResponse,
    occupiedRequirementLabel,
    resolveAssigneeScheduleAnchorDate,
} from './assigneeSchedule.ts';
import dayjs from 'dayjs';

test('builds a two-month schedule query range from the visible month', () => {
    assert.deepEqual(getAssigneeScheduleQueryRange('2026-07-18'), {
        startDate: '2026-07-01',
        endDate: '2026-08-31',
    });
});

test('keeps both range fields on the same dual-month panel anchor', () => {
    const [startField, endField] = buildAssigneeSchedulePickerValue('2026-07-18');
    assert.equal(startField.format('YYYY-MM-DD'), '2026-07-01');
    assert.equal(endField.format('YYYY-MM-DD'), '2026-07-01');
});

test('resolves schedule anchor from the field changed by panel navigation', () => {
    assert.equal(
        resolveAssigneeScheduleAnchorDate([dayjs('2026-05-12'), dayjs('2026-06-01')], 'start'),
        '2026-05-01',
    );
    assert.equal(
        resolveAssigneeScheduleAnchorDate([dayjs('2026-05-12'), dayjs('2026-06-01')], 'end'),
        '2026-06-01',
    );
    assert.equal(resolveAssigneeScheduleAnchorDate([null, dayjs('2026-06-01')], 'start'), undefined);
});

test('normalizes backend busy days and removes duplicates', () => {
    assert.deepEqual(normalizeAssigneeScheduleResponse({
        busyDays: ['2026-07-02', '2026-07-02', '2026-07-03', 'invalid'],
        tasks: [],
    }), [
        {
            plannedStartAt: '2026-07-02',
            plannedEndAt: '2026-07-02',
        },
        {
            plannedStartAt: '2026-07-03',
            plannedEndAt: '2026-07-03',
        },
    ]);
});

test('falls back to task ranges when busy days are absent', () => {
    assert.deepEqual(normalizeAssigneeScheduleResponse({
        tasks: [
            {
                workItemId: 'task-a',
                title: '任务 A',
                requirementId: 'requirement-a',
                requirementName: '需求 A',
                plannedStart: '2026-07-10',
                plannedEnd: '2026-07-12',
                canView: true,
            },
        ],
    }), [
        {
            plannedStartAt: '2026-07-10',
            plannedEndAt: '2026-07-12',
            workItemId: 'task-a',
            taskTitle: '任务 A',
            requirementId: 'requirement-a',
            requirementName: '需求 A',
            canView: true,
        },
    ]);
});

test('maps occupied requirement titles to every covered date and preserves permissions', () => {
    const requirementsByDate = mapOccupiedRequirementsByDate([
        {
            plannedStartAt: '2026-07-10',
            plannedEndAt: '2026-07-11',
            requirementId: 'requirement-a',
            requirementName: '需求 A',
            canView: true,
        },
        {
            plannedStartAt: '2026-07-10',
            plannedEndAt: '2026-07-10',
            requirementId: 'requirement-b',
            requirementName: '需求 B',
            canView: false,
        },
    ]);

    assert.deepEqual(requirementsByDate.get('2026-07-10'), [
        {
            requirementId: 'requirement-a',
            requirementName: '需求 A',
            canView: true,
        },
        {
            requirementId: 'requirement-b',
            requirementName: '*',
            canView: false,
        },
    ]);
    assert.deepEqual(requirementsByDate.get('2026-07-11'), [
        {
            requirementId: 'requirement-a',
            requirementName: '需求 A',
            canView: true,
        },
    ]);
});

test('keeps the real name when any segment of the same requirement is viewable', () => {
    const requirementsByDate = mapOccupiedRequirementsByDate([
        {
            plannedStartAt: '2026-07-10',
            plannedEndAt: '2026-07-10',
            requirementId: 'requirement-a',
            requirementName: '秘密需求',
            canView: false,
        },
        {
            plannedStartAt: '2026-07-10',
            plannedEndAt: '2026-07-11',
            requirementId: 'requirement-a',
            requirementName: '需求 A',
            canView: true,
        },
    ]);

    assert.deepEqual(requirementsByDate.get('2026-07-10'), [
        {
            requirementId: 'requirement-a',
            requirementName: '需求 A',
            canView: true,
        },
    ]);
    assert.deepEqual(requirementsByDate.get('2026-07-11'), [
        {
            requirementId: 'requirement-a',
            requirementName: '需求 A',
            canView: true,
        },
    ]);
});

test('masks a requirement when every schedule segment is hidden', () => {
    const requirementsByDate = mapOccupiedRequirementsByDate([
        {
            plannedStartAt: '2026-07-10',
            plannedEndAt: '2026-07-10',
            requirementId: 'requirement-b',
            requirementName: '秘密需求',
            canView: false,
        },
    ]);

    assert.deepEqual(requirementsByDate.get('2026-07-10'), [
        {
            requirementId: 'requirement-b',
            requirementName: '*',
            canView: false,
        },
    ]);
    assert.equal(occupiedRequirementLabel({ requirementName: '秘密需求', canView: false }), '*');
    assert.equal(occupiedRequirementLabel({ requirementName: '需求 A', canView: true }), '需求 A');
});

test('expands occupied ranges as inclusive calendar dates', () => {
    const occupiedDates = expandOccupiedRangesToDateSet([
        {
            plannedStartAt: '2026-07-02',
            plannedEndAt: '2026-07-04',
        },
        {
            plannedStartAt: '2026-07-10',
            plannedEndAt: '2026-07-10',
        },
    ]);

    assert.deepEqual([...occupiedDates], [
        '2026-07-02',
        '2026-07-03',
        '2026-07-04',
        '2026-07-10',
    ]);
});
