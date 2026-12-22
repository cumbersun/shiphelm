import type { AgentTaskSuccessMetric } from '@/api/metricsApi';

export interface AgentTaskRateBreakdown {
    executionSuccessRate: number;
    failureRate: number;
    cancellationRate: number;
    finished: number;
    total: number;
    success: number;
    failed: number;
    cancelled: number;
}

function safeRate(num: number, den: number): number {
    if (!Number.isFinite(num) || !Number.isFinite(den) || den <= 0) return 0;
    return num / den;
}

export function getAgentTaskRateBreakdown(metric?: AgentTaskSuccessMetric | null): AgentTaskRateBreakdown {
    const total = metric?.total ?? 0;
    const success = metric?.success ?? 0;
    const failed = metric?.failed ?? 0;
    const cancelled = metric?.cancelled ?? 0;
    const finished = metric?.finished ?? success + failed + cancelled;

    return {
        executionSuccessRate: safeRate(success, finished),
        failureRate: safeRate(failed, finished),
        cancellationRate: safeRate(cancelled, total),
        finished,
        total,
        success,
        failed,
        cancelled,
    };
}
