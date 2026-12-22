import { useState } from 'react';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';

const PREFIX = 'codrive:recent-business-lines:v1:';
const RECENT_BUSINESS_LINE_LIMIT = 2;
/** IDs only, isolated by signed-in user. Missing/disabled options are filtered by the picker. */
export function readRecentBusinessLines(userId?: string): string[] {
    if (!userId) return [];
    try {
        const value: unknown = JSON.parse(localStorage.getItem(PREFIX + userId) ?? '[]');
        return Array.isArray(value) ? [...new Set(value.filter((id): id is string => typeof id === 'string'))].slice(0, RECENT_BUSINESS_LINE_LIMIT) : [];
    } catch { return []; }
}
export function rememberBusinessLines(userId: string | undefined, values: string[]) {
    const next = [...new Set([...values, ...readRecentBusinessLines(userId)])].slice(0, RECENT_BUSINESS_LINE_LIMIT);
    if (userId) {
        try { localStorage.setItem(PREFIX + userId, JSON.stringify(next)); } catch { /* Storage may be disabled. Selection still works. */ }
    }
    return next;
}
export function rememberCurrentBusinessLines(values: string[]) {
    return rememberBusinessLines(useCurrentUserStore.getState().user?.userId, values);
}
export function useRecentBusinessLines() {
    const userId = useCurrentUserStore(state => state.user?.userId);
    // Snapshot per opening: recent items never jump while the user is selecting.
    const [recent] = useState(() => ({ userId, values: readRecentBusinessLines(userId) }));
    return { recentValues: recent.userId === userId ? recent.values : [], remember: (values: string[]) => rememberBusinessLines(userId, values) };
}
