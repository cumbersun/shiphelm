import { act, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ReviewProcessingOverlay } from './ReviewProcessingOverlay';

describe('ReviewProcessingOverlay', () => {
    afterEach(() => {
        vi.useRealTimers();
    });

    it('shows and advances elapsed AI review time from the supplied start time', () => {
        vi.useFakeTimers();
        vi.setSystemTime(new Date('2026-09-03T10:02:35Z'));

        render(
            <ReviewProcessingOverlay
                message="AI信息审查中，预计3-5分钟，请稍后"
                startedAt="2026-09-03T10:00:00Z"
            />,
        );

        expect(screen.getByText('AI信息审查中，预计3-5分钟，请稍后')).toBeTruthy();
        expect(screen.getByText('已用时 02:35')).toBeTruthy();

        act(() => {
            vi.advanceTimersByTime(25_000);
        });
        expect(screen.getByText('已用时 03:00')).toBeTruthy();
    });
});
