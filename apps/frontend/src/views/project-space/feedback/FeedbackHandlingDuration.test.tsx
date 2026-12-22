import { act, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { FeedbackDetail } from '@/api/feedbackApi';
import { FeedbackHandlingDuration, formatFeedbackHandlingDuration } from './FeedbackHandlingDuration';

describe('feedback handling duration', () => {
    afterEach(() => vi.useRealTimers());
    it.each([[0, '0 秒'], [59999, '59 秒'], [60000, '1 分钟'], [3599999, '59 分钟'], [3600000, '1 小时'], [86399999, '23 小时'], [86400000, '1 天'], [-1, '0 秒']])('floors %i milliseconds at the required boundary', (ms, label) => {
        expect(formatFeedbackHandlingDuration(Number(ms))).toBe(`已进行 ${label}`);
    });
    it('continues during suspension, freezes when stopped and resumes from the server duration', () => {
        vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval', 'performance'] });
        const onRefresh = vi.fn();
        const detail = { handlingDurationMs: 59000, handlingMeasuredAt: 'a', handlingRunning: true, isSuspended: true } as FeedbackDetail;
        const view = render(<FeedbackHandlingDuration detail={detail} onRefresh={onRefresh} />);
        act(() => vi.advanceTimersByTime(1000));
        expect(screen.getByLabelText('工单处理时长').textContent).toBe('已进行 1 分钟');
        view.rerender(<FeedbackHandlingDuration detail={{ ...detail, handlingDurationMs: 60000, handlingRunning: false, isTerminated: true }} onRefresh={onRefresh} />);
        act(() => vi.advanceTimersByTime(5 * 3600000));
        expect(screen.getByLabelText('工单处理时长').textContent).toBe('已进行 1 分钟');
        view.rerender(<FeedbackHandlingDuration detail={{ ...detail, handlingDurationMs: 60000, handlingMeasuredAt: 'b' }} onRefresh={onRefresh} />);
        act(() => vi.advanceTimersByTime(60000));
        expect(screen.getByLabelText('工单处理时长').textContent).toBe('已进行 2 分钟');
        fireEvent(document, new Event('visibilitychange'));
        expect(onRefresh).toHaveBeenCalledOnce();
    });
    it('does not depend on changes to the browser wall clock', () => {
        vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval', 'performance', 'Date'] });
        render(<FeedbackHandlingDuration detail={{ handlingDurationMs: 1000, handlingRunning: true } as FeedbackDetail} onRefresh={vi.fn()} />);
        vi.setSystemTime(new Date('2040-01-01'));
        act(() => vi.advanceTimersByTime(1000));
        expect(screen.getByLabelText('工单处理时长').textContent).toBe('已进行 2 秒');
    });
});
