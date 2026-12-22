/** Publication timestamps use the Console's fixed UTC+08 zone and minute precision. */
export function formatAnnouncementTime(value: string): string {
    const timestamp = new Date(value).getTime();
    if (!value || !Number.isFinite(timestamp)) return '未知';
    return `${new Date(timestamp + 8 * 60 * 60 * 1000).toISOString().slice(0, 16).replace('T', ' ')}（UTC+08）`;
}
