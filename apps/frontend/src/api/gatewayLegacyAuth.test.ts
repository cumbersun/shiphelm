import assert from 'node:assert/strict';
import test from 'node:test';
import { authorizeLegacyGatewayRequest } from './gatewayLegacyAuth';

const gateway = 'http://127.0.0.1:18082';
const nonce = 'a'.repeat(64);
const handshake = (value = nonce) => new Response(JSON.stringify({ code: 200, data: { protocol: 1, nonce: value } }));

test('legacy authorization replaces credentials only after a valid handshake', async (t) => {
    const fetcher = t.mock.method(globalThis, 'fetch', async () => handshake());
    const controller = new AbortController();
    const original = { 'X-User-Id': 'user-1', authorization: 'platform-token', Authorization: 'old-token' };
    const result = await authorizeLegacyGatewayRequest(gateway, '/api/launch?task_id=task-1', original, controller.signal, 'POST');
    assert.deepEqual(result, {
        headers: { 'X-User-Id': 'user-1', Authorization: `Bearer ${nonce}` },
        credentials: 'omit', redirect: 'error', cache: 'no-store',
    });
    assert.equal(original.authorization, 'platform-token');
    const args = fetcher.mock.calls[0].arguments as unknown as [string, RequestInit];
    assert.equal(args[0], `${gateway}/api/gateway/maintenance`);
    assert.equal(args[1].headers, undefined);
    assert.equal(args[1].body, undefined);
    assert.ok(args[1].signal instanceof AbortSignal);
    assert.equal(args[1].signal.aborted, false);
    assert.equal(args[1].credentials, 'omit');
    assert.equal(args[1].redirect, 'error');
    assert.equal(args[1].cache, 'no-store');
});

test('failed or malformed handshakes never issue an authorization header', async (t) => {
    const cases = [
        new Response('{}', { status: 403 }),
        new Response('{}', { status: 404 }),
        new Response('not json'),
        new Response(JSON.stringify({ code: 403, data: { protocol: 1, nonce } })),
        new Response(JSON.stringify({ code: 200, data: { protocol: 2, nonce } })),
        handshake(''), handshake('invalid'), handshake('a'.repeat(63)),
    ];
    for (const response of cases) {
        const fetcher = t.mock.method(globalThis, 'fetch', async () => response);
        await assert.rejects(authorizeLegacyGatewayRequest(gateway, '/api/chat', {}, undefined, 'POST'), /本机连接|连接凭据/);
        assert.equal(fetcher.mock.callCount(), 1);
        fetcher.mock.restore();
    }
});

test('nonce is reread for each request and scoped to the requested Gateway', async (t) => {
    let count = 0;
    const fetcher = t.mock.method(globalThis, 'fetch', async () => handshake((++count === 1 ? 'a' : 'b').repeat(64)));
    const first = await authorizeLegacyGatewayRequest(gateway, '/api/workspace', {}, undefined, 'POST');
    const other = 'http://localhost:18083';
    const second = await authorizeLegacyGatewayRequest(other, '/api/workspace', {}, undefined, 'POST');
    assert.equal((first.headers as Record<string, string>).Authorization, `Bearer ${'a'.repeat(64)}`);
    assert.equal((second.headers as Record<string, string>).Authorization, `Bearer ${'b'.repeat(64)}`);
    assert.equal(fetcher.mock.calls[1].arguments[0], `${other}/api/gateway/maintenance`);
});

test('existing discovery and other protocols do not acquire a legacy nonce', async (t) => {
    const fetcher = t.mock.method(globalThis, 'fetch', async () => { throw new Error('unexpected handshake'); });
    const headers = { Authorization: 'existing-protocol-token' };
    for (const path of ['/api/health', '/api/gateway/status', '/api/gateway/version', '/api/gateway/maintenance', '/api/gateway/environment', '/api/execution/v1/ws', '/api/vibe/health']) {
        assert.deepEqual(await authorizeLegacyGatewayRequest(gateway, path, headers), { headers });
    }
    assert.equal(fetcher.mock.callCount(), 0);
});

test('handshake cancellation propagates to the caller', async (t) => {
    const aborted = new DOMException('Aborted', 'AbortError');
    t.mock.method(globalThis, 'fetch', async () => { throw aborted; });
    await assert.rejects(authorizeLegacyGatewayRequest(gateway, '/api/launch', {}, undefined, 'POST'), (error: unknown) => error === aborted);
});

test('launch and workspace reads skip authorization while their writes still acquire a nonce', async (t) => {
    const fetcher = t.mock.method(globalThis, 'fetch', async () => handshake());
    const headers = { 'X-User-Id': 'user-1' };
    for (const path of ['/api/launch?task_id=task-1', '/api/workspace?card_id=card-1']) {
        for (const method of [undefined, 'GET', 'get', 'GeT']) {
            assert.deepEqual(await authorizeLegacyGatewayRequest(gateway, path, headers, undefined, method), { headers });
        }
    }
    assert.equal(fetcher.mock.callCount(), 0);
    for (const path of ['/api/launch?task_id=task-1', '/api/workspace?card_id=card-1']) {
        for (const method of ['POST', 'post', 'PoSt']) {
            const result = await authorizeLegacyGatewayRequest(gateway, path, headers, undefined, method);
            assert.equal((result.headers as Record<string, string>).Authorization, `Bearer ${nonce}`);
        }
    }
    assert.equal(fetcher.mock.callCount(), 6);
});

test('usage remains protected when fetch uses its default GET method', async (t) => {
    const fetcher = t.mock.method(globalThis, 'fetch', async () => handshake());
    const result = await authorizeLegacyGatewayRequest(gateway, '/api/usage', {});
    assert.equal((result.headers as Record<string, string>).Authorization, `Bearer ${nonce}`);
    assert.equal(fetcher.mock.callCount(), 1);
});
