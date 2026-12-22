/** 用例管理平台的时间展示：后端时间串 → 北京时间 yyyy-MM-dd HH:mm（与需求列表同一时区口径），解析失败回退原文。 */
export function formatCaseDateTime(value?: string): string {
    if (!value) return '-';
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return value;
    return new Intl.DateTimeFormat('zh-CN', {
        timeZone: 'Asia/Shanghai',
        year: 'numeric',
        month: '2-digit',
        day: '2-digit',
        hour: '2-digit',
        minute: '2-digit',
        hour12: false,
    }).format(date).replace(/\//g, '-');
}
