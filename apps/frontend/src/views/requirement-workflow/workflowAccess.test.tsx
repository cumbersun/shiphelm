import { act, cleanup, renderHook } from '@testing-library/react';
import { QueryClient, QueryClientProvider, focusManager, onlineManager } from '@tanstack/react-query';
import { afterEach, expect, it, vi } from 'vitest';
import { request } from '@/utils/request';
import { showNotification } from '@gate/gate-ui';
import { useWorkflowEntry } from './useWorkflowEntry';
import { useTaskWorkflow, type TaskWorkflow } from './runtimeApi';
import { workflowAccessReason, WORKFLOW_ACCESS_DENIED } from './workflowAccess';
vi.mock('@/utils/request', () => ({ request: { get: vi.fn() } }));
vi.mock('@gate/gate-ui', () => ({ showNotification: vi.fn() }));
const clients: QueryClient[] = [];
function setup() {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: Infinity } } });
    clients.push(client);
    return { client, wrapper: ({ children }: { children: React.ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider> };
}
const denied: TaskWorkflow = { workItemId: 'task', publication: null, instance: null, access: { hasWorkflow: true, allowed: false, reason: WORKFLOW_ACCESS_DENIED } };
const ordinary: TaskWorkflow = { ...denied, access: { hasWorkflow: false, allowed: true, reason: '' } };
afterEach(() => { cleanup(); clients.splice(0).forEach(c => c.clear()); vi.clearAllMocks(); vi.useRealTimers(); });
it.each([['non-assignee', denied, false], ['ordinary task', ordinary, true], ['assignee', { ...ordinary, access: { hasWorkflow: true, allowed: true, reason: '' } }, true]] as const)('checks %s before navigating from requirement', async (_, data, allowed) => {
    vi.mocked(request.get).mockResolvedValue({ data });
    const { wrapper } = setup(); const { result } = renderHook(() => useWorkflowEntry(), { wrapper }); const open = vi.fn();
    await act(async () => { await result.current('task', open); });
    expect(open).toHaveBeenCalledTimes(allowed ? 1 : 0);
    expect(showNotification).toHaveBeenCalledTimes(allowed ? 0 : 1);
    expect(request.get).toHaveBeenCalledWith('/api/work-items/task/workflow', { skipErrorToast: true, signal: expect.any(AbortSignal) });
});
it('blocks failed checks, allows retry, and bypasses system review tasks', async () => {
    vi.mocked(request.get).mockRejectedValueOnce(new Error('网络异常')).mockResolvedValueOnce({ data: ordinary });
    const { wrapper } = setup(); const { result } = renderHook(() => useWorkflowEntry(), { wrapper }); const open = vi.fn();
    await act(async () => { await result.current('task', open); }); expect(open).not.toHaveBeenCalled();
    await act(async () => { await result.current('task', open); }); expect(open).toHaveBeenCalledTimes(1);
    await act(async () => { await result.current('review', open, true); }); expect(request.get).toHaveBeenCalledTimes(2); expect(open).toHaveBeenCalledTimes(2);
});
it('deduplicates repeated entry clicks while the check is pending', async () => {
    let resolve!: (value: { data: TaskWorkflow }) => void;
    vi.mocked(request.get).mockReturnValue(new Promise(r => { resolve = r; }));
    const { wrapper } = setup(); const { result } = renderHook(() => useWorkflowEntry(), { wrapper }); const open = vi.fn(); let first!: Promise<void>;
    act(() => { first = result.current('task', open); void result.current('task', open); });
    expect(open).not.toHaveBeenCalled(); expect(request.get).toHaveBeenCalledTimes(1);
    await act(async () => { resolve({ data: ordinary }); await first; }); expect(open).toHaveBeenCalledTimes(1);
});
it.each(['metadata', '403'])('stops polling, focus and reconnect refetch after %s denial', async kind => {
    vi.useFakeTimers();
    if (kind === '403') vi.mocked(request.get).mockRejectedValue(Object.assign(new Error(WORKFLOW_ACCESS_DENIED), { httpStatus: 403 }));
    else vi.mocked(request.get).mockResolvedValue({ data: denied });
    const { wrapper } = setup(); renderHook(() => useTaskWorkflow('task'), { wrapper });
    await act(async () => { await vi.advanceTimersByTimeAsync(20); });
    await act(async () => { focusManager.setFocused(false); focusManager.setFocused(true); onlineManager.setOnline(false); onlineManager.setOnline(true); await vi.advanceTimersByTimeAsync(15000); });
    expect(request.get).toHaveBeenCalledTimes(1); expect(showNotification).not.toHaveBeenCalled();
});
it('stops polling on ownership changes and leaves ordinary task checks usable', async () => {
    vi.useFakeTimers(); const { wrapper, client } = setup();
    const linked = { ...ordinary, access: { hasWorkflow: true, allowed: true, reason: '' } };
    client.setQueryData(['task-workflow', 'task'], linked); vi.mocked(request.get).mockResolvedValue({ data: linked });
    const view = renderHook(({ assigneeId }) => ({ ...useTaskWorkflow('task', { userId: 'owner', assigneeId }) }), { wrapper, initialProps: { assigneeId: 'owner' } });
    await act(async () => { await vi.advanceTimersByTimeAsync(20); });
    vi.mocked(request.get).mockResolvedValue({ data: denied });
    view.rerender({ assigneeId: 'other' });
    await act(async () => { await vi.advanceTimersByTimeAsync(20); });
    expect(view.result.current.data?.access?.allowed).toBe(false);
    const count = vi.mocked(request.get).mock.calls.length;
    await act(async () => { await vi.advanceTimersByTimeAsync(15000); }); expect(request.get).toHaveBeenCalledTimes(count);
    vi.mocked(request.get).mockResolvedValue({ data: ordinary });
    act(() => { client.setQueryData(['task-workflow', 'task'], ordinary); });
    await act(async () => { await vi.advanceTimersByTimeAsync(5020); }); expect(vi.mocked(request.get).mock.calls.length).toBeGreaterThan(count);
});

it('rechecks a cached denial once when the task is assigned to the current user', async () => {
    vi.useFakeTimers(); const { wrapper, client } = setup();
    client.setQueryData(['task-workflow', 'task'], denied);
    vi.mocked(request.get).mockResolvedValue({ data: { ...ordinary, access: { hasWorkflow: true, allowed: true, reason: '' } } });
    const view = renderHook(({ assigneeId }) => ({ ...useTaskWorkflow('task', { userId: 'owner', assigneeId }) }), { wrapper, initialProps: { assigneeId: 'other' } });
    await act(async () => { await vi.advanceTimersByTimeAsync(20); });
    expect(request.get).not.toHaveBeenCalled();
    view.rerender({ assigneeId: 'owner' });
    await act(async () => { await vi.advanceTimersByTimeAsync(20); });
    expect(request.get).toHaveBeenCalledTimes(1);
    expect(view.result.current.data?.access?.allowed).toBe(true);
});

function deferred<T>() {
    let resolve!: (value: T) => void;
    let reject!: (error: Error) => void;
    const promise = new Promise<T>((res, rej) => { resolve = res; reject = rej; });
    return { promise, resolve, reject };
}
it.each(['unmount', 'close', 'switch', 'route'])('ignores late success after %s, including cache and navigation', async kind => {
    const pending = deferred<{ data: TaskWorkflow }>();
    vi.mocked(request.get).mockReturnValue(pending.promise);
    const { wrapper, client } = setup();
    const view = renderHook(({ scope, active }) => useWorkflowEntry(scope, active), { wrapper, initialProps: { scope: 'req-a:route-a', active: true } });
    const open = vi.fn(); let send!: Promise<void>;
    act(() => { send = view.result.current('task', open); });
    const signal = vi.mocked(request.get).mock.calls[0][1]?.signal;
    if (kind === 'unmount') view.unmount();
    else view.rerender({ scope: kind === 'switch' ? 'req-b:route-a' : kind === 'route' ? 'req-a:route-b' : 'req-a:route-a', active: kind !== 'close' });
    expect(signal?.aborted).toBe(true);
    await act(async () => { pending.resolve({ data: ordinary }); await send; });
    expect(open).not.toHaveBeenCalled(); expect(showNotification).not.toHaveBeenCalled();
    expect(client.getQueryData(['task-workflow', 'task'])).toBeUndefined();
});
it('ignores a late error and keeps the new requirement request deduplicated', async () => {
    const first = deferred<{ data: TaskWorkflow }>(); const second = deferred<{ data: TaskWorkflow }>();
    vi.mocked(request.get).mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise);
    const { wrapper } = setup();
    const view = renderHook(({ scope }) => useWorkflowEntry(scope), { wrapper, initialProps: { scope: 'req-a' } });
    const openA = vi.fn(); const openB = vi.fn(); let sendA!: Promise<void>; let sendB!: Promise<void>;
    act(() => { sendA = view.result.current('task-a', openA); });
    view.rerender({ scope: 'req-b' });
    act(() => { sendB = view.result.current('task-b', openB); });
    await act(async () => { first.reject(new Error('旧请求失败')); await sendA; });
    await act(async () => { await view.result.current('task-b', openB); });
    expect(request.get).toHaveBeenCalledTimes(2); expect(showNotification).not.toHaveBeenCalled();
    await act(async () => { second.resolve({ data: ordinary }); await sendB; });
    expect(openA).not.toHaveBeenCalled(); expect(openB).toHaveBeenCalledTimes(1);
});
it('blocks closed-but-mounted entry and permits opening again', async () => {
    vi.mocked(request.get).mockResolvedValue({ data: ordinary });
    const { wrapper } = setup();
    const view = renderHook(({ active }) => useWorkflowEntry('req', active), { wrapper, initialProps: { active: false } });
    const open = vi.fn();
    await act(async () => { await view.result.current('task', open); await view.result.current('review', open, true); });
    expect(request.get).not.toHaveBeenCalled(); expect(open).not.toHaveBeenCalled();
    view.rerender({ active: true });
    await act(async () => { await view.result.current('task', open); });
    expect(open).toHaveBeenCalledTimes(1);
});
it('trusts authoritative access over stale assignee props, keeping legacy and 403 guards', () => {
    const allowed = { ...ordinary, access: { hasWorkflow: true, allowed: true, reason: '' } };
    expect(workflowAccessReason(allowed, undefined, 'old-owner', 'owner')).toBeUndefined();
    expect(workflowAccessReason(denied, undefined, 'owner', 'owner')).toBe(WORKFLOW_ACCESS_DENIED);
    expect(workflowAccessReason(ordinary, undefined, 'other', 'owner')).toBeUndefined();
    expect(workflowAccessReason({ ...allowed, access: undefined, publication: {} as TaskWorkflow['publication'] }, undefined, 'other', 'owner')).toBe(WORKFLOW_ACCESS_DENIED);
    expect(workflowAccessReason(allowed, { httpStatus: 403 }, 'owner', 'owner')).toBe(WORKFLOW_ACCESS_DENIED);
});
it('keeps polling when the server allows access but requirement props still contain the old owner', async () => {
    vi.useFakeTimers(); const { wrapper, client } = setup();
    const allowed = { ...ordinary, access: { hasWorkflow: true, allowed: true, reason: '' } };
    client.setQueryData(['task-workflow', 'task'], allowed);
    vi.mocked(request.get).mockResolvedValue({ data: allowed });
    const view = renderHook(() => useTaskWorkflow('task', { userId: 'owner', assigneeId: 'old-owner' }), { wrapper });
    await act(async () => { await vi.advanceTimersByTimeAsync(5020); });
    expect(vi.mocked(request.get).mock.calls.length).toBeGreaterThanOrEqual(2);
    expect(workflowAccessReason(view.result.current.data, view.result.current.error, 'old-owner', 'owner')).toBeUndefined();
});
