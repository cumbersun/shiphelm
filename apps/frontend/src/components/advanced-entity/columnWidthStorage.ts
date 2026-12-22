const COLUMN_WIDTH_STORAGE_PREFIX = 'aicp.advanced-entity.column-widths.v1';

export function buildEntityColumnWidthStorageKey(
    entity: string,
    spaceId: string | null | undefined,
    viewId: string | null | undefined,
) {
    return [
        COLUMN_WIDTH_STORAGE_PREFIX,
        entity,
        String(spaceId ?? '').trim() || 'global',
        String(viewId ?? '').trim() || 'default',
    ].join('.');
}

export function loadEntityColumnWidths(key: string): Record<string, number> {
    if (typeof window === 'undefined') return {};
    try {
        return normalizeEntityColumnWidths(JSON.parse(window.localStorage.getItem(key) ?? '{}'));
    } catch {
        return {};
    }
}

export function saveEntityColumnWidths(key: string, widths: Record<string, number>) {
    if (typeof window === 'undefined') return;
    window.localStorage.setItem(key, JSON.stringify(normalizeEntityColumnWidths(widths)));
}

export function normalizeEntityColumnWidths(value: unknown): Record<string, number> {
    if (!value || typeof value !== 'object' || Array.isArray(value)) return {};
    return Object.fromEntries(Object.entries(value).flatMap(([columnKey, width]) => (
        typeof width === 'number' && Number.isFinite(width)
            ? [[columnKey, Math.min(640, Math.max(80, Math.round(width)))]]
            : []
    )));
}
