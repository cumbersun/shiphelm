export interface EntityActiveTime {
    createdAt?: number | string | null;
    updatedAt?: number | string | null;
}

/** Matches project lists: creation age, not time in the current status. */
export function formatEntityActiveDays(entity: EntityActiveTime, notStarted = false, nowMs = Date.now()): string {
    if (notStarted) return '未开始';
    const started = entity.createdAt || entity.updatedAt;
    if (!started) return '';
    const startedMs = typeof started === 'string'
        ? Date.parse(started)
        : (started > 9999999999 ? started : started * 1000);
    if (!Number.isFinite(startedMs)) return '';
    const days = Math.max(0, Math.floor((nowMs - startedMs) / 86_400_000));
    return `已进行 ${days || 1} 天`;
}

/** Ended/paused records have no reliable end timestamp in list data, so never infer duration from updatedAt. */
export function formatStatusDuration(kind: 'requirement' | 'bug', status: string | null | undefined, entity: EntityActiveTime, nowMs = Date.now()): string {
    const normalized = String(status ?? '').trim().toLowerCase();
    if (kind === 'requirement') {
        if (['completed', 'terminated'].includes(normalized)) return '';
        return normalized ? formatEntityActiveDays(entity, false, nowMs) : '';
    }
    if (normalized === 'new') return '未开始';
    if (normalized === 'resolved') return '待确认';
    if (['handling', 'verifying', 'reopened'].includes(normalized)) return formatEntityActiveDays(entity, false, nowMs);
    return '';
}
