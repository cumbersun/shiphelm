const PAGE_TAB_PREFERENCE_PREFIX = 'codrive:page-tab:v1';

function getStorageKey(pageKey: string): string {
    return `${PAGE_TAB_PREFERENCE_PREFIX}:${pageKey}`;
}

export function readPageTabPreference<T extends string>(
    pageKey: string,
    allowedValues?: readonly T[],
): T | undefined {
    if (typeof window === 'undefined') return undefined;
    try {
        const value = window.localStorage.getItem(getStorageKey(pageKey))?.trim();
        if (!value) return undefined;
        if (allowedValues && !allowedValues.includes(value as T)) return undefined;
        return value as T;
    } catch {
        return undefined;
    }
}

export function savePageTabPreference(pageKey: string, value: string, allowedValues?: readonly string[]): void {
    if (typeof window === 'undefined' || !value.trim()) return;
    if (allowedValues && !allowedValues.includes(value)) return;
    try {
        window.localStorage.setItem(getStorageKey(pageKey), value);
    } catch {
        // localStorage 不可用时保持当前页面状态即可。
    }
}
