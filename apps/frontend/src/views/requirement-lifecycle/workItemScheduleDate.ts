import dayjs from 'dayjs';

const SHANGHAI_OFFSET_MS = 8 * 60 * 60 * 1000;

/** 排期按东八区的日历日期回显，不受浏览器时区或后端 UTC 格式影响。 */
export function parseWorkItemScheduleDate(value?: string | number | null) {
    if (value == null || value === '') return null;
    const raw = String(value).trim();
    if (!raw) return null;
    if (typeof value === 'number' || /^\d+$/.test(raw)) {
        const num = Number(raw);
        const date = new Date(num < 1e12 ? num * 1000 : num);
        return Number.isNaN(date.getTime()) ? null : dayjs(new Date(date.getTime() + SHANGHAI_OFFSET_MS).toISOString().slice(0, 10));
    }
    const date = dayjs(raw);
    if (!date.isValid()) return null;
    return /^\d{4}-\d{2}-\d{2}$/.test(raw) ? date : dayjs(new Date(date.valueOf() + SHANGHAI_OFFSET_MS).toISOString().slice(0, 10));
}

export function serializeWorkItemScheduleDate(value: string | null | undefined, boundary: 'start' | 'end'): string | null {
    const date = parseWorkItemScheduleDate(value)?.format('YYYY-MM-DD');
    return date ? `${date}T${boundary === 'start' ? '00:00:00' : '23:59:59'}+08:00` : null;
}
