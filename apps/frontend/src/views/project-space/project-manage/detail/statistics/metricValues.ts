export const dayMs = 86400000;
export function taskEstimateDays(value: number | string | null | undefined): number | null {
    if (value == null || (typeof value === 'string' && value.trim() === '')) return null;
    const days = Number(value);
    return Number.isFinite(days) && days >= 0 ? days : null;
}
export function isCompleted(status: string) {
    return status === 'DONE' || status === 'COMPLETED';
}
export const severities: Record<string, string> = {
    blocker: 'P0',
    critical: 'P1',
    major: 'P2',
    minor: 'P3',
    trivial: 'P4',
};
export function shift(day: string, offset: number) {
    return new Date(Date.parse(day) + offset * dayMs).toISOString().slice(0, 10);
}
export function localDay(timestamp: string) {
    return new Date(Date.parse(timestamp) + 8 * 3600000).toISOString().slice(0, 10);
}
export function week(day: string) {
    return shift(day, -((new Date(day).getUTCDay() + 6) % 7));
}
