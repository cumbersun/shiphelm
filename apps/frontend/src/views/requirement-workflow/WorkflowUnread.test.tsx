import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ThemeProvider } from '@gate/gate-ui';
import { useState } from 'react';
import { useWorkflowActivity } from './useWorkflowActivity';
import { WorkflowStepRow } from './WorkflowStepRow';
import { advanceResultReads } from './useWorkflowUnread';
import { createActivitySnapshotReader } from './workflowActivity';
import { get, conversationAPI } from '../local-conversation/api';
import type { HistoryPage, Run } from '../local-conversation/session';
vi.mock('../local-conversation/api', () => ({ get: vi.fn(), conversationAPI: { sync: vi.fn(), events: vi.fn().mockResolvedValue([]) } }));
const run = (id: string, status: string, finished_at?: string): Run => ({ id, status, finished_at, persisted_through_seq: 0, state_version: 1 });
const page = (...runs: Run[]): HistoryPage => ({ runs, messages: [], latest_cursor: 'cursor', older_cursor: '', has_more: false, queue_paused: false });
const rows = [{ id: 'chat', workflow_step_id: 'roles', status: 'active', title: '角色协同', provider: null, workspace_ref: null, last_model: null }];
function Harness() {
    const [selected, select] = useState('other');
    const activity = useWorkflowActivity(rows, 'u:t:i', true, Date.now(), selected);
    return <><button onClick={() => select('other')}>其他节点</button><WorkflowStepRow node={{ id: 'roles', name: '角色协同' }} status="READY" selected={selected === 'roles'} onSelect={() => select('roles')} activity={activity('roles')} /></>;
}
beforeEach(() => {
    localStorage.clear();
    vi.spyOn(navigator, 'onLine', 'get').mockReturnValue(true);
    vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener() {}, removeEventListener() {} }));
    vi.mocked(get).mockResolvedValue(page(run('r', 'running')));
    vi.mocked(conversationAPI.sync!).mockResolvedValue(page(run('r', 'completed', '2026-10-24T10:00:00Z')));
});
afterEach(() => { cleanup(); vi.restoreAllMocks(); vi.unstubAllGlobals(); vi.clearAllMocks(); });

test('completion while away shows dot, hover preserves it, opening clears it, refresh stays read', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 } } });
    const ui = () => <ThemeProvider><QueryClientProvider client={client}><Harness /></QueryClientProvider></ThemeProvider>;
    let view = render(ui());
    await waitFor(() => expect(screen.getByRole('img', { name: /执行中/ })).toBeTruthy());
    await client.invalidateQueries({ queryKey: ['workflow-conversation-activity'] });
    const dot = await screen.findByRole('img', { name: '有新结果' });
    expect(dot.className).toBe('wf-step-unread');
    fireEvent.mouseEnter(screen.getByRole('button', { name: /角色协同/ }).parentElement!);
    expect((await screen.findByRole('tooltip')).textContent).toContain('有新结果');
    view.unmount(); client.clear();
    vi.mocked(get).mockResolvedValue(page(run('r', 'completed', '2026-10-24T10:00:00Z')));
    view = render(ui());
    expect(await screen.findByRole('img', { name: '有新结果' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: /角色协同/ }));
    expect(screen.queryByRole('img', { name: '有新结果' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '其他节点' }));
    expect(screen.queryByRole('img', { name: '有新结果' })).toBeNull();
    view.unmount(); client.clear();
    render(ui());
    await waitFor(() => expect(get).toHaveBeenCalledTimes(3));
    expect(screen.queryByRole('img', { name: '有新结果' })).toBeNull();
    client.clear();
});

test('first historical result is baseline; multiple chats aggregate; current node is read immediately', () => {
    let state = advanceResultReads({ results: {}, unread: {} }, [{ conversationId: 'a', stepId: 's', result: '1' }, { conversationId: 'b', stepId: 's', result: '' }]);
    expect(state.unread).toEqual({});
    state = advanceResultReads(state, [{ conversationId: 'a', stepId: 's', result: '2' }, { conversationId: 'b', stepId: 's', result: '3' }]);
    expect(state.unread).toEqual({ s: true });
    state = advanceResultReads(state, [], 's');
    expect(state.unread).toEqual({});
    state = advanceResultReads(state, [{ conversationId: 'b', stepId: 's', result: '4' }], 's');
    expect(state.unread).toEqual({});
    expect(advanceResultReads(state, [{ conversationId: 'b', stepId: 's', result: '3' }]).unread).toEqual({});
});

test('sync detects completion hidden behind queue and fast new turns; failures are not successful results', async () => {
    const sync = vi.fn().mockResolvedValue({ ...page(run('r', 'completed', '2026-10-24T10:00:00Z')), latest_cursor: 'c1' });
    const read = createActivitySnapshotReader({ history: vi.fn().mockResolvedValue({ ...page(run('r', 'running'), run('q', 'queued')), latest_cursor: 'c1', has_more: true }), events: vi.fn(), sync });
    expect((await read('chat')).result).toBe('');
    const completed = await read('chat');
    expect(completed.state).toBe('queued');
    expect(completed.result).toContain(':r');
    expect(sync).toHaveBeenCalledWith('chat', 'c1', expect.arrayContaining([expect.objectContaining({ id: 'r' })]));
    sync.mockResolvedValue(page(run('q', 'failed')));
    expect((await read('chat')).result).toBe(completed.result);
    sync.mockRejectedValueOnce(new Error('offline'));
    await expect(read('chat')).rejects.toThrow('offline');
    sync.mockResolvedValueOnce({ ...page(run('x', 'completed', '2026-10-24T10:01:00Z')), latest_cursor: 'c2', has_more: true }).mockResolvedValueOnce({ ...page(run('y', 'completed', '2026-10-24T10:02:00Z')), latest_cursor: 'c3' });
    expect((await read('chat')).result).toContain(':y');
});
