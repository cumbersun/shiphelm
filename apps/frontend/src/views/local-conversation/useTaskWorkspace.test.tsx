import { act, cleanup, renderHook, waitFor } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import { LocalGatewayError, localGet, type Conversation, type Workspace } from './api';
import { taskWorkspaceMemoryKey, useTaskWorkspace } from './useTaskWorkspace';

vi.mock('./api', async (original) => ({ ...await original<typeof import('./api')>(), localGet: vi.fn() }));
const resolve = vi.mocked(localGet);
const a: Workspace = { workspace_ref: 'wsref_a', display_name: '工程 A', path: '/projects/a' };
const b: Workspace = { workspace_ref: 'wsref_b', display_name: '工程 B', path: '/projects/b' };
const row = { id: 'old', workspace_ref: null } as Conversation;
afterEach(() => { cleanup(); localStorage.clear(); vi.resetAllMocks(); vi.restoreAllMocks(); });
function resolveDirectories() {
    resolve.mockImplementation(async (url) => url.includes('workspace_ref=wsref_b') ? b : a);
}

test('confirmed directory survives remount, with separate account/task/device preferences', async () => {
    resolveDirectories();
    const first = renderHook(() => useTaskWorkspace('user-task', 'device-a', '', undefined, 0));
    await waitFor(() => expect(first.result.current.workspace).toEqual(a));
    expect(localStorage.length).toBe(0);
    act(() => first.result.current.accept(b));
    await waitFor(() => expect(first.result.current.workspace).toEqual(b));
    first.unmount();
    const next = renderHook(({ scope, device }) => useTaskWorkspace(scope, device, '', undefined, 0), { initialProps: { scope: 'user-task', device: 'device-a' } });
    await waitFor(() => expect(next.result.current.workspace).toEqual(b));
    for (const scope of ['another-user-task', 'user-another-task']) {
        next.rerender({ scope, device: 'device-a' });
        await waitFor(() => expect(next.result.current.workspace).toEqual(a));
    }
    next.rerender({ scope: 'user-task', device: 'device-b' });
    await waitFor(() => expect(next.result.current.workspace).toEqual(a));
    next.rerender({ scope: 'user-task', device: 'device-a' });
    await waitFor(() => expect(next.result.current.workspace).toEqual(b));
    expect(JSON.parse(localStorage.getItem(taskWorkspaceMemoryKey('user-task', 'device-a')!)!)).toBe(b.workspace_ref);
});

test('browsing history does not replace preference; new draft freezes its actual resolved directory', async () => {
    localStorage.setItem(taskWorkspaceMemoryKey('task', 'device')!, JSON.stringify(b.workspace_ref));
    resolveDirectories();
    const view = renderHook(({ selected }) => useTaskWorkspace('task', 'device', selected, selected ? row : undefined, 0), { initialProps: { selected: 'old' } });
    await waitFor(() => expect(view.result.current.workspace).toEqual(a));
    expect(JSON.parse(localStorage.getItem(taskWorkspaceMemoryKey('task', 'device')!)!)).toBe(b.workspace_ref);
    act(() => view.result.current.inherit());
    view.rerender({ selected: '' });
    await waitFor(() => expect(view.result.current.workspace).toEqual(a));
    expect(view.result.current.pendingRef).toBe(a.workspace_ref);
    expect(resolve).toHaveBeenLastCalledWith(expect.stringContaining('conversation_id=&workspace_ref=wsref_a'));
    // Repeated new drafts retain the same reference without touching the saved task preference.
    act(() => view.result.current.inherit());
    await waitFor(() => expect(view.result.current.workspace).toEqual(a));
    expect(JSON.parse(localStorage.getItem(taskWorkspaceMemoryKey('task', 'device')!)!)).toBe(b.workspace_ref);
});

test('new draft can inherit an unresolved implicit directory through the source conversation', async () => {
    let finish!: (value: Workspace) => void;
    resolve.mockImplementationOnce(() => new Promise((done) => { finish = done; }));
    const view = renderHook(({ selected }) => useTaskWorkspace('task', 'device', selected, selected ? row : undefined, 0), { initialProps: { selected: 'old' } });
    resolveDirectories();
    act(() => view.result.current.inherit());
    view.rerender({ selected: '' });
    await waitFor(() => expect(view.result.current.workspace).toEqual(a));
    await act(async () => finish(b));
    expect(view.result.current.workspace).toEqual(a);
    expect(view.result.current.pendingRef).toBe(a.workspace_ref);
});

test('manual confirmation supersedes an in-flight remembered-directory restore', async () => {
    localStorage.setItem(taskWorkspaceMemoryKey('task', 'device')!, JSON.stringify(a.workspace_ref));
    let finish!: (value: Workspace) => void;
    resolve.mockImplementationOnce(() => new Promise((done) => { finish = done; }));
    const view = renderHook(() => useTaskWorkspace('task', 'device', '', undefined, 0));
    let selection!: ReturnType<typeof view.result.current.beginSelection>;
    act(() => { selection = view.result.current.beginSelection(); });
    await act(async () => finish(a));
    expect(selection.isCurrent()).toBe(true);
    expect(view.result.current.workspace).toBeUndefined();
    resolveDirectories();
    act(() => { view.result.current.accept(b); selection.finish(); });
    await waitFor(() => expect(view.result.current.workspace).toEqual(b));
    expect(JSON.parse(localStorage.getItem(taskWorkspaceMemoryKey('task', 'device')!)!)).toBe(b.workspace_ref);
});

test('late selection or resolution from a previous device cannot affect the current device', async () => {
    let finish!: (value: Workspace) => void;
    resolve.mockImplementationOnce(() => new Promise((done) => { finish = done; }));
    const view = renderHook(({ device }) => useTaskWorkspace('task', device, '', undefined, 0), { initialProps: { device: 'old-device' } });
    const selection = view.result.current.beginSelection();
    resolveDirectories();
    view.rerender({ device: 'new-device' });
    await waitFor(() => expect(view.result.current.workspace).toEqual(a));
    await act(async () => finish(b));
    expect(selection.isCurrent()).toBe(false);
    expect(view.result.current.workspace).toEqual(a);
    expect(localStorage.length).toBe(0);
});

test.each(['unavailable', 'offline'])('remembered directory is retained while %s and never silently falls back', async (error) => {
    const key = taskWorkspaceMemoryKey('task', 'device')!;
    localStorage.setItem(key, JSON.stringify(b.workspace_ref));
    resolve.mockRejectedValue(error === 'unavailable' ? new LocalGatewayError(404, 'workspace_unavailable') : new TypeError('Failed to fetch'));
    const view = renderHook(({ refresh }) => useTaskWorkspace('task', 'device', '', undefined, refresh), { initialProps: { refresh: 0 } });
    await waitFor(() => expect(view.result.current.checked).toBe(true));
    expect(view.result.current.ready).toBe(false);
    expect(view.result.current.unavailable).toBe(error === 'unavailable');
    expect(view.result.current.pendingRef).toBe(b.workspace_ref);
    expect(JSON.parse(localStorage.getItem(key)!)).toBe(b.workspace_ref);
    expect(resolve.mock.calls.every(([url]) => url.includes('workspace_ref=wsref_b'))).toBe(true);
    resolveDirectories();
    view.rerender({ refresh: 1 });
    await waitFor(() => expect(view.result.current.workspace).toEqual(b));
});

test('default directory is explicit before sending but is not remembered merely by opening the page', async () => {
    resolveDirectories();
    const view = renderHook(() => useTaskWorkspace('task', 'device', '', undefined, 0));
    await waitFor(() => expect(view.result.current.ready).toBe(true));
    expect(view.result.current.pendingRef).toBe(a.workspace_ref);
    expect(localStorage.length).toBe(0);
    act(() => view.result.current.remember(a.workspace_ref));
    expect(JSON.parse(localStorage.getItem(taskWorkspaceMemoryKey('task', 'device')!)!)).toBe(a.workspace_ref);
});

test('storage failure does not discard the selected directory and is surfaced', async () => {
    resolveDirectories();
    const view = renderHook(() => useTaskWorkspace('task', 'device', '', undefined, 0));
    await waitFor(() => expect(view.result.current.ready).toBe(true));
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new Error('quota'); });
    act(() => view.result.current.accept(b));
    await waitFor(() => expect(view.result.current.workspace).toEqual(b));
    expect(view.result.current.saveFailed).toBe(true);
});
