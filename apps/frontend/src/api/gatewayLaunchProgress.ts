import type { GatewayTaskProgressData } from './gatewayApi';

const SUCCESS_STATUSES = ['success', 'completed', 'done'];
const FAILURE_STATUSES = ['failed', 'error', 'cancelled', 'canceled', 'stopped'];

export function shouldPollGatewayTaskProgress(progress?: GatewayTaskProgressData | null): boolean {
    if (!progress) return true;
    const status = progress.status?.trim().toLowerCase();
    return !SUCCESS_STATUSES.includes(status) && !FAILURE_STATUSES.includes(status);
}

/** POST /api/launch only acknowledges acceptance; GET reports the actual launch result. */
export async function waitForGatewayTaskLaunch(
    fetchProgress: () => Promise<GatewayTaskProgressData>,
    { timeoutMs = 180_000, pollIntervalMs = 1000 } = {},
): Promise<void> {
    const deadline = Date.now() + timeoutMs;
    while (true) {
        const progress = await fetchProgress();
        const status = progress.status?.trim().toLowerCase();
        if (SUCCESS_STATUSES.includes(status)) return;
        if (FAILURE_STATUSES.includes(status)) {
            throw new Error(progress.error?.trim() || '本地工具启动失败或已终止');
        }
        if (Date.now() >= deadline) {
            throw new Error('等待本地工具启动超时，请检查本地代理任务状态');
        }
        await new Promise<void>((resolve) => setTimeout(resolve, Math.min(pollIntervalMs, deadline - Date.now())));
    }
}
