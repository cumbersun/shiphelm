import dayjs, { type Dayjs } from 'dayjs';

export const CALENDAR_FILTER_MAX_DAYS = 90;

export type CalendarRange = [Dayjs | null, Dayjs | null] | null;

export function createDefaultCalendarRange(referenceDate: Dayjs = dayjs()): [Dayjs, Dayjs] {
    return [referenceDate.startOf('month'), referenceDate.endOf('month')];
}

export function getCalendarRangeDays(range: readonly [Dayjs, Dayjs]) {
    return range[1].startOf('day').diff(range[0].startOf('day'), 'day') + 1;
}

export function buildCalendarQuery(range: CalendarRange, referenceDate: Dayjs = dayjs()) {
    const effectiveRange: [Dayjs, Dayjs] = range?.[0] && range?.[1]
        ? [range[0], range[1]]
        : createDefaultCalendarRange(referenceDate);
    return {
        from: effectiveRange[0].format('YYYY-MM-DD'),
        to: effectiveRange[1].format('YYYY-MM-DD'),
    };
}
