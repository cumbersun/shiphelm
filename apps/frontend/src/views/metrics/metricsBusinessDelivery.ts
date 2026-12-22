import { getDeliveryOutlierConfig, type DeliveryOutlierConfig } from './metricsOutlierRules';
import type { SortingState } from '@tanstack/react-table';

import type { BusinessDeliveryMetric, DeliveryCycleDetailItem } from '@/api/metricsApi';

interface BusinessDeliveryPage {
    rows: BusinessDeliveryMetric[];
    pageCount: number;
    totalParents: number;
}

export type BusinessDeliveryIssueCode =
    | 'count_mismatch'
    | 'missing_samples'
    | 'high_exclusion'
    | 'slow_delivery'
    | 'low_completion';

export interface BusinessDeliveryIssue {
    code: BusinessDeliveryIssueCode;
    label: string;
    detail: string;
    severity: 1 | 2 | 3 | 4;
}

export function getBusinessDeliveryIssues(row: BusinessDeliveryMetric): BusinessDeliveryIssue[] {
    const issues: BusinessDeliveryIssue[] = [];
    const candidateCount = row.sampleCount + row.excludedCount;
    const completionRate = row.total > 0 ? row.completed / row.total : 0;
    const exclusionRate = candidateCount > 0 ? row.excludedCount / candidateCount : 0;

    if (row.completed > row.total) {
        issues.push({
            code: 'count_mismatch',
            label: '数量矛盾',
            detail: `已完成 ${row.completed} 大于全部需求 ${row.total}`,
            severity: 4,
        });
    }
    if (row.sampleCount === 0 && row.excludedCount > 0) {
        issues.push({
            code: 'missing_samples',
            label: '候选全部排除',
            detail: `本期 ${row.excludedCount} 条候选样本全部被排除`,
            severity: 3,
        });
    }
    if (candidateCount >= 3 && exclusionRate >= 0.2) {
        issues.push({
            code: 'high_exclusion',
            label: '排除率高',
            detail: `${row.excludedCount}/${candidateCount} 条候选样本被排除（${Math.round(exclusionRate * 100)}%）`,
            severity: 3,
        });
    }
    if (row.avgDeliveryDays != null && row.avgDeliveryDays > 7) {
        issues.push({
            code: 'slow_delivery',
            label: row.avgDeliveryDays > 14 ? '周期严重偏高' : '周期偏高',
            detail: `平均交付周期 ${row.avgDeliveryDays.toFixed(2)} 天`,
            severity: row.avgDeliveryDays > 14 ? 3 : 2,
        });
    }
    if (row.total >= 5 && completionRate <= 0.3) {
        issues.push({
            code: 'low_completion',
            label: '完成率低',
            detail: `已完成 ${row.completed}/${row.total}（${Math.round(completionRate * 100)}%）`,
            severity: 1,
        });
    }

    return issues.sort((left, right) => right.severity - left.severity);
}

export function getBusinessDeliveryIssueScore(row: BusinessDeliveryMetric): number {
    const issues = getBusinessDeliveryIssues(row);
    return issues.reduce((score, issue) => score + issue.severity, 0) * 10 + (issues[0]?.severity ?? 0);
}

export interface DeliveryDetailDiagnosis {
    label: string;
    detail: string;
    severity: 'danger' | 'warning';
}

export interface BusinessDeliveryChartRow {
    businessId: string;
    businessName: string;
    avgDeliveryDays: number;
    sampleCount: number;
    excludedCount: number;
    hasData: boolean;
}

export function getBusinessDeliveryBarTone(
    row: BusinessDeliveryChartRow,
    averageDays: number | null,
): 'warning' | 'success' | 'muted' {
    if (!row.hasData) return 'muted';
    return averageDays != null && row.avgDeliveryDays > averageDays ? 'warning' : 'success';
}

export function buildBusinessDeliveryChartRows(items: BusinessDeliveryMetric[]): BusinessDeliveryChartRow[] {
    return items
        .map((item) => ({
            businessId: item.businessId,
            businessName: item.businessName || '-',
            avgDeliveryDays: item.avgDeliveryDays ?? 0,
            sampleCount: item.sampleCount,
            excludedCount: item.excludedCount,
            hasData: item.avgDeliveryDays != null && item.sampleCount > 0,
        }))
        .sort((left, right) => {
            if (left.hasData !== right.hasData) return left.hasData ? -1 : 1;
            return right.avgDeliveryDays - left.avgDeliveryDays;
        });
}

export function getDeliveryDetailDiagnosis(item: DeliveryCycleDetailItem, rules?: Partial<DeliveryOutlierConfig>): DeliveryDetailDiagnosis | null {
    if (item.reason) {
        return { label: '未纳入', detail: item.reason, severity: 'danger' };
    }
    if (item.status === 'DONE' && !item.finish_time) {
        return { label: '字段矛盾', detail: '状态为已完成，但缺少完成时间', severity: 'danger' };
    }
    if (item.status && item.status !== 'DONE' && item.finish_time) {
        return { label: '字段矛盾', detail: '存在完成时间，但需求状态不是已完成', severity: 'danger' };
    }
    if (item.delivery_days != null && item.delivery_days < 0) {
        return { label: '时间倒挂', detail: '完成时间早于创建时间', severity: 'danger' };
    }
    const { deliveryCycleMaxDays } = getDeliveryOutlierConfig(rules);
    if (item.delivery_days != null && item.delivery_days > deliveryCycleMaxDays) {
        return { label: '周期异常', detail: `交付周期 ${item.delivery_days.toFixed(2)} 天，超过 ${deliveryCycleMaxDays} 天`, severity: 'danger' };
    }
    if (item.delivery_days != null && item.delivery_days > 14) {
        return { label: '周期偏高', detail: `交付周期 ${item.delivery_days.toFixed(2)} 天`, severity: 'warning' };
    }
    return null;
}

function compareBusinessDeliveryRows(
    left: BusinessDeliveryMetric,
    right: BusinessDeliveryMetric,
    sorting: SortingState,
): number {
    const primarySort = sorting[0];
    const direction = primarySort?.desc ? -1 : 1;

    if (!primarySort) {
        return (right.avgDeliveryDays ?? -1) - (left.avgDeliveryDays ?? -1);
    }
    if (primarySort.id === 'progress') {
        const leftRatio = left.total > 0 ? left.completed / left.total : 0;
        const rightRatio = right.total > 0 ? right.completed / right.total : 0;
        return (leftRatio - rightRatio) * direction;
    }
    if (primarySort.id === 'sampleCount') {
        return (left.sampleCount - right.sampleCount) * direction;
    }
    if (primarySort.id === 'avgDeliveryDays') {
        return ((left.avgDeliveryDays ?? -1) - (right.avgDeliveryDays ?? -1)) * direction;
    }
    if (primarySort.id === 'diagnosis') {
        return (getBusinessDeliveryIssueScore(left) - getBusinessDeliveryIssueScore(right)) * direction;
    }
    return 0;
}

export function buildBusinessDeliveryPage(
    items: BusinessDeliveryMetric[],
    sorting: SortingState,
    expandedBusinessIds: string[],
    page: number,
    pageSize: number,
): BusinessDeliveryPage {
    const sortedParents = [...items].sort((left, right) => compareBusinessDeliveryRows(left, right, sorting));
    const pageCount = Math.max(1, Math.ceil(sortedParents.length / pageSize));
    const safePage = Math.min(Math.max(1, page), pageCount);
    const pageParents = sortedParents.slice((safePage - 1) * pageSize, safePage * pageSize);
    const expandedIds = new Set(expandedBusinessIds);

    return {
        rows: pageParents.flatMap((parent) => (
            expandedIds.has(parent.businessId) ? [parent, ...(parent.children ?? [])] : [parent]
        )),
        pageCount,
        totalParents: sortedParents.length,
    };
}
