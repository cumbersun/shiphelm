import assert from 'node:assert/strict';
import test from 'node:test';
import dayjs from 'dayjs';
import {
    CALENDAR_FILTER_MAX_DAYS,
    buildCalendarQuery,
    createDefaultCalendarRange,
    getCalendarRangeDays,
} from './iterationCalendarRange.ts';

test('creates the default calendar range from the current calendar month', () => {
    const range = createDefaultCalendarRange(dayjs('2026-09-03'));

    assert.equal(range[0].format('YYYY-MM-DD'), '2026-09-01');
    assert.equal(range[1].format('YYYY-MM-DD'), '2026-09-30');
});

test('falls back to the current month instead of querying all calendar data', () => {
    const query = buildCalendarQuery(null, dayjs('2026-09-03'));

    assert.deepEqual(query, { from: '2026-09-01', to: '2026-09-30' });
});

test('counts the selected range inclusively for the 90-day limit', () => {
    const ninetyDays = [dayjs('2026-01-01'), dayjs('2026-03-31')] as const;
    const ninetyOneDays = [dayjs('2026-01-01'), dayjs('2026-04-01')] as const;

    assert.equal(getCalendarRangeDays(ninetyDays), CALENDAR_FILTER_MAX_DAYS);
    assert.equal(getCalendarRangeDays(ninetyOneDays), CALENDAR_FILTER_MAX_DAYS + 1);
});
