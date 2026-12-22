import { act, renderHook, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { PropsWithChildren } from 'react';
import { expect, test, vi } from 'vitest';
import { useScheduleDataQuery } from '@/api/scheduleCalendarApi';

const post = vi.hoisted(() => vi.fn());
vi.mock('@/utils/request', () => ({ request: { post } }));

test('does not display the previous calendar while changed completed filters load or fail', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    let rejectNext!: (reason: Error) => void;
    post.mockReset();
    post.mockResolvedValueOnce({ data: { items: [{ people: [{ userId: 'person', username: '旧条件人员' }] }] } });
    post.mockImplementationOnce(() => new Promise((_, reject) => { rejectNext = reject; }));
    const wrapper = ({ children }: PropsWithChildren) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
    const { result, rerender, unmount } = renderHook(({ includeCompleted }) => useScheduleDataQuery({
        spaceId: 'space', startDate: '2026-01-01', endDate: '2026-12-31', includeCompleted,
    }), { initialProps: { includeCompleted: false }, wrapper });
    await waitFor(() => expect(result.current.isSuccess).toBe(true));
    expect(result.current.data?.people).toHaveLength(1);
    rerender({ includeCompleted: true });
    await waitFor(() => expect(post).toHaveBeenCalledTimes(2));
    expect(result.current.isLoading).toBe(true);
    expect(result.current.data).toBeUndefined();
    await act(async () => rejectNext(new Error('network unavailable')));
    await waitFor(() => expect(result.current.isError).toBe(true));
    expect(result.current.data).toBeUndefined();
    unmount();
    client.clear();
});
