import { DEFAULT_DELIVERY_OUTLIER_CONFIG, DELIVERY_OUTLIER_KEYS, getDeliveryOutlierConfig, type DeliveryOutlierConfig } from './metricsOutlierRules';
export type MetricsRequirementStatus = 'completed' | 'all';

export interface MetricsFilterSearchState extends Partial<DeliveryOutlierConfig> {
    spaceId?: string;
    businessId?: string;
    requirementStatus: MetricsRequirementStatus;
    excludeDeliveryOutliers: boolean;
    from?: string;
    to?: string;
}

export const METRICS_FILTER_STORAGE_KEY = 'metrics-filter-state';
const METRICS_FILTER_KEYS = [...DELIVERY_OUTLIER_KEYS, 'spaceId', 'businessId', 'requirementStatus', 'excludeDeliveryOutliers', 'from', 'to'];
const DATE_PATTERN = /^\d{4}-\d{2}-\d{2}$/;

function readDate(value: string | null): string | undefined {
    return value && DATE_PATTERN.test(value) ? value : undefined;
}

export function readMetricsFilterSearchState(params: URLSearchParams): MetricsFilterSearchState {
    const requirementStatus = params.get('requirementStatus');
    const rules = { ...DEFAULT_DELIVERY_OUTLIER_CONFIG };
    for (const key of DELIVERY_OUTLIER_KEYS) {
        const raw = params.get(key);
        if (raw !== null && raw.trim() !== '') rules[key] = Number(raw);
    }
    return {
        ...getDeliveryOutlierConfig(rules),
        spaceId: params.get('spaceId') || undefined,
        businessId: params.get('businessId') || undefined,
        requirementStatus: requirementStatus === 'all' ? 'all' : 'completed',
        excludeDeliveryOutliers: params.get('excludeDeliveryOutliers') !== 'false',
        from: readDate(params.get('from')),
        to: readDate(params.get('to')),
    };
}

export function hasMetricsFilterSearchState(params: URLSearchParams): boolean {
    return METRICS_FILTER_KEYS.some((key) => params.has(key));
}

function writeParam(params: URLSearchParams, key: string, value?: string) {
    if (value) params.set(key, value);
    else params.delete(key);
}

export function writeMetricsFilterSearchState(params: URLSearchParams, state: MetricsFilterSearchState): URLSearchParams {
    const next = new URLSearchParams(params);
    for (const key of DELIVERY_OUTLIER_KEYS) writeParam(next, key, state[key] === undefined ? undefined : String(state[key]));
    writeParam(next, 'spaceId', state.spaceId);
    writeParam(next, 'businessId', state.businessId);
    writeParam(next, 'requirementStatus', state.requirementStatus);
    writeParam(next, 'excludeDeliveryOutliers', state.excludeDeliveryOutliers ? 'true' : 'false');
    writeParam(next, 'from', state.from);
    writeParam(next, 'to', state.to);
    return next;
}

export function readMetricsFilterStorage(storage?: Storage): MetricsFilterSearchState | undefined {
    const target = storage ?? (typeof window !== 'undefined' ? window.localStorage : undefined);
    if (!target) return undefined;
    try {
        const raw = target.getItem(METRICS_FILTER_STORAGE_KEY);
        if (!raw) return undefined;
        const value = JSON.parse(raw) as Record<string, unknown>;
        const params = new URLSearchParams();
        for (const key of METRICS_FILTER_KEYS) {
            const item = value[key];
            if (DELIVERY_OUTLIER_KEYS.includes(key as typeof DELIVERY_OUTLIER_KEYS[number]) && typeof item === 'number') params.set(key, String(item));
            if (typeof item === 'string') params.set(key, item);
            if (key === 'excludeDeliveryOutliers' && typeof item === 'boolean') params.set(key, String(item));
        }
        return readMetricsFilterSearchState(params);
    } catch {
        return undefined;
    }
}

export function writeMetricsFilterStorage(state: MetricsFilterSearchState, storage?: Storage): void {
    const target = storage ?? (typeof window !== 'undefined' ? window.localStorage : undefined);
    if (!target) return;
    target.setItem(METRICS_FILTER_STORAGE_KEY, JSON.stringify(state));
}
