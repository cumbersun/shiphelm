import { test } from 'node:test';
import assert from 'node:assert/strict';
import { ConversationSession, type ConversationAPI, type Snapshot, type Socket } from './session.ts';

for (const suspended of [false, true]) test(`stream batching, ordering and cleanup (suspended=${suspended})`, async () => {
    const originalRAF = globalThis.requestAnimationFrame;
    const originalCancel = globalThis.cancelAnimationFrame;
    let id = 0;
    const callbacks = new Map<number, FrameRequestCallback>();
    globalThis.requestAnimationFrame = (fn) => { callbacks.set(++id, fn); return id; };
    globalThis.cancelAnimationFrame = (key) => { callbacks.delete(key); };
    const run = { id: 'r', status: 'running', persisted_through_seq: 0 };
    const socket: Socket = { onopen: null, onmessage: null, onerror: null, onclose: null, send() {}, close() {} };
    const api: ConversationAPI = { messages: async () => [], runs: async () => [run], run: async () => run, events: async () => [], send: async () => ({ run }) };
    const snapshots: Snapshot[] = [];
    const session = new ConversationSession('c', api, () => socket, (next) => snapshots.push(next));
    const emit = (seq: number, name = 'text.delta', content = '字') => socket.onmessage?.({ data: JSON.stringify({ type: 'run.event', payload: { run_id: 'r', seq, name, data: { content } } }) });
    try {
        await session.load(); socket.onopen?.(); snapshots.length = 0;
        for (let seq = 1; seq <= 100; seq++) emit(seq);
        assert.equal(snapshots.length, 0);
        assert.equal(callbacks.size, 1);
        if (suspended) await new Promise(resolve => setTimeout(resolve, 140));
        else { const frame = [...callbacks.values()][0]; callbacks.clear(); frame(16); }
        assert.equal(snapshots.length, 1);
        assert.equal(snapshots[0].events?.r.length, 100);
        assert.equal(snapshots[0].text, '字'.repeat(100));
        emit(100);
        assert.equal(callbacks.size, 0, 'replayed sequence is ignored');
        emit(101, 'thinking.delta', '思考'); emit(102, 'approval.requested', '');
        assert.equal(callbacks.size, 0, 'approval flushes preceding text immediately');
        assert.equal(snapshots[snapshots.length - 1].events?.r.length, 102);
        assert.equal(snapshots[0].events?.r.length, 100, 'old snapshot is immutable');
        if (!suspended) {
            emit(103); emit(104, 'run.failed', '');
            assert.equal(callbacks.size, 0);
            assert.equal(snapshots[snapshots.length - 1].localFinished, true);
            assert.equal(snapshots[snapshots.length - 1].text, '字'.repeat(101));
        } else emit(103);
        const count = snapshots.length;
        session.close();
        await new Promise(resolve => setTimeout(resolve, 140));
        assert.equal(callbacks.size, 0);
        assert.equal(snapshots.length, count, 'closed session never publishes buffered text');
    } finally {
        session.close();
        globalThis.requestAnimationFrame = originalRAF; globalThis.cancelAnimationFrame = originalCancel;
    }
});
