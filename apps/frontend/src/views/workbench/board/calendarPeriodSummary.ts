import dayjs from 'dayjs';
import { cardKey, periodWeeks, shiftDay, type Dates, type CalendarItem } from './workbenchViewModel';

export function calendarPeriodSummary(items: CalendarItem[], anchor: string, month: boolean, range?: Dates | null) {
    const visible = periodWeeks(anchor, month).flat();
    const first = range?.start || visible[0];
    const last = range?.end || visible[visible.length - 1];
    const seen = new Set<string>();
    const periods = new Map<string, { start: string; label: string; count: number; before: boolean }>();
    let outsideCount = 0;
    let visibleCount = 0;
    for (const item of items) {
        const key = cardKey(item.card);
        if (seen.has(key)) continue;
        seen.add(key);
        const start = item.start || item.end;
        const end = item.end || item.start;
        if (!start || end < start) continue;
        if (start <= last && end >= first) { visibleCount++; continue; }
        outsideCount++;
        let cursor = month ? dayjs(start).startOf('month').format('YYYY-MM-DD') : periodWeeks(start, false)[0][0];
        while (cursor <= end) {
            const until = month ? dayjs(cursor).endOf('month').format('YYYY-MM-DD') : shiftDay(cursor, 6);
            const period = periods.get(cursor) ?? {
                start: cursor,
                label: month ? dayjs(cursor).format('YYYY 年 M 月') : `${dayjs(cursor).format('YYYY/MM/DD')} – ${dayjs(until).format('YYYY/MM/DD')}`,
                count: 0,
                before: end < first,
            };
            period.count++;
            periods.set(cursor, period);
            cursor = month ? dayjs(cursor).add(1, 'month').format('YYYY-MM-DD') : shiftDay(cursor, 7);
        }
    }
    const values = [...periods.values()];
    return { outsideCount, visibleCount,
        before: values.filter(p => p.before).sort((a, b) => b.start.localeCompare(a.start)),
        after: values.filter(p => !p.before).sort((a, b) => a.start.localeCompare(b.start)),
    };
}
