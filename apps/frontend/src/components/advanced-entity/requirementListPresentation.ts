/** 需求列表统一按北京时间显示；保留日期粒度或精确到秒。 */
export function formatRequirementListTime(value: unknown, includeTime = false): string | undefined {
    if (value === null || value === undefined || value === '') return undefined;
    let timestamp: number;
    if (typeof value === 'number' || (typeof value === 'string' && /^\d+(?:\.\d+)?$/.test(value.trim()))) {
        const numeric = Number(value);
        if (!Number.isFinite(numeric) || numeric <= 0) return undefined;
        timestamp = numeric > 9_999_999_999 ? numeric : numeric * 1000;
    } else if (typeof value === 'string') {
        const normalized = value.trim().replace(' ', 'T');
        // 服务端不带时区的日期时间沿用需求管理的北京时间口径。
        const localDate = /^\d{4}-\d{2}-\d{2}$/.test(normalized);
        const localTime = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}(?::\d{2}(?:\.\d+)?)?$/.test(normalized);
        timestamp = Date.parse(localDate ? `${normalized}T00:00:00+08:00` : localTime ? `${normalized}+08:00` : normalized);
    } else return undefined;
    if (!Number.isFinite(timestamp)) return undefined;
    const parts = new Intl.DateTimeFormat('zh-CN', {
        timeZone: 'Asia/Shanghai', year: 'numeric', month: '2-digit', day: '2-digit',
        ...(includeTime ? { hour: '2-digit', minute: '2-digit', second: '2-digit', hourCycle: 'h23' as const } : {}),
    }).formatToParts(timestamp);
    const part = (type: Intl.DateTimeFormatPartTypes) => parts.find(item => item.type === type)?.value;
    const date = `${part('year')}-${part('month')}-${part('day')}`;
    return includeTime ? `${date} ${part('hour')}:${part('minute')}:${part('second')}` : date;
}

/** Only requirement date columns; never infer a business date from its display label. */
export function requirementTimeKind(key: string): 'date' | 'timestamp' | undefined {
    if (['created_at', 'updated_at', 'released_at', 'completed_at', 'proposed_at'].includes(key)) return 'timestamp';
    if (['released_date', 'fe_expected_release_date', 'app_expected_release_date', 'server_expected_release_date', 'expected_go_live'].includes(key)) return 'date';
    return undefined;
}

export function formatRequirementListSchedule(schedule: { plannedStartAt?: string; plannedEndAt?: string }): string {
    const start = formatRequirementListTime(schedule.plannedStartAt);
    const end = formatRequirementListTime(schedule.plannedEndAt);
    if (start && end) return start === end ? start : `${start} ～ ${end}`;
    if (start) return `开始于 ${start}`;
    if (end) return `截止 ${end}`;
    return '待排期';
}
