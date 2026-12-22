import type { BusinessDeliveryMetric, BusinessThroughputMetric, DeliveryCycleSegmentMetric, PlatformUsageResponse } from '@/api/metricsApi';
import { DELIVERY_TARGET_DAYS } from './metricsDeliveryCharts';

export interface BusinessTargetSort {
    key: 'created' | 'completed' | 'days';
    direction: 'asc' | 'desc';
}

export function getBusinessTargetStatus(days: number) {
    if (days <= DELIVERY_TARGET_DAYS) return '达标';
    return days <= Number((DELIVERY_TARGET_DAYS * 1.1).toFixed(2)) ? '略超' : '偏慢';
}
export function buildFormRows(segments: DeliveryCycleSegmentMetric[] | undefined) {
    return [{ segment: 'product', label: '产品需求' }, { segment: 'quick_opt', label: '快速优化' }].map(form => {
        const row = segments?.find(item => item.segment === form.segment && item.count > 0);
        return { ...form, count: row?.count ?? 0, avgDays: row?.avgDays ?? null, p50Days: row?.p50Days ?? null, p80Days: row?.p80Days ?? null,
            delta: row ? Number((row.avgDays - DELIVERY_TARGET_DAYS).toFixed(2)) : null };
    });
}
export function buildBusinessTargetRows(
    items: BusinessDeliveryMetric[] | undefined,
    sort: BusinessTargetSort = { key: 'days', direction: 'desc' },
    throughput?: BusinessThroughputMetric[],
) {
    const countsById = new Map(throughput?.map(item => [item.businessId, item]));
    return (items ?? []).map(row => {
        const days = row.sampleCount > 0 && row.avgDeliveryDays != null && Number.isFinite(row.avgDeliveryDays) ? row.avgDeliveryDays : null;
        const counts = countsById.get(row.businessId);
        const sortValue = sort.key === 'days' ? days : counts?.[sort.key];
        return { ...row, days, sortValue, createdCount: counts?.created, completedCount: counts?.completed,
            delta: days == null ? null : Number((days - DELIVERY_TARGET_DAYS).toFixed(2)), status: days == null ? '暂无数据' : getBusinessTargetStatus(days) };
    }).sort((a, b) => {
        if (a.sortValue == null) return b.sortValue == null ? 0 : 1;
        if (b.sortValue == null) return -1;
        return sort.direction === 'asc' ? a.sortValue - b.sortValue : b.sortValue - a.sortValue;
    });
}
export function buildVisibleBusinessTargetRows(
    items: BusinessDeliveryMetric[] | undefined,
    expandedIds: string[],
    sort?: BusinessTargetSort,
    throughput?: PlatformUsageResponse,
) {
    return buildBusinessTargetRows(items, sort, throughput?.byParentBusiness).flatMap(row => [
        { ...row, depth: 0 },
        ...(expandedIds.includes(row.businessId) ? buildBusinessTargetRows(row.children, sort, throughput?.byBusiness).map(child => ({ ...child, depth: 1 })) : []),
    ]);
}
