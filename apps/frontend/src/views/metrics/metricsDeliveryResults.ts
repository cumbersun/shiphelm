import { deliveryOutlierFormula, type DeliveryOutlierConfig } from './metricsOutlierRules';
import { MEEGLE_BASELINE_DAYS } from './metricsDeliveryCharts';
import type { DeliveryCycleMetric } from '@/api/metricsApi';
import { formatDays } from './metricsExecutive';

export const DELIVERY_CYCLE_FORMULA = '产品需求：需求完成时间 − 需求设计节点开始时间；快速优化：需求完成时间 − 需求开发节点开始时间。仅统计已完成需求；缺少指定起点或完成时间早于起点时不计入有效样本。异常样本按顶部“排除异常”中配置的交付周期上下限和阶段等待上限排除。';



export function buildDeliveryResultCards(cycle: DeliveryCycleMetric | undefined, rules?: Partial<DeliveryOutlierConfig>) {
    const hasSamples = !!cycle && cycle.count > 0;
    const baselineDays = MEEGLE_BASELINE_DAYS;
    const improvementDays = hasSamples ? baselineDays - cycle.avgDays : 0;
    const improvementRate = hasSamples ? improvementDays / baselineDays : 0;
    const improvementLabel = improvementDays >= 0 ? '提升' : '下降';
    const improvementDetail = hasSamples
        ? `样本 ${cycle.count} · 基线 ${baselineDays.toFixed(2)} 天 · ${improvementLabel} ${Math.abs(improvementRate * 100).toFixed(1)}%`
        : '暂无有效交付样本';
    return [
        {
            label: '平均交付周期',
            drilldown: true,
            value: hasSamples ? formatDays(cycle.avgDays) : '暂无数据',
            detail: improvementDetail,
            formula: `有效样本交付周期之和 / 有效样本数。Meegle 历史交付周期参考基线固定为 ${baselineDays.toFixed(2)} 天，不随当前筛选条件或有效样本数变化。${DELIVERY_CYCLE_FORMULA}${deliveryOutlierFormula(rules)}`,
        },
        {
            label: 'P50 交付周期',
            drilldown: true,
            value: hasSamples ? formatDays(cycle.p50Days) : '暂无数据',
            detail: '有效交付样本周期 P50',
            formula: '按交付周期升序排列，位置 = 1 +（样本数 − 1）× 50%，非整数位置在相邻样本间线性插值，得到连续分位数 P50。与平均交付周期使用相同的有效样本；无样本显示暂无数据。',
        },
        {
            label: 'P80 交付周期',
            drilldown: true,
            value: hasSamples ? formatDays(cycle.p80Days) : '暂无数据',
            detail: '有效交付样本周期 P80',
            formula: '按交付周期升序排列，位置 = 1 +（样本数 − 1）× 80%，非整数位置在相邻样本间线性插值，得到连续分位数 P80。与平均交付周期使用相同的有效样本；无样本显示暂无数据。',
        },
    ];
}
