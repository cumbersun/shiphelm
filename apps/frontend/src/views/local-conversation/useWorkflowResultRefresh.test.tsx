import { act, cleanup, renderHook } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import { useWorkflowResultRefresh } from './useWorkflowResultRefresh';

afterEach(() => { cleanup(); vi.useRealTimers(); });

test('refreshes at completion, follows delayed suggestions, and stops after bounded retries', async () => {
    vi.useFakeTimers();
    let projected = false;
    let visible = false;
    const refresh = vi.fn(async () => { visible = projected; });
    const { rerender } = renderHook(({ status }) => useWorkflowResultRefresh('step:1:c', [{ id: 'r', status }], refresh), { initialProps: { status: 'running' } });
    expect(refresh).not.toHaveBeenCalled();
    await act(async () => { rerender({ status: 'completed' }); });
    expect(refresh).toHaveBeenCalledTimes(1);
    expect(visible).toBe(false);
    projected = true;
    await act(async () => { await vi.advanceTimersByTimeAsync(500); });
    expect(visible).toBe(true);
    await act(async () => { await vi.advanceTimersByTimeAsync(10000); });
    expect(refresh).toHaveBeenCalledTimes(4);
    rerender({ status: 'completed' });
    await act(async () => { await vi.advanceTimersByTimeAsync(10000); });
    expect(refresh).toHaveBeenCalledTimes(4);
});

test('unmount cancels follow-up even when the immediate request is still pending', async () => {
    vi.useFakeTimers();
    let resolve!: () => void;
    const refresh = vi.fn(() => new Promise<void>((done) => { resolve = done; }));
    const { unmount } = renderHook(() => useWorkflowResultRefresh('step:1:c', [{ id: 'r', status: 'completed' }], refresh));
    unmount();
    await act(async () => { resolve(); await vi.advanceTimersByTimeAsync(10000); });
    expect(refresh).toHaveBeenCalledTimes(1);
});

test('step changes cancel old retries; callback identity changes do not restart tracking', async () => {
    vi.useFakeTimers();
    const refresh = vi.fn(async () => {});
    const next = vi.fn(async () => {});
    const { rerender } = renderHook(({ scope, callback }) => useWorkflowResultRefresh(scope, [{ id: 'r', status: 'completed' }], callback), { initialProps: { scope: 'step:1:c', callback: refresh } });
    await act(async () => {});
    rerender({ scope: 'step:1:c', callback: next });
    expect(next).not.toHaveBeenCalled();
    await act(async () => { rerender({ scope: '', callback: next }); });
    await act(async () => { await vi.advanceTimersByTimeAsync(10000); });
    expect(next).not.toHaveBeenCalled();
});

test('failed refresh retries without breaking the conversation', async () => {
    vi.useFakeTimers();
    const refresh = vi.fn().mockRejectedValueOnce(new Error('network')).mockResolvedValue(undefined);
    renderHook(() => useWorkflowResultRefresh('step:1:c', [{ id: 'r', status: 'completed' }], refresh));
    await act(async () => { await vi.advanceTimersByTimeAsync(10000); });
    expect(refresh).toHaveBeenCalledTimes(4);
});
