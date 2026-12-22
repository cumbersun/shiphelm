import { test } from 'node:test';
import assert from 'node:assert/strict';
import { ConversationSession, type ConversationAPI, type Snapshot, type Socket } from './session.ts';

test('queue polling clears a transient service error when the backend recovers', async () => {
    let available = false;
    let state: Snapshot = { messages: [], text: '', busy: false, status: '' };
    const api: ConversationAPI = { messages: async () => [], runs: async () => [], run: async () => { throw new Error('unused'); }, events: async () => [], send: async () => { throw new Error('unused'); }, queue: async () => { if (!available) throw new Error('restarting'); return { paused: true }; } };
    const session = new ConversationSession('c', api, () => { throw new Error('must not connect'); }, next => { state = next; });
    try {
        await session.load();
        assert.match(state.status, /队列服务尚未就绪/);
        available = true;
        await new Promise(resolve => setTimeout(resolve, 2700));
        assert.equal(state.status, '就绪');
        assert.equal(state.queuePaused, true);
    } finally { session.close(); }
});

for (const code of ['run_not_found', 'stop_failed', 'invalid_control']) {
    test(`Stop ${code} preserves the subscription and waits for authoritative terminal status`, async () => {
        let closed = false;
        let finished = false;
        const socket: Socket = { onopen: null, onmessage: null, onerror: null, onclose: null, send() {}, close() { closed = true; } };
        let controlClosed = false;
        let requestID = '';
        const control: Socket = { onopen: null, onmessage: null, onerror: null, onclose: null, send(data) { requestID = JSON.parse(data).request_id; }, close() { controlClosed = true; } };
        let connections = 0;
        const run = () => ({ id: 'r', status: finished ? 'failed' : 'dispatched', persisted_through_seq: 0 });
        const api: ConversationAPI = { messages: async () => [], runs: async () => [run()], run: async () => run(), events: async () => [], send: async () => ({ run: run() }) };
        let state: Snapshot = { messages: [], text: '', busy: false, status: '' };
        const session = new ConversationSession('c', api, () => ++connections === 1 ? socket : control, (next) => { state = next; });
        try {
            await session.load(); socket.onopen?.(); session.stop();
            control.onopen?.();
            control.onmessage?.({ data: JSON.stringify({ type: 'error', request_id: requestID, payload: { code } }) });
            assert.match(state.status, /停止失败/);
            assert.doesNotMatch(state.status, /对账|订阅中断/);
            assert.equal(state.busy, true);
            assert.equal(state.localConnected, true);
            assert.equal(closed, false);
            assert.equal(controlClosed, true);
            assert.equal(state.stopPending, false);
            assert.match(state.status, code === 'run_not_found' ? /本机未找到/ : code === 'stop_failed' ? /未能停止/ : /不接受当前停止请求/);
            finished = true;
            await new Promise((resolve) => setTimeout(resolve, 1100));
            assert.equal(state.busy, false);
            assert.match(state.status, /执行结束：failed/);
        } finally { session.close(); }
    });
}

test('send preserves backend context error without claiming Gateway failure', async () => {
    const api: ConversationAPI = { messages: async () => [], runs: async () => [], run: async () => { throw new Error('unused'); }, events: async () => [], send: async () => { throw Object.assign(new Error('所选 Skills 或 Agent 无权使用、已失效或内容不可用，请重新选择'), { httpStatus: 400 }); } };
    let state: Snapshot = { messages: [], text: '', busy: false, status: '' };
    const session = new ConversationSession('c', api, () => { throw new Error('must not connect'); }, (next) => { state = next; });
    try {
        assert.equal(await session.send('hello', { skill_ids: ['bad'] }), false);
        assert.match(state.status, /发送失败：所选 Skills/);
        assert.doesNotMatch(state.status, /Gateway\/Codex/);
        assert.equal(state.sending, false);
    } finally { session.close(); }
});

test('image-only requests preserve selection and retry identity; changed selection gets a new ID', async () => {
    const calls: unknown[][] = [];
    const api: ConversationAPI = { messages: async () => [], runs: async () => [], run: async () => { throw new Error('unused'); }, events: async () => [], send: async (...args) => { calls.push(args); throw new Error('offline'); } };
    const socket: Socket = { onopen: null, onmessage: null, onerror: null, onclose: null, send() {}, close() {} };
    const session = new ConversationSession('c', api, () => socket, () => {});
    const selection = { agent_id: 'agent', skill_ids: ['skill'], images: [{ id: 'image', gateway_id: 'g', name: 'a.png', mime_type: 'image/png', size_bytes: 1 }] };
    try {
        await session.send('', selection); await session.send('', selection);
        assert.equal(calls.length, 2); assert.equal(calls[0][2], calls[1][2]); assert.deepEqual(calls[0][3], selection);
        await session.send('', { ...selection, agent_id: 'other' });
        assert.notEqual(calls[1][2], calls[2][2]);
    } finally { session.close(); }
});

test('refresh while all Runs are queued follows the oldest queued Run', async () => {
    const older = { id: 'older', status: 'queued', persisted_through_seq: 0 };
    const newer = { id: 'newer', status: 'queued', persisted_through_seq: 0 };
    const fetched: string[] = [];
    const socket: Socket = { onopen: null, onmessage: null, onerror: null, onclose: null, send() {}, close() {} };
    const api: ConversationAPI = { messages: async () => [], runs: async () => [newer, older], run: async (id) => { fetched.push(id); return id === older.id ? older : newer; }, events: async () => [], send: async () => ({ run: newer }) };
    const session = new ConversationSession('c', api, () => socket, () => {});
    try { await session.load(); assert.equal(fetched[0], 'older'); } finally { session.close(); }
});

test('sending during a Run queues without replacing its stream; Stop and cancel have distinct targets', async () => {
    const sent: string[] = [];
    const cancelled: string[] = [];
    const socket: Socket = { onopen: null, onmessage: null, onerror: null, onclose: null, send: (data) => sent.push(data), close() {} };
    const active = { id: 'active', status: 'running', persisted_through_seq: 0 };
    const queued = { id: 'queued', status: 'queued', persisted_through_seq: 0 };
    const api: ConversationAPI = {
        messages: async () => [], runs: async () => [queued, active], run: async () => active, events: async () => [],
        send: async () => ({ run: queued }), cancel: async (id) => { cancelled.push(id); },
    };
    let state: Snapshot = { messages: [], text: '', busy: false, status: '' };
    const control: Socket = { onopen: null, onmessage: null, onerror: null, onclose: null, send: (data) => sent.push(data), close() {} };
    let connections = 0;
    const session = new ConversationSession('conversation', api, () => connections++ === 0 ? socket : control, (next) => { state = next; });
    try {
        await session.load(); socket.onopen?.();
        assert.equal(JSON.parse(sent[0]).payload.run_id, 'active');
        assert.equal(await session.send('next message'), true);
        socket.onmessage?.({ data: JSON.stringify({ type: 'run.event', payload: { run_id: 'active', seq: 1, name: 'text.delta', data: { content: 'still running' } } }) });
        assert.equal(state.text, 'still running');
        session.stop(); control.onopen?.(); assert.equal(JSON.parse(sent[sent.length - 1]).type, 'run.stop'); assert.equal(JSON.parse(sent[sent.length - 1]).payload.run_id, 'active');
        await session.cancel('queued'); assert.deepEqual(cancelled, ['queued']);
    } finally { session.close(); }
});

test('active Run subscribes directly, restores history, deduplicates seqs and reconciles terminal', async () => {
    let completed = false;
    const sent: string[] = [];
    const socket: Socket = { onopen: null, onmessage: null, onerror: null, onclose: null, send: (data) => sent.push(data), close() {} };
    const api: ConversationAPI = {
        messages: async () => completed ? [{ id: 'answer', role: 'assistant', content: 'saved answer' }] : [],
        runs: async () => [{ id: 'run', status: 'running', persisted_through_seq: 1 }],
        run: async () => ({ id: 'run', status: completed ? 'completed' : 'running', persisted_through_seq: 1 }),
        events: async () => [{ run_id: 'run', seq: 1, name: 'text.delta', data: { content: 'hello' } }],
        send: async () => { throw new Error('unused'); },
    };
    let state: Snapshot = { messages: [], text: '', busy: false, status: '' };
    const session = new ConversationSession('conversation', api, () => socket, (next) => { state = next; });
    try {
        await session.load();
        socket.onopen?.();
        assert.equal(sent.length, 1);
        assert.deepEqual(JSON.parse(sent[0]).payload, { run_id: 'run', after_seq: 1 });
        assert.equal(JSON.parse(sent[0]).type, 'run.subscribe');
        const event = (seq: number, name: string, content = '') => socket.onmessage?.({ data: JSON.stringify({ type: 'run.event', payload: { run_id: 'run', seq, name, data: { content } } }) });
        event(1, 'text.delta', 'hello');
        event(2, 'thinking.delta');
        event(3, 'text.delta', ' world');
        event(3, 'text.delta', ' world');
        assert.equal(state.text, 'hello world');
        completed = true;
        event(4, 'run.completed');
        await new Promise((resolve) => setTimeout(resolve, 1100));
        assert.equal(state.text, '');
        assert.equal(state.messages[0].content, 'saved answer');
        assert.equal(state.busy, false);
    } finally { session.close(); }
});

test('send retries reuse idempotency key and page close only closes subscription', async () => {
    const ids: string[] = [];
    const api: ConversationAPI = {
        messages: async () => [], runs: async () => [], events: async () => [],
        run: async () => ({ id: 'run', status: 'completed', persisted_through_seq: 0 }),
        send: async (_id, _content, key) => { ids.push(key); if (ids.length === 1) throw new Error('network'); return { run: { id: 'run', status: 'queued', persisted_through_seq: 0 } }; },
    };
    const session = new ConversationSession('conversation', api, () => { throw new Error('completed Run needs no socket'); }, () => {});
    await session.load();
    assert.equal(await session.send('hello'), false);
    assert.equal(await session.send('hello'), true);
    assert.equal(ids[0], ids[1]);
    session.close();
});


test('Stop has an independent connection while history is unavailable and reports actual local completion', async () => {
    const sent: string[] = [];
    const control: Socket = { onopen: null, onmessage: null, onerror: null, onclose: null, send: (data) => sent.push(data), close() {} };
    const active = { id: 'active', status: 'running_unconfirmed', persisted_through_seq: 1 };
    const api: ConversationAPI = { messages: async () => [], runs: async () => [active], run: async () => active, events: async () => { throw new Error('history offline'); }, send: async () => ({ run: active }) };
    let state: Snapshot = { messages: [], text: '', busy: false, status: '' };
    const session = new ConversationSession('conversation', api, () => control, (next) => { state = next; });
    try {
        await session.load();
        assert.equal(state.localConnected, false);
        session.stop(); control.onopen?.();
        const request = JSON.parse(sent[0]);
        assert.equal(request.type, 'run.stop');
        assert.equal(request.payload.run_id, 'active');
        session.stop(); assert.equal(sent.length, 1);
        control.onmessage?.({ data: JSON.stringify({ type: 'run.stop_ack', request_id: 'wrong', payload: { run_id: 'active', local_state: 'completed' } }) });
        assert.equal(state.stopPending, true);
        control.onmessage?.({ data: JSON.stringify({ type: 'run.stop_ack', request_id: request.request_id, payload: { run_id: 'active', local_state: 'completed' } }) });
        assert.equal(state.stopPending, false);
        assert.equal(state.localFinished, true);
        assert.equal(state.status, '本机执行已结束，正在同步平台结果');
        assert.equal(state.runs?.[0].status, 'running_unconfirmed');
    } finally { session.close(); }
});

test('failed Stop releases the control connection for retry without claiming the Run stopped', async () => {
    const sockets: Socket[] = [];
    const active = { id: 'active', status: 'running', persisted_through_seq: 0 };
    const api: ConversationAPI = { messages: async () => [], runs: async () => [active], run: async () => active, events: async () => [], send: async () => ({ run: active }) };
    let state: Snapshot = { messages: [], text: '', busy: false, status: '' };
    const session = new ConversationSession('conversation', api, () => { const socket: Socket = { onopen: null, onmessage: null, onerror: null, onclose: null, send() {}, close() {} }; sockets.push(socket); return socket; }, (next) => { state = next; });
    try {
        await session.load(); session.stop(); sockets[1].onerror?.();
        assert.equal(state.stopPending, false);
        assert.equal(state.localFinished, false);
        assert.match(state.status, /停止失败/);
        session.stop(); assert.equal(sockets.length, 3);
        assert.equal(state.stopPending, true);
    } finally { session.close(); }
});

test('stop reaches the local socket even when platform queue pause fails', async () => {
    const order: string[] = [];
    let reject = true;
    const active = { id: 'a', status: 'running', persisted_through_seq: 0 };
    let state: Snapshot = { messages: [], text: '', busy: false, status: '' };
    const api: ConversationAPI = { messages: async () => [], runs: async () => [active], run: async () => active, events: async () => [], send: async () => ({ run: active }), queue: async () => ({ paused: false }), pause: async (id, paused) => { assert.equal(id, 'c'); assert.equal(paused, true); order.push('pause'); if (reject) throw new Error('offline'); } };
    const session = new ConversationSession('c', api, () => { order.push('socket'); return { onopen: null, onmessage: null, onerror: null, onclose: null, send() {}, close() {} }; }, (s) => { state = s; });
    try {
        await session.load(); order.length = 0;
        await session.stop(); assert.deepEqual(order, ['pause', 'socket']); assert.equal(state.stopPending, true);
        reject = false; await session.pause(true); assert.equal(state.queuePaused, true);
    } finally { session.close(); }
});

test('queued messages do not open local subscription sockets; pause persists on reload', async () => {
    const queued = { id: 'q', status: 'queued', persisted_through_seq: 0 };
    let state: Snapshot = { messages: [], text: '', busy: false, status: '' };
    const api: ConversationAPI = { messages: async () => [], runs: async () => [queued], run: async () => queued, events: async () => [], send: async () => ({ run: queued }), queue: async () => ({ paused: true }) };
    const session = new ConversationSession('c', api, () => { throw new Error('queued must not subscribe'); }, (s) => { state = s; });
    try { await session.load(); assert.equal(state.queuePaused, true); assert.equal(state.runs?.[0].status, 'queued'); assert.doesNotMatch(state.status, /失败/); } finally { session.close(); }
});

test('send displays pending immediately and accepts receipt without waiting for history', async () => {
    let accept!: (value: Awaited<ReturnType<ConversationAPI['send']>>) => void;
    let state: Snapshot = { messages: [], text: '', busy: false, status: '' };
    const run = { id: 'run', user_message_id: 'message', status: 'queued', persisted_through_seq: 0 };
    const api: ConversationAPI = { messages: () => new Promise(() => {}), runs: () => new Promise(() => {}), run: async () => run, events: async () => [], send: () => new Promise(resolve => { accept = resolve; }) };
    const session = new ConversationSession('c', api, () => { throw new Error('queued must not connect'); }, next => { state = next; });
    try {
        const sending = session.send('hello', undefined, { skills: [{ id: 's', name: '检索' }] });
        assert.equal(state.pendingSend?.content, 'hello');
        assert.equal(state.pendingSend?.delivery, 'sending');
        assert.equal(state.pendingSend?.content_meta?.skills?.[0].name, '检索');
        accept({ message: { id: 'message', role: 'user', content: 'hello', run_id: 'run' }, run });
        assert.equal(await sending, true);
        assert.equal(state.pendingSend, undefined);
        assert.equal(state.messages[0].id, 'message');
        assert.equal(state.sending, false);
    } finally { session.close(); }
});

test('lost response reconciles acceptance; unresolved retry keeps identity and reads first', async () => {
    let accepted = false;
    const order: string[] = [];
    const keys: string[] = [];
    const run = { id: 'r', user_message_id: 'm', status: 'queued', persisted_through_seq: 0 };
    let state: Snapshot = { messages: [], text: '', busy: false, status: '' };
    const api: ConversationAPI = { messages: async () => [], runs: async () => [run], run: async () => run, events: async () => [],
        send: async (_id, _content, key) => { order.push('post'); keys.push(key); throw new Error('timeout'); },
        receipt: async () => { order.push('lookup'); return accepted ? { message: { id: 'm', role: 'user', content: 'hello' }, run } : undefined; } };
    const session = new ConversationSession('c', api, () => { throw new Error('queued'); }, next => { state = next; });
    try {
        assert.equal(await session.send('hello'), false);
        assert.equal(state.pendingSend?.delivery, 'unknown');
        assert.deepEqual(order, ['post', 'lookup']);
        assert.equal(await session.send('hello'), false);
        assert.deepEqual(order, ['post', 'lookup', 'lookup', 'post', 'lookup']);
        assert.equal(keys[0], keys[1]);
        accepted = true;
        assert.equal(await session.send('hello'), true);
        assert.equal(keys.length, 2);
        assert.equal(state.messages[0].id, 'm');
    } finally { session.close(); }
});

test('closing while send is pending does not publish into a different conversation', async () => {
    let accept!: (value: Awaited<ReturnType<ConversationAPI['send']>>) => void;
    let updates = 0;
    const api: ConversationAPI = { messages: async () => [], runs: async () => [], run: async () => { throw new Error('unused'); }, events: async () => [], send: () => new Promise(resolve => { accept = resolve; }) };
    const session = new ConversationSession('c', api, () => { throw new Error('unused'); }, () => { updates++; });
    const pending = session.send('hello');
    session.close(); const count = updates;
    accept({ message: { id: 'm', role: 'user', content: 'hello' }, run: { id: 'r', status: 'queued', persisted_through_seq: 0 } });
    await pending;
    assert.equal(updates, count);
});
