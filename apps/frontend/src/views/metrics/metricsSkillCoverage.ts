export interface SkillCoverageCounts { totalTasks: number; coveredTasks: number; runs: number; successfulRuns: number; inProgressRuns?: number; }
export interface SkillCoveragePeriod extends SkillCoverageCounts { month: string; }
export interface SkillCoverageMetrics {
    roles?: (SkillCoverageCounts & { nodeCode: string })[];
    summary: SkillCoverageCounts;
    trend: SkillCoveragePeriod[];
    current: SkillCoveragePeriod;
    previous: SkillCoveragePeriod;
}
export function coveragePercent(numerator: number, denominator: number) {
    return denominator > 0 ? `${(numerator / denominator * 100).toFixed(1)}%` : '暂无数据';
}
export function coverageDifference(current: number, total: number, previous: number, previousTotal: number) {
    if (!total || !previousTotal) return '—';
    const difference = Number(((current / total - previous / previousTotal) * 100).toFixed(1));
    return `${difference > 0 ? '+' : ''}${difference.toFixed(1)}pp`;
}
