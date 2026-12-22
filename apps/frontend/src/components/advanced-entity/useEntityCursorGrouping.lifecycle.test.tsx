import { act, renderHook, waitFor } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { useEntityCursorGrouping, type EntityCursorPage } from './useEntityCursorGrouping';

type Row = { id: string };
const groups = { groups: Array.from({ length: 8 }, (_, i) => ({ key: 'status', value: String(i), count: 1 })) };
const page = (id: string): EntityCursorPage<Row> => ({ rows: [{ id }], total: 1, pageSize: 50, hasMore: false });
function deferred<T>() {
    let resolve!: (value: T) => void;
    let reject!: (error: Error) => void;
    const promise = new Promise<T>((yes, no) => { resolve = yes; reject = no; });
    return { promise, resolve, reject };
}
function setup() {
    const requests: Array<ReturnType<typeof deferred<EntityCursorPage<Row>>> & { signal?: AbortSignal; value: unknown }> = [];
    const loadRows = vi.fn((_path: Array<{ key: string; value: unknown }>, _cursor?: string, signal?: AbortSignal) => {
        const request = { ...deferred<EntityCursorPage<Row>>(), signal, value: _path[0]?.value };
        signal?.addEventListener('abort', () => request.reject(new Error('cancelled')), { once: true });
        requests.push(request);
        return request.promise;
    });
    const loadGroups = vi.fn(async () => groups);
    const hook = renderHook(({ key }) => useEntityCursorGrouping<Row>({
        enabled: true, groupBy: ['status'], fields: [], resetKey: key,
        getRowId: row => row.id, loadGroups, loadRows,
    }), { initialProps: { key: 'initial' } });
    return { ...hook, requests, loadRows, loadGroups };
}

it('loads at most three groups concurrently, shows completed rows immediately, and drains the queue', async () => {
    const { result, requests, loadRows } = setup();
    await waitFor(() => expect(loadRows).toHaveBeenCalledTimes(3));
    expect(result.current.groupedRows.filter(row => row.kind === 'group' && row.expanded)).toHaveLength(5);
    await act(async () => { requests[0].resolve(page('first')); });
    await waitFor(() => expect(loadRows).toHaveBeenCalledTimes(4));
    expect(result.current.groupedRows.some(row => row.kind === 'entity' && row.row.id === 'first')).toBe(true);
    await act(async () => { requests[1].resolve(page('second')); requests[2].resolve(page('third')); });
    await waitFor(() => expect(loadRows).toHaveBeenCalledTimes(5));
    await act(async () => { requests[3].resolve(page('fourth')); requests[4].resolve(page('fifth')); });
    await waitFor(() => expect(result.current.groupedRows.filter(row => row.kind === 'entity')).toHaveLength(5));
    expect(result.current.groupedRows.filter(row => row.kind === 'status')).toHaveLength(0);
});

it('cancels old requests on search changes and never starts old queued work', async () => {
    const { result, requests, loadRows, rerender } = setup();
    await waitFor(() => expect(loadRows).toHaveBeenCalledTimes(3));
    rerender({ key: 'new search' });
    await waitFor(() => expect(requests.slice(0, 3).every(request => request.signal?.aborted)).toBe(true));
    await waitFor(() => expect(loadRows).toHaveBeenCalledTimes(6));
    await act(async () => { requests.slice(3, 6).forEach((request, i) => request.resolve(page(`new-${i}`))); });
    await waitFor(() => expect(loadRows).toHaveBeenCalledTimes(8));
    await act(async () => { requests.slice(6).forEach((request, i) => request.resolve(page(`new-${i + 3}`))); });
    await waitFor(() => expect(result.current.groupedRows.filter(row => row.kind === 'entity')).toHaveLength(5));
    expect(result.current.groupedRows.filter(row => row.kind === 'status')).toHaveLength(0);
});

it('skips collapsed queued groups and loads them when reopened', async () => {
    const { result, requests, loadRows } = setup();
    await waitFor(() => expect(loadRows).toHaveBeenCalledTimes(3));
    const queued = result.current.groupTree[3];
    act(() => result.current.toggleGroup(queued));
    await act(async () => requests[0].resolve(page('first')));
    await waitFor(() => expect(loadRows).toHaveBeenCalledTimes(4));
    expect(requests[3].value).toBe('4');
    act(() => result.current.toggleGroup(queued));
    await act(async () => requests[1].resolve(page('second')));
    await waitFor(() => expect(loadRows).toHaveBeenCalledTimes(5));
    expect(requests[4].value).toBe('3');
    await act(async () => requests.slice(2).forEach((request, i) => request.resolve(page(`row-${i}`))));
    await waitFor(() => expect(result.current.groupedRows.filter(row => row.kind === 'entity')).toHaveLength(5));
});

it('keeps loaded rows while appending and deduplicates concurrent pagination', async () => {
    const { result, requests, loadRows } = setup();
    await waitFor(() => expect(loadRows).toHaveBeenCalledTimes(3));
    await act(async () => requests[0].resolve({ ...page('first'), hasMore: true, nextCursor: 'next' }));
    await waitFor(() => expect(loadRows).toHaveBeenCalledTimes(4));
    await act(async () => requests.slice(1).forEach((request, i) => request.resolve(page(`row-${i}`))));
    await waitFor(() => expect(loadRows).toHaveBeenCalledTimes(5));
    await act(async () => requests[4].resolve(page('last')));
    const leaf = result.current.groupTree[0];
    act(() => {
        void result.current.loadMore(leaf.id, leaf.path);
        void result.current.loadMore(leaf.id, leaf.path);
    });
    expect(loadRows).toHaveBeenCalledTimes(6);
    expect(loadRows.mock.calls[5][1]).toBe('next');
    expect(result.current.groupedRows.some(row => row.kind === 'entity' && row.row.id === 'first')).toBe(true);
    await act(async () => requests[5].resolve({ ...page('second'), rows: [{ id: 'first' }, { id: 'second' }] }));
    expect(result.current.groupedRows.filter(row => row.kind === 'entity' && row.leafId === leaf.id)).toHaveLength(2);
});

it('releases failed requests, supports retry, and cancels queued work on unmount', async () => {
    const { result, requests, loadRows, unmount } = setup();
    await waitFor(() => expect(loadRows).toHaveBeenCalledTimes(3));
    await act(async () => { requests[0].reject(new Error('查询失败')); });
    await waitFor(() => expect(loadRows).toHaveBeenCalledTimes(4));
    const failed = result.current.groupedRows.find(row => row.kind === 'status' && row.state.error);
    expect(failed?.kind).toBe('status');
    if (failed?.kind !== 'status') throw new Error('missing retry state');
    act(() => { void result.current.retryLeaf(failed.leafId, failed.path); });
    // Other requests still occupy all three slots, so retry remains queued.
    expect(loadRows).toHaveBeenCalledTimes(4);
    await act(async () => { requests[1].resolve(page('second')); requests[2].resolve(page('third')); });
    await waitFor(() => expect(loadRows).toHaveBeenCalledTimes(6));
    await act(async () => { requests[3].resolve(page('fourth')); requests[4].resolve(page('fifth')); requests[5].resolve(page('retried')); });
    await waitFor(() => expect(result.current.groupedRows.some(row => row.kind === 'entity' && row.row.id === 'retried')).toBe(true));
    act(() => { void result.current.refreshSilently(); });
    await waitFor(() => expect(loadRows).toHaveBeenCalledTimes(9));
    unmount();
    expect(requests.slice(6).every(request => request.signal?.aborted)).toBe(true);
    await act(async () => {});
    expect(loadRows).toHaveBeenCalledTimes(9);
});
