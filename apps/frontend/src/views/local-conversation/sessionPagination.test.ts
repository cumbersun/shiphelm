import { test } from 'node:test';
import assert from 'node:assert/strict';
import { ConversationSession, type ConversationAPI, type HistoryPage, type Snapshot, type Socket } from './session.ts';
const page = (n: number): HistoryPage => ({ messages: [{ id: `m${n}`, run_id: `r${n}`, role: 'user', content: `turn ${n}`, created_at: `2026-10-${String(n).padStart(2, '0')}` }], runs: [{ id: `r${n}`, user_message_id: `m${n}`, status: 'completed', state_version: 1, persisted_through_seq: 10, created_at: `2026-10-${String(n).padStart(2, '0')}` }], older_cursor: `older${n}`, latest_cursor: `newer${n}`, has_more: n > 1, queue_paused: false });
const forbidden = async (): Promise<never> => { throw new Error('full history must never be called'); };
test('initial history is bounded, older pages deduplicate and polling uses only delta', async () => {
    let state: Snapshot = { messages: [], text: '', busy: false, status: '' };
    const cursors: (string | undefined)[] = [], sync: string[] = [];
    let fail = true;
    const api: ConversationAPI = { messages: forbidden, runs: forbidden, run: forbidden, events: forbidden, send: forbidden,
        history: async (_id, before) => { cursors.push(before); if (before && fail) { fail = false; throw new Error('offline'); } return before ? page(1) : page(2); },
        sync: async (_id, after) => { sync.push(after); return { ...page(3), has_more: false }; },
    };
    const session = new ConversationSession('c', api, () => { throw new Error('completed history must not subscribe'); }, (next) => { state = next; });
    try {
        await session.load(); assert.deepEqual(state.messages.map(m => m.id), ['m2']); assert.equal(state.hasOlder, true);
        await session.loadOlder(); assert.equal(state.olderError, true); assert.equal(state.hasOlder, true);
        await session.loadOlder(); assert.deepEqual(state.messages.map(m => m.id), ['m1', 'm2']); assert.equal(state.hasOlder, false);
        await new Promise(resolve => setTimeout(resolve, 2700));
        assert.deepEqual(sync, ['newer2']); assert.deepEqual(state.messages.map(m => m.id), ['m1', 'm2', 'm3']);
        assert.deepEqual(cursors, [undefined, 'older2', 'older2']);
    } finally { session.close(); }
});
test('terminal reconciliation gets final answer through delta and stops tracking settled turns', async () => {
    let finished = false, state: Snapshot = { messages: [], text: '', busy: false, status: '' };
    const initial = page(1); initial.runs[0] = { ...initial.runs[0], status: 'running', persisted_through_seq: 0 };
    const tracked: string[][] = [];
    const socket: Socket = { onopen: null, onclose: null, onerror: null, onmessage: null, send() {}, close() {} };
    const api: ConversationAPI = { messages: forbidden, runs: forbidden, send: forbidden, events: async () => [], history: async () => initial,
        run: async () => ({ ...initial.runs[0], status: finished ? 'completed' : 'running', state_version: finished ? 2 : 1 }),
        sync: async (_id, after, known) => { tracked.push(known.map(k => k.id)); return { ...initial, latest_cursor: after, runs: finished ? [{ ...initial.runs[0], status: 'completed', state_version: 2 }] : [], messages: finished ? [...initial.messages, { id: 'answer', role: 'assistant', content: 'done', run_id: 'r1' }] : [] }; },
    };
    const session = new ConversationSession('c', api, () => socket, next => { state = next; });
    try {
        await session.load(); finished = true;
        await new Promise(resolve => setTimeout(resolve, 1200));
        assert.equal(state.busy, false); assert.equal(state.messages.find(m => m.role === 'assistant')?.content, 'done');
        assert.deepEqual(tracked[0], ['r1']);
        await new Promise(resolve => setTimeout(resolve, 1500)); assert.deepEqual(tracked[tracked.length - 1], []);
    } finally { session.close(); }
});

test('mixed fractional timestamp precision cannot reorder conversation turns', async () => {
    let state: Snapshot = { messages: [], text: '', busy: false, status: '' };
    const early = { ...page(1).messages[0], created_at: '2026-10-13T01:00:00.1Z' };
    const late = { ...page(2).messages[0], created_at: '2026-10-13T01:00:00.11Z' };
    const api: ConversationAPI = { messages: forbidden, runs: forbidden, run: forbidden, events: forbidden, send: forbidden, history: async () => ({ ...page(1), messages: [late, early], runs: [...page(1).runs, ...page(2).runs] }) };
    const session = new ConversationSession('c', api, () => { throw new Error('unused'); }, next => { state = next; });
    try { await session.load(); assert.deepEqual(state.messages.map(m => m.id), ['m1', 'm2']); }
    finally { session.close(); }
});
