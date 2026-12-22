import { expect, test, vi } from 'vitest';
import { createActivityReader, summarizeStepActivity } from './workflowActivity';
import type { HistoryPage, Run, RunEvent } from '../local-conversation/session';
const run = (id: string, status: string, seq = 0): Run => ({ id, status, persisted_through_seq: seq, created_at: id });
const page = (...runs: Run[]) => ({ runs, messages: [] } as unknown as HistoryPage);
const event = (seq: number, name: string, data = {}): RunEvent => ({ run_id: 'r', seq, name, data });

test('running, waiting approval, resumed and failed use actual run events', async () => {
    const history = vi.fn().mockResolvedValue(page(run('r', 'running', 1)));
    const events = vi.fn().mockResolvedValue([event(1, 'approval.requested', { approval_id: 'a' })]);
    const read = createActivityReader({ history, events });
    expect(await read('c')).toBe('approval');
    expect(await read('c')).toBe('approval');
    expect(events).toHaveBeenCalledTimes(1);
    history.mockResolvedValue(page(run('r', 'running', 2)));
    events.mockResolvedValue([event(2, 'approval.resolved', { approval_id: 'a' })]);
    expect(await read('c')).toBe('running');
    expect(events).toHaveBeenLastCalledWith('r', 1);
    history.mockResolvedValue(page(run('r', 'failed', 3)));
    expect(await read('c')).toBe('failed');
});
test('queued and dispatched never breathe; active turn behind queue still counts', async () => {
    const history = vi.fn().mockResolvedValue(page(run('z', 'queued')));
    const read = createActivityReader({ history, events: vi.fn() });
    expect(await read('c')).toBe('queued');
    history.mockResolvedValue(page(run('z', 'queued'), run('r', 'running')));
    expect(await read('c')).toBe('running');
    history.mockResolvedValue(page(run('r', 'dispatched')));
    expect(await read('c')).toBe('queued');
    history.mockResolvedValue(page(run('r', 'running_unconfirmed')));
    expect(await read('c')).toBe('unknown');
});
test('missing history, event gaps and retrying never produce false running', async () => {
    const history = vi.fn().mockResolvedValue(page(run('r', 'running', 1)));
    const events = vi.fn().mockResolvedValue([]);
    const read = createActivityReader({ history, events });
    await expect(read('c')).rejects.toThrow('待同步');
    events.mockResolvedValue([event(1, 'provider.connection.retrying')]);
    expect(await read('c')).toBe('unknown');
    history.mockRejectedValue(new Error('offline'));
    await expect(read('c')).rejects.toThrow('offline');
});
test('summaries ignore archives, retain running with another failure, pause offline and recover', () => {
    const rows = [{ id: 'a', status: 'active' }, { id: 'b', status: 'active' }, { id: 'c', status: 'archived' }];
    expect(summarizeStepActivity(rows, { a: 'approval', b: 'failed', c: 'running' }, true)).toEqual({ running: false, summary: '待批准 1 · 失败 1' });
    expect(summarizeStepActivity(rows, { a: 'running', b: 'failed' }, true)).toEqual({ running: true, summary: '执行中 1 · 失败 1' });
    expect(summarizeStepActivity(rows, { a: 'running', b: 'failed' }, false)).toEqual({ running: false, summary: '连接中断，执行状态待同步' });
    expect(summarizeStepActivity(rows, { a: 'idle', b: 'queued' }, true)).toEqual({ running: false, summary: '排队中 1' });
});
