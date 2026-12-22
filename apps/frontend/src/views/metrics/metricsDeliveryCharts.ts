import type { DeliveryCycleMetric, DeliveryCycleSegmentMetric } from '@/api/metricsApi';

export const DELIVERY_TARGET_DAYS = 15.3;
export const MEEGLE_BASELINE_DAYS = 21.79;
export interface DeliveryTrendPoint { period: string; bucket: string; count: number; avgDays: number; p10Days: number; p20Days: number; p30Days: number; p40Days: number; p50Days: number; p60Days: number; p70Days: number; p80Days: number; p90Days: number; }
export type DeliveryTrendPeriod = 'month' | 'week';

export function buildTrendRows(points: DeliveryTrendPoint[] | undefined, period: DeliveryTrendPeriod) {
    return (points ?? []).filter(point => point.period === period && point.count > 0)
        .sort((a, b) => a.bucket.localeCompare(b.bucket))
        .map(point => ({ ...point, baselineDays: DELIVERY_TARGET_DAYS, label: period === 'month' ? point.bucket.slice(0, 7) : point.bucket }));
}

const DELIVERY_PERCENTILES = [10, 20, 30, 40, 50, 60, 70, 80, 90] as const;

export function buildPercentileRows(metric: DeliveryCycleMetric | undefined) {
    if (!metric || metric.count <= 0) return [];
    return DELIVERY_PERCENTILES.map(percentile => {
        const value = metric[`p${percentile}Days` as keyof DeliveryCycleMetric];
        return typeof value === 'number' ? { label: `P${percentile}`, days: value } : null;
    }).filter((row): row is { label: string; days: number } => row !== null);
}

const COMPLEXITY_LABELS = ['配置 / 文案 / 参数级', '功能 / 规则级', '跨端 / 跨系统级', '建站 / 专项级', '其他'];
export function buildComplexityRows(segments: DeliveryCycleSegmentMetric[] | undefined) {
    return COMPLEXITY_LABELS.map((label, index) => {
        const segment = index === 4 ? 'complexity_other' : `L${index + 1}`;
        const metric = segments?.find(item => item.segment === segment && item.count > 0);
        return { segment, label: segment === 'complexity_other' ? label : `${segment} ${label}`, count: metric?.count ?? 0,
            avgDays: metric?.avgDays ?? null, p50Days: metric?.p50Days ?? null, p80Days: metric?.p80Days ?? null,
            delta: metric ? Number((metric.avgDays - DELIVERY_TARGET_DAYS).toFixed(2)) : null,
            smallSample: !!metric && metric.count < 30 };
    });
}
