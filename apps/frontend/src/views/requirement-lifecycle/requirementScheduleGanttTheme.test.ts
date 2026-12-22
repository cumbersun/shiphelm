import assert from 'node:assert/strict';
import test from 'node:test';
import {
    formatGanttScheduleLabel,
    getRequirementGanttPaletteColor,
    getRequirementGanttTaskAccentColor,
    REQUIREMENT_GANTT_PALETTE,
    REQUIREMENT_GANTT_TASK_ACCENT_PALETTE,
} from './requirementScheduleGanttTheme.ts';

test('cycles gantt palette colors in order', () => {
    assert.equal(getRequirementGanttPaletteColor(0), REQUIREMENT_GANTT_PALETTE[0]);
    assert.equal(getRequirementGanttPaletteColor(6), REQUIREMENT_GANTT_PALETTE[6]);
    assert.equal(getRequirementGanttPaletteColor(7), REQUIREMENT_GANTT_PALETTE[0]);
});

test('cycles gantt task accent colors in order', () => {
    assert.equal(getRequirementGanttTaskAccentColor(0), REQUIREMENT_GANTT_TASK_ACCENT_PALETTE[0]);
    assert.equal(getRequirementGanttTaskAccentColor(6), REQUIREMENT_GANTT_TASK_ACCENT_PALETTE[6]);
    assert.equal(getRequirementGanttTaskAccentColor(7), REQUIREMENT_GANTT_TASK_ACCENT_PALETTE[0]);
});

test('formats schedule labels for single day, range, and unscheduled tasks', () => {
    assert.equal(
        formatGanttScheduleLabel(new Date(2026, 6, 16), new Date(2026, 6, 17)),
        '07/16',
    );
    assert.equal(
        formatGanttScheduleLabel(new Date(2026, 6, 16), new Date(2026, 6, 18)),
        '07/16 - 07/17',
    );
    assert.equal(
        formatGanttScheduleLabel(new Date(2026, 6, 16), new Date(2026, 6, 18), true),
        '待排期',
    );
});
