export interface StageWaitingMetric {
    nodeCode: string;
    title: string;
    count: number;
    avgSeconds: number;
    avgWaitingSeconds?: number;
    avgExecutionSeconds?: number;
}
export function buildStageWaitingRows(stages: StageWaitingMetric[] | undefined) {
    const rows = (stages ?? []).map(stage => {
        const hasCycle = stage.count > 0 && Number.isFinite(stage.avgSeconds) && stage.avgSeconds > 0;
        const wait = stage.avgWaitingSeconds;
        const execution = stage.avgExecutionSeconds;
        const hasWaiting = hasCycle && wait != null && execution != null && Number.isFinite(wait) && Number.isFinite(execution)
            && wait >= 0 && execution >= 0 && wait <= stage.avgSeconds && Math.abs(wait + execution - stage.avgSeconds) <= .02;
        return { ...stage, cycleDays: hasCycle ? stage.avgSeconds / 86400 : null,
            executionDays: hasWaiting ? execution / 86400 : null,
            waitingDays: hasWaiting ? wait / 86400 : null, waitingShare: hasWaiting ? wait / stage.avgSeconds : null };
    });
    const maximum = Math.max(0, ...rows.map(row => row.cycleDays ?? 0));
    return rows.map(row => {
        const barPercent = maximum && row.cycleDays != null ? row.cycleDays / maximum * 100 : 0;
        const waitingBarPercent = row.waitingShare == null ? null : barPercent * row.waitingShare;
        return { ...row, barPercent, waitingBarPercent,
            executionBarPercent: waitingBarPercent == null ? null : barPercent - waitingBarPercent };
    });
}
