import { beforeEach, expect, it, vi } from 'vitest';
const mocks = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn() }));
vi.mock('@/utils/request', () => ({ request: mocks, getApiErrorCode: () => undefined }));
import { fetchQueryViewsWithPins, searchQueryPlatform } from './queryPlatformApi';
beforeEach(() => vi.clearAllMocks());
it('keeps all pages and first-page pins, skipping redundant pins only on later pages', async () => {
    const first = Array.from({ length: 100 }, (_, i) => ({ id: String(i) }));
    mocks.get.mockResolvedValueOnce({ data: { list: first, total: 101, pinnedViews: [{ id: 'pin' }] } });
    mocks.get.mockResolvedValueOnce({ data: { list: [{ id: 'last' }], total: 101, pinnedViews: [] } });
    const result = await fetchQueryViewsWithPins({ spaceId: 's' });
    expect(result.list.map(view => view.id)).toEqual([...first.map(view => view.id), 'last']);
    expect(result.pinnedViews).toEqual([{ id: 'pin' }]);
    expect(mocks.get.mock.calls[0][1].params).toEqual({ spaceId: 's', page: 1, pageSize: 100 });
    expect(mocks.get.mock.calls[1][1].params).toEqual({ spaceId: 's', page: 2, pageSize: 100, omitPinned: true });
});
it('does not return a partial list when a later page fails', async () => {
    mocks.get.mockResolvedValueOnce({ data: { list: Array.from({ length: 100 }, (_, i) => ({ id: String(i) })), total: 101 } });
    mocks.get.mockRejectedValueOnce(new Error('network'));
    await expect(fetchQueryViewsWithPins({ spaceId: 's' })).rejects.toThrow('network');
});
it('forwards cancellation and preserves cancellation errors', async () => {
    const controller = new AbortController();
    const cancelled = new Error('cancelled');
    mocks.post.mockRejectedValueOnce(cancelled);
    await expect(searchQueryPlatform({ entity: 'requirement', filter: { logic: 'AND', children: [] } }, controller.signal)).rejects.toBe(cancelled);
    expect(mocks.post.mock.calls[0][2].signal).toBe(controller.signal);
});
