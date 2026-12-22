/** 动态区 Abee 待确认卡：进入 awaiting_user 后固定 5 分钟无操作自动取消。 */
export const ACTIVITY_ABEE_AWAITING_IDLE_MS = 5 * 60 * 1000;

/** 动态区 Abee 流式中：从进入 running 起 5 分钟仍未收口则终止。 */
export const ACTIVITY_ABEE_RUNNING_TIMEOUT_MS = 5 * 60 * 1000;

export const ACTIVITY_ABEE_RUNNING_TIMEOUT_MESSAGE = 'Abee 5分钟没响应，请重试';

export type AbeeAwaitingIdlePending = {
    replyId: string;
    phase: 'running' | 'awaiting_user' | 'persisting';
    idleTimeoutId?: ReturnType<typeof setTimeout>;
};

export function canAutoDismissAbeeAwaiting(
    pending: AbeeAwaitingIdlePending | null | undefined,
    replyId: string,
): boolean {
    return Boolean(pending && pending.replyId === replyId && pending.phase === 'awaiting_user');
}

export function canTimeoutAbeeRunning(
    pending: AbeeAwaitingIdlePending | null | undefined,
    replyId: string,
): boolean {
    return Boolean(pending && pending.replyId === replyId && pending.phase === 'running');
}

export function clearAbeeAwaitingIdleTimer(pending: AbeeAwaitingIdlePending | null | undefined): void {
    if (pending?.idleTimeoutId !== undefined) {
        clearTimeout(pending.idleTimeoutId);
    }
    if (pending) {
        pending.idleTimeoutId = undefined;
    }
}

export function armAbeeAwaitingIdleTimer(
    pending: AbeeAwaitingIdlePending,
    onIdle: () => void,
    delayMs = ACTIVITY_ABEE_AWAITING_IDLE_MS,
): void {
    clearAbeeAwaitingIdleTimer(pending);
    pending.idleTimeoutId = setTimeout(onIdle, delayMs);
}

/** 流式 running 阶段硬超时；与 awaiting 共用 idleTimeoutId，两阶段互斥。 */
export function armAbeeRunningTimeout(
    pending: AbeeAwaitingIdlePending,
    onTimeout: () => void,
    delayMs = ACTIVITY_ABEE_RUNNING_TIMEOUT_MS,
): void {
    armAbeeAwaitingIdleTimer(pending, onTimeout, delayMs);
}
