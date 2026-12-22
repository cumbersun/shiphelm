export const REQUIREMENT_GANTT_PALETTE = [
    '#E9F4E7',
    '#FDF3E9',
    '#FDECE9',
    '#E5F0F8',
    '#C6DBE2',
    '#E5DAD5',
    '#ECE7F0',
] as const;

export const REQUIREMENT_GANTT_TASK_ACCENT_PALETTE = [
    '#2D9130',
    '#DF7B1F',
    '#E84F43',
    '#267ED8',
    '#176786',
    '#692620',
    '#411781',
] as const;

const DAY_MS = 24 * 60 * 60 * 1000;

export function getRequirementGanttPaletteColor(index: number): string {
    return REQUIREMENT_GANTT_PALETTE[((index % REQUIREMENT_GANTT_PALETTE.length) + REQUIREMENT_GANTT_PALETTE.length) % REQUIREMENT_GANTT_PALETTE.length];
}

export function getRequirementGanttTaskAccentColor(index: number): string {
    return REQUIREMENT_GANTT_TASK_ACCENT_PALETTE[((index % REQUIREMENT_GANTT_TASK_ACCENT_PALETTE.length) + REQUIREMENT_GANTT_TASK_ACCENT_PALETTE.length) % REQUIREMENT_GANTT_TASK_ACCENT_PALETTE.length];
}

export function formatGanttScheduleLabel(
    startDate: Date,
    endDate: Date,
    isUnscheduled = false,
): string {
    if (isUnscheduled) return '待排期';

    const start = startOfLocalDay(startDate);
    const exclusiveEnd = startOfLocalDay(endDate);
    const inclusiveEnd = addCalendarDays(exclusiveEnd, -1);
    const safeEnd = inclusiveEnd.getTime() < start.getTime() ? start : inclusiveEnd;

    const startLabel = formatMonthDay(start);
    if (safeEnd.getTime() === start.getTime()) return startLabel;
    return `${startLabel} - ${formatMonthDay(safeEnd)}`;
}

function formatMonthDay(date: Date): string {
    const month = String(date.getMonth() + 1).padStart(2, '0');
    const day = String(date.getDate()).padStart(2, '0');
    return `${month}/${day}`;
}

function startOfLocalDay(date: Date): Date {
    return new Date(date.getFullYear(), date.getMonth(), date.getDate());
}

function addCalendarDays(date: Date, days: number): Date {
    const next = new Date(date.getTime());
    next.setDate(next.getDate() + days);
    return next;
}

export function isSameGanttDay(a: Date, b: Date): boolean {
    return startOfLocalDay(a).getTime() === startOfLocalDay(b).getTime();
}

export function getGanttDurationDays(startDate: Date, endDate: Date): number {
    const diff = endDate.getTime() - startDate.getTime();
    if (!Number.isFinite(diff) || diff <= 0) return 1;
    return Math.max(1, Math.ceil(diff / DAY_MS));
}
