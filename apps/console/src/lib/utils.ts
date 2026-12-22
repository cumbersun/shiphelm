import { clsx, type ClassValue } from 'clsx';
import { twMerge } from 'tailwind-merge';
export function cn(...inputs: ClassValue[]) {
    return twMerge(clsx(inputs));
}
export const CONSOLE_TIME_ZONE_LABEL = 'UTC+08:00';

/** Display and filter inputs share one fixed offset, independent of the browser. */
export function dateInputValue(value: string | null) {
    if (!value) return '';
    const date = new Date(value);
    if (!Number.isFinite(date.getTime())) return '';
    return new Date(date.getTime() + 8 * 60 * 60 * 1000).toISOString().slice(0, 16);
}
export function dateInputToISO(value: string) {
    return new Date(`${value}+08:00`).toISOString();
}
export function formatDate(value: string) {
    const date = new Date(value);
    if (!value || !Number.isFinite(date.getTime())) return '未知';
    return new Date(date.getTime() + 8 * 60 * 60 * 1000)
        .toISOString().slice(0, 16).replace('T', ' ');
}
