export function timestampToMs(value?: number) {
    if (!value) return 0;
    return value > 9999999999 ? value : value * 1000;
}


function formatShanghaiDateTime(ms: number) {
    const formatter = new Intl.DateTimeFormat('en-CA', {
        timeZone: 'Asia/Shanghai',
        year: 'numeric',
        month: '2-digit',
        day: '2-digit',
        hour: '2-digit',
        minute: '2-digit',
        second: '2-digit',
        hour12: false,
    });
    const parts = formatter.formatToParts(new Date(ms));
    const map = new Map(parts.map((part) => [part.type, part.value]));
    return `${map.get('year')}-${map.get('month')}-${map.get('day')} ${String(Number(map.get('hour') ?? 0)).padStart(2, '0')}:${String(Number(map.get('minute') ?? 0)).padStart(2, '0')}:${String(Number(map.get('second') ?? 0)).padStart(2, '0')}`;
}

export function formatSkillTime(value?: number) {
    const ms = timestampToMs(value);
    if (!ms) return '暂无';
    return new Intl.DateTimeFormat('zh-CN', {
        timeZone: 'Asia/Shanghai',
        year: 'numeric',
        month: '2-digit',
        day: '2-digit',
        hour: '2-digit',
        minute: '2-digit',
    }).format(new Date(ms));
}

export function formatSkillHistoryTime(value?: number) {
    const ms = timestampToMs(value);
    if (!ms) return '暂无';
    return formatShanghaiDateTime(ms);
}

function shanghaiDateParts(ms: number) {
    const parts = new Intl.DateTimeFormat('en-CA', {
        timeZone: 'Asia/Shanghai',
        year: 'numeric',
        month: '2-digit',
        day: '2-digit',
    }).formatToParts(new Date(ms));
    const values = new Map(parts.map((part) => [part.type, part.value]));
    return {
        year: Number(values.get('year')),
        month: values.get('month') ?? '01',
        day: values.get('day') ?? '01',
    };
}

export function formatSkillUsageTime(value?: number, nowMs = Date.now()) {
    const ms = timestampToMs(value);
    if (!ms) return '—';

    const elapsedMs = Math.max(0, nowMs - ms);
    const minuteMs = 60 * 1_000;
    const hourMs = 60 * minuteMs;
    if (elapsedMs < minuteMs) return '刚刚';
    if (elapsedMs < hourMs) return `${Math.floor(elapsedMs / minuteMs)}分钟前`;
    if (elapsedMs < 24 * hourMs) return `${Math.floor(elapsedMs / hourMs)}小时前`;

    const current = shanghaiDateParts(nowMs);
    const used = shanghaiDateParts(ms);
    const currentDay = Date.UTC(current.year, Number(current.month) - 1, Number(current.day));
    const usedDay = Date.UTC(used.year, Number(used.month) - 1, Number(used.day));
    if ((currentDay - usedDay) / (24 * hourMs) === 1) return '昨天';
    if (current.year === used.year) return `${used.month}-${used.day}`;
    return `${used.year}-${used.month}-${used.day}`;
}
