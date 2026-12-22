import assert from 'node:assert/strict';
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import test from 'node:test';
import { cleanupRetiredBridgeHooks } from './retired-bridge-hooks.ts';

const old = '"node" "/Applications/Codriver.app/Contents/Resources/bridge/scripts/vibe-hook.mjs" stop claude';
const other = 'node /Users/example/custom/vibe-hook.mjs stop';
function fixture(run: (home: string, put: (path: string, content: string) => string) => void) {
	const home = mkdtempSync(join(tmpdir(), 'bridge cleanup '));
	try {
		run(home, (path, content) => { const file = join(home, path); mkdirSync(dirname(file), { recursive: true }); writeFileSync(file, content); return file; });
	} finally { rmSync(home, { recursive: true, force: true }); }
}

test('absent CLI configs are not created', () => fixture((home) => {
	assert.deepEqual(cleanupRetiredBridgeHooks(home), []);
	assert.equal(existsSync(join(home, '.claude')), false);
}));

test('removes only Bridge commands from mixed Claude and Cursor hooks; backs up and is idempotent', () => fixture((home, put) => {
	const claude = put('.claude/settings.json', JSON.stringify({ permissions: { allow: ['Read'] }, hooks: { Stop: [{ matcher: '*', hooks: [{ type: 'command', command: old }, { type: 'command', command: other }] }] } }));
	const cursor = put('.cursor/hooks.json', JSON.stringify({ version: 1, hooks: { stop: [{ command: old }, { command: '/usr/local/bin/codriver-gateway vibe-hook stop' }] } }));
	const original = readFileSync(claude, 'utf8');
	assert.equal(cleanupRetiredBridgeHooks(home).filter((r) => r.status === 'cleaned').length, 2);
	assert.deepEqual(JSON.parse(readFileSync(claude, 'utf8')), { permissions: { allow: ['Read'] }, hooks: { Stop: [{ matcher: '*', hooks: [{ type: 'command', command: other }] }] } });
	assert.equal(JSON.parse(readFileSync(cursor, 'utf8')).hooks.stop.length, 1);
	assert.equal(readFileSync(claude + '.pre-bridge-retirement.bak', 'utf8'), original);
	assert.deepEqual(cleanupRetiredBridgeHooks(home), []);
}));

test('removes owned Codex block and preserves shared feature and other hooks byte-for-byte', () => fixture((home, put) => {
	const keep = '[features]\ncodex_hooks = true\n[mcp_servers.custom]\ncommand = "example"\n';
	const block = '# >>> vibe-hook (gateai-aicp) >>>\n[[hooks.Stop]]\n[[hooks.Stop.hooks]]\ntype = "command"\ncommand = \'node "/Users/example/My project/gateai_aicp/apps/bridge/scripts/vibe-hook.mjs" stop codex\'\n# <<< vibe-hook (gateai-aicp) <<<\n';
	const path = put('.codex/config.toml', keep + block);
	assert.equal(cleanupRetiredBridgeHooks(home)[0].status, 'cleaned');
	assert.equal(readFileSync(path, 'utf8'), keep);
	assert.deepEqual(cleanupRetiredBridgeHooks(home), []);
}));

test('unowned marked Codex block is preserved', () => fixture((home, put) => {
	const content = '# >>> vibe-hook (gateai-aicp) >>>\n[[hooks.Stop]]\n[[hooks.Stop.hooks]]\ncommand = "node /custom/vibe-hook.mjs"\n# <<< vibe-hook (gateai-aicp) <<<\n';
	const path = put('.codex/config.toml', content);
	cleanupRetiredBridgeHooks(home);
	assert.equal(readFileSync(path, 'utf8'), content);
}));

test('malformed JSON/TOML remain untouched and report errors independently', () => fixture((home, put) => {
	const paths = [put('.claude/settings.json', '{broken'), put('.codex/config.toml', '[broken')];
	assert.equal(cleanupRetiredBridgeHooks(home).filter((r) => r.status === 'error').length, 2);
	assert.equal(readFileSync(paths[0], 'utf8'), '{broken');
	assert.equal(readFileSync(paths[1], 'utf8'), '[broken');
}));

test('backup failure leaves original untouched and is retryable', () => fixture((home, put) => {
	const content = JSON.stringify({ hooks: { stop: [{ command: old }] } });
	const path = put('.cursor/hooks.json', content);
	mkdirSync(path + '.pre-bridge-retirement.bak');
	assert.equal(cleanupRetiredBridgeHooks(home)[0].status, 'error');
	assert.equal(readFileSync(path, 'utf8'), content);
	rmSync(path + '.pre-bridge-retirement.bak', { recursive: true });
	assert.equal(cleanupRetiredBridgeHooks(home)[0].status, 'cleaned');
}));


test('retires hooks from test/local app bundles but preserves unrelated app scripts', () => fixture((home, put) => {
 const commands = [old.replace('Codriver.app', 'Codriver-Test.app'), old.replace('Codriver.app', 'Codriver-Local.app'), old.replace('Codriver.app', 'Other.app')];
 const path = put('.cursor/hooks.json', JSON.stringify({ hooks: { stop: commands.map(command => ({ command })) } }));
 assert.equal(cleanupRetiredBridgeHooks(home)[0].status, 'cleaned');
 assert.deepEqual(JSON.parse(readFileSync(path, 'utf8')).hooks.stop, [{ command: commands[2] }]);
}));

test('cleans Codex rewritten unmarked hook tables, preserves mixed hooks and trusted state', () => fixture((home, put) => {
 const head = '# user comment\n[features]\ncodex_hooks = true\n[hooks]\n';
 const parent = '[[hooks.Stop]]\nmatcher = "*"\n';
 const retired = '[[hooks.Stop.hooks]]\ntype = "command"\ncommand = \'"node" "/Applications/Codriver.app/Contents/Resources/bridge/scripts/vibe-hook.mjs" stop codex\'\n';
 const custom = '[[hooks.Stop.hooks]]\ncommand = "custom-hook"\n';
 const tail = '[hooks.state.custom]\ntrusted_hash = "keep"\n[mcp_servers.custom]\ncommand = "keep-mcp"\n';
 const path = put('.codex/config.toml', head + parent + retired + parent + retired + custom + tail);
 assert.equal(cleanupRetiredBridgeHooks(home)[0]?.status, 'cleaned');
 assert.equal(readFileSync(path, 'utf8'), head + parent + custom + tail);
 assert.deepEqual(cleanupRetiredBridgeHooks(home), []);
}));
