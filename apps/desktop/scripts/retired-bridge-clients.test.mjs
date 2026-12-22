import assert from 'node:assert/strict';
import { build } from 'esbuild';
import { mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { pathToFileURL } from 'node:url';
import test from 'node:test';

const root = resolve(import.meta.dirname, '../../..');
async function client(name, run) {
    const folder = mkdtempSync(join(tmpdir(), 'retired-bridge-client-'));
    const out = join(folder, 'client.mjs');
    try {
        await build({ entryPoints: [join(root, 'apps/frontend/src/api', name)], outfile: out, bundle: true, platform: 'node', format: 'esm', plugins: [{ name: 'cloud-boundary', setup(b) {
            b.onResolve({ filter: /^\.\/topicApi$/ }, () => ({ path: 'cloud', namespace: 'mock' }));
            b.onLoad({ filter: /.*/, namespace: 'mock' }, () => ({ contents: 'export const topicApi = {};', loader: 'js' }));
        } }] });
        await run(await import(pathToFileURL(out).href));
    } finally { rmSync(folder, { recursive: true, force: true }); }
}

test('legacy Topic clients reject without touching cloud, fetch or stale desktop credentials', async () => {
    const originalFetch = globalThis.fetch;
    const originalWindow = globalThis.window;
    globalThis.window = { aicpDesktop: { isDesktop: true, bridgeBaseUrl: 'http://127.0.0.1:38283', bridgeToken: 'obsolete' } };
    let calls = 0;
    globalThis.fetch = async () => { calls++; throw Error('network must not be used'); };
    try { await client('bridgeClient.ts', async c => {
        assert.equal(c.isBridgeAvailable(), false);
        assert.equal(c.getBridgeConn(), null);
        await assert.rejects(c.probeProviders(), /已下线/);
        await assert.rejects(c.bridgeJson('/v1/dev/status'), /已下线/);
        assert.equal(calls, 0);
    }); } finally { globalThis.fetch = originalFetch; globalThis.window = originalWindow; }
});

test('retired Vibe does not fetch, open sockets or retry', async () => {
    const fetch = globalThis.fetch, ws = globalThis.WebSocket;
    let calls = 0;
    globalThis.fetch = async () => { calls++; throw Error('unexpected fetch'); };
    globalThis.WebSocket = class { constructor() { calls++; throw Error('unexpected socket'); } };
    try { await client('vibeLiveClient.ts', async c => {
        assert.equal(c.vibeAvailable(), false);
        await assert.rejects(c.fetchSnapshot(), /已下线/);
        await assert.rejects(c.decideApproval('old', 'allow'), /已下线/);
        await assert.rejects(c.setAutoApprove(true), /已下线/);
        const states = []; c.connectVibeWs(() => assert.fail('event'), s => states.push(s))();
        assert.deepEqual(states, [false]); assert.equal(calls, 0);
    }); } finally { globalThis.fetch = fetch; globalThis.WebSocket = ws; }
});
