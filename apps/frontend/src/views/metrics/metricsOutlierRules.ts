export interface DeliveryOutlierConfig {
    deliveryCycleMinDays: number;
    deliveryCycleMaxDays: number;
    deliveryStageWaitMaxDays: number;
}

export const DEFAULT_DELIVERY_OUTLIER_CONFIG: DeliveryOutlierConfig = {
    deliveryCycleMinDays: 0.1,
    deliveryCycleMaxDays: 31,
    deliveryStageWaitMaxDays: 31,
};

export const DELIVERY_OUTLIER_KEYS = ['deliveryCycleMinDays', 'deliveryCycleMaxDays', 'deliveryStageWaitMaxDays'] as const;

export function isValidDeliveryOutlierConfig(config: DeliveryOutlierConfig): boolean {
    return DELIVERY_OUTLIER_KEYS.every(key => Number.isFinite(config[key]) && config[key] >= 0 && config[key] <= Number.MAX_VALUE / 86400)
        && config.deliveryCycleMaxDays > 0
        && config.deliveryStageWaitMaxDays > 0
        && config.deliveryCycleMinDays <= config.deliveryCycleMaxDays;
}

export function getDeliveryOutlierConfig(value?: Partial<DeliveryOutlierConfig>): DeliveryOutlierConfig {
    const config = { ...DEFAULT_DELIVERY_OUTLIER_CONFIG, ...value };
    return isValidDeliveryOutlierConfig(config) ? config : { ...DEFAULT_DELIVERY_OUTLIER_CONFIG };
}

export function deliveryOutlierParams(value?: Partial<DeliveryOutlierConfig>): Record<string, number> {
    const params: Record<string, number> = {};
    for (const key of DELIVERY_OUTLIER_KEYS) {
        const candidate = value?.[key];
        if (typeof candidate === 'number') params[key] = candidate;
    }
    return params;
}

export function deliveryOutlierFormula(value?: Partial<DeliveryOutlierConfig>): string {
    const config = getDeliveryOutlierConfig(value);
    return `开启排除异常时，排除交付周期小于 ${config.deliveryCycleMinDays} 天、大于 ${config.deliveryCycleMaxDays} 天，或任一核心阶段等待超过 ${config.deliveryStageWaitMaxDays} 天的需求，边界值保留。`;
}
