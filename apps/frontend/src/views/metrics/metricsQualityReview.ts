import type { QualityReviewMetrics } from '@/api/metricsApi';

export interface QualityReviewMetricCard {
    label: string;
    value: string;
    detail: string;
}

function formatHours(value: number): string {
    if (value > 0 && value < 1 / 60) return `${(value * 3600).toFixed(1)} 秒`;
    if (value > 0 && value < 1) return `${(value * 60).toFixed(1)} 分钟`;
    return `${value.toFixed(2)} 小时`;
}

function formatPercent(value: number): string {
    return `${(value * 100).toFixed(1)}%`;
}

export function buildQualityReviewMetricCards(metrics: QualityReviewMetrics): QualityReviewMetricCard[] {
    const duration = metrics.reviewDuration;
    const adoption = metrics.suggestionAdoption;
    const distribution = metrics.checkItemDistribution;
    const aiMetricsUnavailable = metrics.aiMetricsAvailable === false;
    const durationUnavailable = duration.available === false;
    const leadingItem = distribution.reduce<(typeof distribution)[number] | undefined>(
        (current, item) => (!current || item.count > current.count ? item : current),
        undefined,
    );

    return [
        {
            label: '审查节点耗时',
            value: durationUnavailable ? '数据源不可用' : duration.count > 0 ? formatHours(duration.avgHours) : '暂无数据',
            detail: durationUnavailable
                ? '无法排除自动通过样本'
                : duration.count > 0
                ? `${duration.count} 个样本 · P95 ${formatHours(duration.p95Hours)}`
                : '暂无已完成的质量审查样本',
        },
        {
            label: 'AI 建议采纳率',
            value: aiMetricsUnavailable ? '数据源不可用' : adoption.valid > 0 ? formatPercent(adoption.adoptionRate) : '暂无数据',
            detail: aiMetricsUnavailable
                ? '质量审查明细数据源未连接'
                : adoption.valid > 0
                ? `已采纳 ${adoption.adopted} / 有效建议 ${adoption.valid}`
                : '暂无有效 AI 建议',
        },
        {
            label: '检查项占比',
            value: aiMetricsUnavailable ? '数据源不可用' : leadingItem ? `${leadingItem.label} ${formatPercent(leadingItem.rate)}` : '暂无数据',
            detail: aiMetricsUnavailable
                ? '质量审查明细数据源未连接'
                : distribution.length > 0
                ? distribution.map((item) => `${item.label} ${item.count}（${formatPercent(item.rate)}）`).join(' · ')
                : '暂无命中检查项',
        },
    ];
}
