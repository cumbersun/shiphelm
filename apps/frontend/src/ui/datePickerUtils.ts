import dayjs, { type Dayjs } from 'dayjs';

export type DateRangeValue = [Date | null, Date | null];

export function isValidDate(value: unknown): value is Date {
    return value instanceof Date && !Number.isNaN(value.getTime());
}

export function toDayjs(value: Date | null | undefined): Dayjs | null {
    if (!isValidDate(value)) return null;
    const parsed = dayjs(value);
    return parsed.isValid() ? parsed : null;
}

export function toDayjsRange(value: DateRangeValue | null | undefined): [Dayjs | null, Dayjs | null] {
    if (!value) return [null, null];
    return [toDayjs(value[0]), toDayjs(value[1])];
}

export function formatDateValue(value: Date | null | undefined, format = 'YYYY/MM/DD'): string {
    const parsed = toDayjs(value);
    return parsed ? parsed.format(format) : '';
}

export function formatDateRangeValue(
    value: DateRangeValue | null | undefined,
    format = 'YYYY/MM/DD',
): string {
    if (!value) return '';
    const start = formatDateValue(value[0], format);
    const end = formatDateValue(value[1], format);
    if (!start && !end) return '';
    if (start && end) return `${start}, ${end}`;
    return start || end;
}

export function normalizeDateRange(
    start: Date | null,
    end: Date | null,
): DateRangeValue {
    const validStart = isValidDate(start) ? start : null;
    const validEnd = isValidDate(end) ? end : null;
    if (validStart && validEnd && validStart.getTime() > validEnd.getTime()) {
        return [validEnd, validStart];
    }
    return [validStart, validEnd];
}

export function isDateDisabled(
    date: Date,
    options: {
        minDate?: Date;
        maxDate?: Date;
        excludeDate?: (date: Date) => boolean;
    },
): boolean {
    if (!isValidDate(date)) return true;
    const dayStart = dayjs(date).startOf('day');
    if (isValidDate(options.minDate) && dayStart.isBefore(dayjs(options.minDate).startOf('day'))) {
        return true;
    }
    if (isValidDate(options.maxDate) && dayStart.isAfter(dayjs(options.maxDate).startOf('day'))) {
        return true;
    }
    if (options.excludeDate?.(date)) {
        return true;
    }
    return false;
}

/** Build a 42-day (6x7) Monday-first calendar grid for a given year & 0-indexed month. */
export function buildCalendarMonthGrid(year: number, month: number): Date[] {
    const firstOfMonth = new Date(year, month, 1);
    // Monday = 0, ..., Sunday = 6
    const offset = (firstOfMonth.getDay() + 6) % 7;
    const startDate = new Date(year, month, 1 - offset);
    const cells: Date[] = [];
    for (let i = 0; i < 42; i += 1) {
        cells.push(new Date(startDate.getFullYear(), startDate.getMonth(), startDate.getDate() + i));
    }
    return cells;
}

export function isSameCalendarDay(a: Date | null | undefined, b: Date | null | undefined): boolean {
    if (!isValidDate(a) || !isValidDate(b)) return false;
    return (
        a.getFullYear() === b.getFullYear()
        && a.getMonth() === b.getMonth()
        && a.getDate() === b.getDate()
    );
}
