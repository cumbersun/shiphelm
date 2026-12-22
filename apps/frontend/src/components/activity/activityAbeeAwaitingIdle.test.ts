import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
    ACTIVITY_ABEE_AWAITING_IDLE_MS,
    ACTIVITY_ABEE_RUNNING_TIMEOUT_MESSAGE,
    ACTIVITY_ABEE_RUNNING_TIMEOUT_MS,
    armAbeeAwaitingIdleTimer,
    armAbeeRunningTimeout,
    canAutoDismissAbeeAwaiting,
    canTimeoutAbeeRunning,
    clearAbeeAwaitingIdleTimer,
    type AbeeAwaitingIdlePending,
} from './activityAbeeAwaitingIdle';

describe('activityAbeeAwaitingIdle', () => {
    beforeEach(() => {
        vi.useFakeTimers();
    });

    afterEach(() => {
        vi.useRealTimers();
    });

    it('uses a five minute idle window from awaiting_user', () => {
        expect(ACTIVITY_ABEE_AWAITING_IDLE_MS).toBe(5 * 60 * 1000);
    });

    it('uses a five minute hard timeout while streaming (running)', () => {
        expect(ACTIVITY_ABEE_RUNNING_TIMEOUT_MS).toBe(5 * 60 * 1000);
        expect(ACTIVITY_ABEE_RUNNING_TIMEOUT_MESSAGE).toBe('Abee 5分钟没响应，请重试');
    });

    it('only auto-dismisses while pending is awaiting_user for the same reply', () => {
        expect(canAutoDismissAbeeAwaiting({ replyId: 'r1', phase: 'awaiting_user' }, 'r1')).toBe(true);
        expect(canAutoDismissAbeeAwaiting({ replyId: 'r1', phase: 'running' }, 'r1')).toBe(false);
        expect(canAutoDismissAbeeAwaiting({ replyId: 'r1', phase: 'awaiting_user' }, 'r2')).toBe(false);
        expect(canAutoDismissAbeeAwaiting(null, 'r1')).toBe(false);
    });

    it('only times out running phase for the same reply', () => {
        expect(canTimeoutAbeeRunning({ replyId: 'r1', phase: 'running' }, 'r1')).toBe(true);
        expect(canTimeoutAbeeRunning({ replyId: 'r1', phase: 'awaiting_user' }, 'r1')).toBe(false);
        expect(canTimeoutAbeeRunning({ replyId: 'r1', phase: 'persisting' }, 'r1')).toBe(false);
        expect(canTimeoutAbeeRunning({ replyId: 'r1', phase: 'running' }, 'r2')).toBe(false);
        expect(canTimeoutAbeeRunning(null, 'r1')).toBe(false);
    });

    it('arms idle timer once and fires after the configured delay', () => {
        const onIdle = vi.fn();
        const pending: AbeeAwaitingIdlePending = { replyId: 'r1', phase: 'awaiting_user' };

        armAbeeAwaitingIdleTimer(pending, onIdle, 1000);
        expect(onIdle).not.toHaveBeenCalled();

        vi.advanceTimersByTime(999);
        expect(onIdle).not.toHaveBeenCalled();

        vi.advanceTimersByTime(1);
        expect(onIdle).toHaveBeenCalledTimes(1);
    });

    it('arms running timeout and fires after the configured delay', () => {
        const onTimeout = vi.fn();
        const pending: AbeeAwaitingIdlePending = { replyId: 'r1', phase: 'running' };

        armAbeeRunningTimeout(pending, onTimeout, 1000);
        vi.advanceTimersByTime(999);
        expect(onTimeout).not.toHaveBeenCalled();
        vi.advanceTimersByTime(1);
        expect(onTimeout).toHaveBeenCalledTimes(1);
    });

    it('re-arming clears the previous idle timer', () => {
        const first = vi.fn();
        const second = vi.fn();
        const pending: AbeeAwaitingIdlePending = { replyId: 'r1', phase: 'awaiting_user' };

        armAbeeAwaitingIdleTimer(pending, first, 1000);
        armAbeeAwaitingIdleTimer(pending, second, 1000);

        vi.advanceTimersByTime(1000);
        expect(first).not.toHaveBeenCalled();
        expect(second).toHaveBeenCalledTimes(1);
    });

    it('clearAbeeAwaitingIdleTimer cancels a pending timeout', () => {
        const onIdle = vi.fn();
        const pending: AbeeAwaitingIdlePending = { replyId: 'r1', phase: 'awaiting_user' };

        armAbeeAwaitingIdleTimer(pending, onIdle, 1000);
        clearAbeeAwaitingIdleTimer(pending);

        vi.advanceTimersByTime(1000);
        expect(onIdle).not.toHaveBeenCalled();
        expect(pending.idleTimeoutId).toBeUndefined();
    });
});
