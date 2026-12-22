import { act, cleanup, renderHook } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { useTaskProgressFeedbackMutation } from '@/api/activityApi';

const put = vi.hoisted(() => vi.fn());
vi.mock('@/utils/request', () => ({ request: { put } }));

afterEach(() => {
    cleanup();
    put.mockReset();
});

function setup() {
    const client = new QueryClient({ defaultOptions: { mutations: { retry: false } } });
    const invalidate = vi.spyOn(client, 'invalidateQueries');
    const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
    return { ...renderHook(() => useTaskProgressFeedbackMutation(), { wrapper }), invalidate };
}

describe('task progress feedback API integration', () => {
    it('uses the existing feedback endpoint and invalidates only the Bug timeline', async () => {
        put.mockResolvedValue({});
        const { result, invalidate } = setup();
        await act(async () => { await result.current.mutateAsync({ commentId: 'bug-comment', objectType: 'bug', objectId: 'bug-1', value: 'AGREE' }); });
        expect(put).toHaveBeenCalledExactlyOnceWith('/api/task-progress/comments/bug-comment/feedback', { value: 'AGREE' });
        expect(invalidate).toHaveBeenCalledExactlyOnceWith({ queryKey: ['activity-timeline', 'bug', 'bug-1'] });
    });
    it.each(['AGREE', 'DISAGREE', null] as const)('sends %s through the existing PUT endpoint', async (value) => {
        put.mockResolvedValue({});
        const { result, invalidate } = setup();
        await act(async () => {
            await result.current.mutateAsync({ commentId: 'comment/1', objectType: 'task', objectId: 'task-1', value });
        });
        expect(put).toHaveBeenCalledExactlyOnceWith('/api/task-progress/comments/comment%2F1/feedback', { value });
        expect(invalidate).toHaveBeenCalledExactlyOnceWith({ queryKey: ['activity-timeline', 'task', 'task-1'] });
    });

    it('propagates a rejected response to the control for rollback', async () => {
        const error = new Error('当前执行人已变更');
        put.mockRejectedValue(error);
        const { result, invalidate } = setup();
        await act(async () => {
            await expect(result.current.mutateAsync({ commentId: 'comment-1', objectType: 'task', objectId: 'task-1', value: 'AGREE' })).rejects.toBe(error);
        });
        expect(invalidate).not.toHaveBeenCalled();
    });
});
