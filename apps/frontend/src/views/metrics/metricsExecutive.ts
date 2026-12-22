import type { DeliveryCycleSegmentMetric, MeegleTypeDist, MetricsOverviewResponse } from '@/api/metricsApi';

export function formatPercent(value: number): string {
    if (!Number.isFinite(value)) return '0.00%';
    return `${(value * 100).toFixed(2)}%`;
}

export function formatDays(value: number): string {
    if (!Number.isFinite(value)) return '0.00 天';
    return `${value.toFixed(2)} 天`;
}

export function formatDwellDays(seconds: number): string {
    if (!Number.isFinite(seconds) || seconds < 0) return '-';
    const days = seconds / 86400;
    if (days > 0 && days < 0.01) return '<0.01 天';
    return `${days.toFixed(days >= 100 ? 1 : 2)} 天`;
}

export function formatSegmentBarValue(value: number): string {
    return formatDays(value);
}

const DELIVERY_COMPLEXITY_ORDER = ['L1', 'L2', 'L3', 'L4'];

export function sortDeliveryComplexitySegments(rows: DeliveryCycleSegmentMetric[]): DeliveryCycleSegmentMetric[] {
    return [...rows].sort((a, b) => {
        const ai = DELIVERY_COMPLEXITY_ORDER.indexOf(a.segment);
        const bi = DELIVERY_COMPLEXITY_ORDER.indexOf(b.segment);
        return (ai === -1 ? 99 : ai) - (bi === -1 ? 99 : bi);
    });
}

export function findTopNodeDwell(data?: MetricsOverviewResponse | null) {
    const rows = data?.nodeDwell ?? [];
    if (rows.length === 0) return null;
    return rows.reduce((max, row) => (row.avgHours > max.avgHours ? row : max), rows[0]);
}

export function findBenchmarkForSegment(
    segment: DeliveryCycleSegmentMetric,
    meegleBySegment: Map<string, MeegleTypeDist>,
): MeegleTypeDist | undefined {
    const key = segment.segment === 'complex' ? '复杂' : segment.segment === 'simple' ? '快速' : '总体';
    return meegleBySegment.get(key);
}

export function buildBenchmarkCopy(
    segments: DeliveryCycleSegmentMetric[],
    meegleBySegment: Map<string, MeegleTypeDist>,
): string {
    if (meegleBySegment.size === 0) return 'Meegle 基线未接入';
    if (segments.length > 0 && !segments.some((item) => findBenchmarkForSegment(item, meegleBySegment))) {
        return 'Meegle 基线已接入，当前分层暂无匹配项';
    }
    return '已接入 Meegle 历史基线（周期起点口径不同）';
}

export function buildExecutiveSummary(
    data: MetricsOverviewResponse | undefined,
    benchmarkCopy: string,
) {
    const agent = data?.agentTaskSuccess;
    const finished = agent?.finished ?? 0;
    const total = agent?.total ?? 0;
    const executionSuccessRate = finished > 0 ? (agent?.success ?? 0) / finished : 0;
    const failureRate = finished > 0 ? (agent?.failed ?? 0) / finished : 0;
    const cancellationRate = total > 0 ? (agent?.cancelled ?? 0) / total : 0;
    const topNode = findTopNodeDwell(data);
    const hasDeliverySamples = (data?.deliveryCycle.count ?? 0) > 0;
    const hasCoverageDenominator = (data?.agentCoverage.totalRequirements ?? 0) > 0;
    const hasArtifactDenominator = (data?.agentArtifactAdoption.total ?? 0) > 0;

    return [
        {
            label: '交付周期',
            value: data && hasDeliverySamples ? `平均 ${formatDays(data.deliveryCycle.avgDays)}` : '暂无数据',
            detail: data
                ? !hasDeliverySamples
                    ? '暂无有效交付样本'
                    : `样本 ${data.deliveryCycle.count} 个`
                : '等待指标返回',
        },
        {
            label: 'Agent 任务成功率',
            value: finished > 0 ? formatPercent(executionSuccessRate) : '暂无数据',
            detail: finished > 0
                ? `任务失败率 ${formatPercent(failureRate)} · 任务取消率 ${formatPercent(cancellationRate)}`
                : `暂无已结束任务 · 任务总数 ${total}`,
        },
        {
            label: 'Agent 需求覆盖率',
            value: data && hasCoverageDenominator ? formatPercent(data.agentCoverage.coverageRate) : '暂无数据',
            detail: data
                ? `覆盖需求 ${data.agentCoverage.coveredRequirements}/${data.agentCoverage.totalRequirements} · 产物采纳率（FINAL 近似） ${hasArtifactDenominator ? formatPercent(data.agentArtifactAdoption.adoptionRate) : '暂无数据'}`
                : '等待指标返回',
        },
        {
            label: '主要瓶颈',
            value: topNode ? topNode.title : '暂无节点',
            detail: topNode ? `平均停留 ${formatDwellDays(topNode.avgSeconds)} · ${benchmarkCopy}` : benchmarkCopy,
        },
    ];
}
