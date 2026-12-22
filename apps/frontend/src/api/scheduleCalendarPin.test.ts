import assert from 'node:assert/strict';
import test from 'node:test';
import type { ScheduleView } from './scheduleCalendarApi.js';
import {
    setScheduleViewPin,
    sortScheduleViewsWithPinnedFirst,
} from './scheduleCalendarPin.js';

function createView(id: string, createdAt: number): ScheduleView {
    return {
        id,
        name: id,
        entity: 'schedule',
        scope: 'space',
        visibility: 'all',
        createdAt,
    };
}

test('sorts the most recently pinned schedule view first and preserves the unpinned order', () => {
    const views = [
        createView('unpin-new', 40),
        createView('pin-old', 30),
        createView('pin-new', 20),
        createView('unpin-old', 10),
    ];
    const pinnedViews = [
        { ...views[1]!, isPinned: true, pinnedAt: '2026-09-01T08:00:00Z' },
        { ...views[2]!, isPinned: true, pinnedAt: '2026-09-01T09:00:00Z' },
    ];

    const sorted = sortScheduleViewsWithPinnedFirst(views, pinnedViews);

    assert.deepEqual(sorted.map((view) => view.id), ['pin-new', 'pin-old', 'unpin-new', 'unpin-old']);
    assert.deepEqual(sorted.slice(0, 2).map((view) => view.isPinned), [true, true]);
});

test('uses the shared pin endpoint functions for pin and unpin', async () => {
    const calls: string[] = [];
    const dependencies = {
        pin: async (viewId: string) => { calls.push(`pin:${viewId}`); },
        unpin: async (viewId: string) => { calls.push(`unpin:${viewId}`); },
    };

    await setScheduleViewPin('schedule-a', true, dependencies);
    await setScheduleViewPin('schedule-a', false, dependencies);

    assert.deepEqual(calls, ['pin:schedule-a', 'unpin:schedule-a']);
});

test('propagates a shared pin endpoint failure', async () => {
    const expected = new Error('pin failed');

    await assert.rejects(
        setScheduleViewPin('schedule-a', true, {
            pin: async () => { throw expected; },
            unpin: async () => undefined,
        }),
        expected,
    );
});
