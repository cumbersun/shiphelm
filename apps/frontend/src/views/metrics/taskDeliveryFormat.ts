export function formatTaskRate(rate: number | null | undefined): string {
    if (rate == null || !Number.isFinite(rate)) return '暂无数据';
    return `${Math.round(rate * 100)}%`;
}

export function taskRateColor(rate: number | null | undefined): string | undefined {
    if (rate == null || !Number.isFinite(rate)) return undefined;
    const percent = Math.round(rate * 100);
    if (percent >= 90) return 'var(--color-function-success, #12b886)';
    if (percent >= 75) return 'var(--app-warning, #f5a623)';
    return 'var(--color-function-error, #f04438)';
}

export const taskDeliveryDimensionLabel = {
    person: '负责人',
    role: '角色',
    biz: '业务线',
} as const;
