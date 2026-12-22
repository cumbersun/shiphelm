import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { useWorkflowActivity } from './useWorkflowActivity';
import type { HistoryPage } from '../local-conversation/session';
import { get, conversationAPI } from '../local-conversation/api';
vi.mock('../local-conversation/api', () => ({ get: vi.fn(), conversationAPI: { sync: vi.fn(), events: vi.fn().mockResolvedValue([]) } }));
const rows = [{ id: 'c', workflow_step_id: 's', status: 'active', title: 'test', provider: null, workspace_ref: null, last_model: null, pending_count: 1 }];
function Harness() {
    const activity = useWorkflowActivity(rows, 'user:task:instance', true)('s');
    return <output data-running={activity.running}>{activity.summary}</output>;
}
beforeEach(() => { vi.spyOn(navigator, 'onLine', 'get').mockReturnValue(true); vi.mocked(get).mockResolvedValue({ runs: [{ id: 'r', status: 'running', persisted_through_seq: 0 }], messages: [] }); });
afterEach(() => { cleanup(); vi.restoreAllMocks(); vi.clearAllMocks(); });
test('offline stops the visible indicator immediately and reconnect waits for fresh evidence', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 } } });
    render(<QueryClientProvider client={client}><Harness /></QueryClientProvider>);
    await waitFor(() => expect(screen.getByRole('status').getAttribute('data-running')).toBe('true'));
    vi.spyOn(navigator, 'onLine', 'get').mockReturnValue(false);
    fireEvent(window, new Event('offline'));
    expect(screen.getByRole('status').textContent).toContain('连接中断');
    expect(screen.getByRole('status').getAttribute('data-running')).toBe('false');
    let resolve: (value: HistoryPage) => void = () => {};
    vi.mocked(conversationAPI.sync!).mockImplementation(() => new Promise(done => { resolve = done; }));
    vi.spyOn(navigator, 'onLine', 'get').mockReturnValue(true);
    fireEvent(window, new Event('online'));
    expect(screen.getByRole('status').getAttribute('data-running')).toBe('false');
    await waitFor(() => expect(conversationAPI.sync).toHaveBeenCalledTimes(1));
    resolve({ runs: [{ id: 'r', status: 'running', persisted_through_seq: 0 }], messages: [], latest_cursor: '', older_cursor: '', has_more: false, queue_paused: false });
    await waitFor(() => expect(screen.getByRole('status').getAttribute('data-running')).toBe('true'));
    client.clear();
});
