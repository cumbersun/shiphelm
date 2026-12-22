import type { Conversation } from '../local-conversation/api';
import type { HistoryPage, Run, RunEvent, RunRevision } from '../local-conversation/session';
import { runProgress } from '../local-conversation/runProgress';

export type WorkflowActivity = 'running' | 'approval' | 'queued' | 'failed' | 'unknown' | 'idle';
export interface StepActivity { running: boolean; summary: string; unread?: boolean }
export interface ActivityReader {
    history: (id: string) => Promise<HistoryPage>;
    events: (id: string, after: number) => Promise<RunEvent[]>;
}

// Read only the latest turn plus active work (included by the history API even
// behind a long queue). Incremental events distinguish approval from execution.
export function createActivityReader(api: ActivityReader) {
    const cache = new Map<string, { seq: number; events: RunEvent[] }>();
    return async (conversationId: string): Promise<WorkflowActivity> => {
        const page = await api.history(conversationId);
        const active = page.runs.filter(run => ['running', 'dispatched', 'running_unconfirmed', 'stopping'].includes(run.status));
        for (const id of cache.keys()) if (!active.some(run => run.id === id)) cache.delete(id);
        const states: WorkflowActivity[] = [];
        for (const run of active) {
            if (run.status === 'dispatched') { states.push('queued'); continue; }
            if (run.status !== 'running') { states.push('unknown'); continue; }
            const previous = cache.get(run.id);
            const state = { seq: previous?.seq ?? 0, events: [...(previous?.events ?? [])] };
            while (state.seq < run.persisted_through_seq) {
                const events = (await api.events(run.id, state.seq)).filter(event => event.run_id === run.id && event.seq > state.seq && event.seq <= run.persisted_through_seq).sort((a, b) => a.seq - b.seq);
                if (!events.length || events.some((event, i) => event.seq !== (i ? events[i - 1].seq : state.seq) + 1)) throw new Error('执行状态待同步');
                // Keep state-bearing metadata only, never generated text or tool inputs.
                state.events.push(...events.map(event => ({ ...event, data: { approval_id: event.data.approval_id, reviewId: event.data.reviewId, call_id: event.data.call_id } })));
                state.seq = events[events.length - 1].seq;
            }
            cache.set(run.id, state);
            const progress = runProgress(state.events);
            states.push(progress.label === '等待你批准' ? 'approval' : progress.retrying ? 'unknown' : 'running');
        }
        if (page.runs.some(run => run.status === 'queued')) states.push('queued');
        for (const state of ['running', 'approval', 'unknown', 'queued'] as const) if (states.includes(state)) return state;
        const latest = [...page.runs].sort((a, b) => (b.created_at ?? '').localeCompare(a.created_at ?? '') || b.id.localeCompare(a.id))[0];
        return latest?.status === 'failed' || latest?.status === 'interrupted' ? 'failed' : 'idle';
    };
}

export function summarizeStepActivity(rows: Pick<Conversation, 'id' | 'status'>[], states: Record<string, WorkflowActivity>, synchronized: boolean): StepActivity {
    if (!synchronized) return { running: false, summary: '连接中断，执行状态待同步' };
    const counts: Partial<Record<WorkflowActivity, number>> = {};
    for (const row of rows) {
        if (row.status !== 'active') continue;
        const state = states[row.id] ?? 'unknown';
        counts[state] = (counts[state] ?? 0) + 1;
    }
    const labels = { running: '执行中', approval: '待批准', queued: '排队中', failed: '失败', unknown: '状态待同步' };
    return { running: !!counts.running, summary: (Object.keys(labels) as (keyof typeof labels)[]).filter(key => counts[key]).map(key => `${labels[key]} ${counts[key]}`).join(' · ') };
}

export interface ActivitySnapshot { state: WorkflowActivity; result: string }

// Sync tracks known pending runs even when later queued messages hide them from
// the latest history page. Completed runs only retain a monotonic result marker.
export function createActivitySnapshotReader(api: ActivityReader & {
    sync: (id: string, after: string, known: RunRevision[]) => Promise<HistoryPage>;
}) {
    let cursor: string | undefined;
    let result = '';
    const runs = new Map<string, Run>();
    const readState = createActivityReader({ ...api, history: async id => {
        let page = cursor === undefined ? await api.history(id) : await api.sync(id, cursor, [...runs.values()].map(run => ({ id: run.id, version: run.state_version ?? 0, seq: run.persisted_through_seq })));
        const initial = cursor === undefined;
        for (;;) {
            for (const run of page.runs) {
                runs.set(run.id, run);
                if (run.status === 'completed') {
                    const time = Date.parse(run.finished_at ?? run.created_at ?? '') || 0;
                    const marker = `${String(time).padStart(16, '0')}:${run.id}`;
                    if (marker > result) result = marker;
                }
            }
            const previous = cursor;
            cursor = page.latest_cursor || cursor || '';
            // Initial has_more refers to older history, which must not become unread.
            if (initial || !page.has_more) break;
            if (cursor === previous) throw new Error('执行结果待同步');
            page = await api.sync(id, cursor, []);
        }
        const snapshot = { ...page, runs: [...runs.values()] };
        // Keep active runs and the newest terminal run for activity summaries.
        const terminal = [...runs.values()].filter(run => !['queued', 'dispatched', 'running', 'running_unconfirmed', 'stopping'].includes(run.status))
            .sort((a, b) => (b.created_at ?? '').localeCompare(a.created_at ?? '') || b.id.localeCompare(a.id));
        for (const run of terminal.slice(1)) runs.delete(run.id);
        return snapshot;
    } });
    let pending = Promise.resolve();
    return (id: string): Promise<ActivitySnapshot> => {
        // List updates and reconnects may start different query keys concurrently.
        const next = pending.then(async () => ({ state: await readState(id), result }));
        pending = next.then(() => undefined, () => undefined);
        return next;
    };
}
