import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { request } from '@/utils/request';
import { metricsRequestTimeout } from '@/api/metricsApi';

export type TaskDeliveryRange = '30' | '90' | 'quarter' | 'custom';
export type TaskDeliveryDimension = 'person' | 'role' | 'biz';
export type TaskDeliverySort = 'total' | 'scheduleRate' | 'onTimeRate' | 'overdue' | 'unscheduled';

export interface TaskDeliverySummary {
    total: number;
    scheduled: number;
    scheduleRate: number | null;
    onTime: number;
    due: number;
    onTimeRate: number | null;
    overdueOpen: number;
    unscheduled: number;
}

export interface TaskDeliveryTask {
    id: string;
    title: string;
    ownerName: string;
    role: string;
    business: string;
    requirementId: string;
    requirementNo: string;
    requirementTitle: string;
    start: string;
    due: string;
    done: string;
    status: string;
    tone: string;
}

export interface TaskDeliveryGroup extends TaskDeliverySummary {
    key: string;
    name: string;
    people: number;
    tasks: TaskDeliveryTask[];
}

export interface TaskDeliveryResponse {
    asOf: string;
    range: TaskDeliveryRange;
    dimension: TaskDeliveryDimension;
    summary: TaskDeliverySummary;
    groups: TaskDeliveryGroup[];
}

export interface TaskDeliveryQuery {
    range: TaskDeliveryRange;
    from?: string;
    to?: string;
    dimension: TaskDeliveryDimension;
    q: string;
    businessIds?: string[];
    sort: TaskDeliverySort;
    dir: 'asc' | 'desc';
}

export function fetchTaskDelivery(query: TaskDeliveryQuery) {
    const params = new URLSearchParams({
        range: query.range,
        dimension: query.dimension,
        sort: query.sort,
        dir: query.dir,
    });
    if (query.range === 'custom') {
        params.set('from', query.from ?? '');
        params.set('to', query.to ?? '');
    }
    if (query.q.trim()) params.set('q', query.q.trim());
    if (query.businessIds?.length) params.set('businessIds', query.businessIds.join(','));
    return request.get<TaskDeliveryResponse>(`/api/metrics/task-delivery?${params.toString()}`, { timeout: metricsRequestTimeout }).then((response) => response.data);
}

export function useTaskDelivery(query: TaskDeliveryQuery) {
    return useQuery({
        queryKey: ['metrics', 'task-delivery', query],
        queryFn: () => fetchTaskDelivery(query),
        placeholderData: keepPreviousData,
        enabled: query.range !== 'custom' || Boolean(query.from && query.to),
    });
}
