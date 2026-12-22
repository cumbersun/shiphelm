import test from 'node:test';
import assert from 'node:assert/strict';
import { ProviderSetupClient } from './providerSetupClient';

const reply = (data: object, status = 200) => new Response(JSON.stringify({ code: status, data }), { status });
test('expired local session renews once and retries the same job request without platform credentials', async () => {
    let tickets = 0;
    let sessions = 0;
    const bodies: string[] = [];
    const client = new ProviderSetupClient('codex', async () => `ticket-${++tickets}`, async (input, init) => {
        assert.equal(init?.credentials, 'omit');
        assert.equal(init?.cache, 'no-store');
        assert.ok(String(input).startsWith('http://127.0.0.1:18082/'));
        assert.equal(String(input).includes('ticket'), false);
        if (String(input).endsWith('/session')) return reply({ token: `session-${++sessions}`, expires_at: new Date(Date.now() + 60_000).toISOString() });
        bodies.push(String(init?.body));
        assert.match(new Headers(init?.headers).get('Authorization')!, /^Bearer session-/);
        return bodies.length === 1 ? reply({ error_code: 'setup_session_expired' }, 401) : reply({ id: 'job', status: 'running' });
    });
    const job = await client.start('login', 'request-id');
    assert.equal(job.id, 'job');
    assert.equal(tickets, 2);
    assert.equal(bodies[0], bodies[1]);
    client.dispose();
});
test('opening and concurrent polling exchange once and only read state; disposal invalidates access', async () => {
    let tickets = 0;
    const methods: string[] = [];
    const client = new ProviderSetupClient('cursor', async () => { tickets++; return 'once'; }, async (input, init) => {
        if (String(input).endsWith('/session')) return reply({ token: 'local', expires_at: new Date(Date.now() + 60_000).toISOString() });
        methods.push(init?.method ?? '');
        return reply({ provider: 'cursor', job: null });
    });
    await Promise.all([client.snapshot(), client.snapshot()]);
    assert.equal(tickets, 1);
    assert.deepEqual(methods, ['GET', 'GET']);
    client.dispose();
    await assert.rejects(client.snapshot());
    assert.equal(tickets, 1);
});
