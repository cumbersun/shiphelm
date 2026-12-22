import test from 'node:test';
import assert from 'node:assert/strict';
import {
	existsSync,
	mkdtempSync,
	mkdirSync,
	readFileSync,
	rmSync,
	writeFileSync,
} from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import {
	detectChatGPTHost,
	detectCodexHost,
	detectCursorHost,
	ensureCodexAimarktMarketplaceManifest,
	ensureCodexLocalMarketplaceManifest,
	ensureCodexNexusPluginToml,
	installCodexNexusPlugin,
	installCursorNexusPlugin,
	summarizeNexusPluginHostInstallResults,
} from './nexus-plugin-hosts.ts';

function tempHome(): string {
	return mkdtempSync(join(tmpdir(), 'nexus-plugin-hosts-'));
}

function writePluginBundle(root: string, version = '1.2.3', codexVersion = version): void {
	mkdirSync(join(root, '.claude-plugin'), { recursive: true });
	mkdirSync(join(root, '.codex-plugin'), { recursive: true });
	mkdirSync(join(root, 'skills', 'wiki'), { recursive: true });
	mkdirSync(join(root, 'commands'), { recursive: true });
	mkdirSync(join(root, 'hooks'), { recursive: true });
	writeFileSync(join(root, '.claude-plugin', 'plugin.json'), JSON.stringify({ name: 'nexus', version }));
	writeFileSync(join(root, '.codex-plugin', 'plugin.json'), JSON.stringify({
		name: 'nexus',
		version: codexVersion,
	}));
	writeFileSync(join(root, 'skills', 'wiki', 'SKILL.md'), '# wiki\n');
	writeFileSync(join(root, 'commands', 'demo.md'), '# demo\n');
	writeFileSync(join(root, 'hooks', 'claude-hooks.json'), '{}\n');
	writeFileSync(join(root, 'hooks', 'codex-hooks.json'), '{}\n');
	writeFileSync(join(root, 'hooks', 'cursor-hooks.json'), '{}\n');
}

test('ensureCodexNexusPluginToml appends marketplace and plugin tables', () => {
	const next = ensureCodexNexusPluginToml('', '2026-01-02T03:04:05Z');
	assert.match(next, /\[marketplaces\.aimarkt-marketplace\]/);
	assert.match(next, /source_type = "git"/);
	assert.match(next, /source = "https:\/\/aimarkt\.fulltrust\.link\/marketplace\.git"/);
	assert.match(next, /\[plugins\."nexus@aimarkt-marketplace"\]/);
	assert.match(next, /enabled = true/);
});

test('ensureCodexNexusPluginToml forces enabled=true on existing plugin table', () => {
	const src = [
		'[plugins."nexus@aimarkt-marketplace"]',
		'enabled = false',
		'extra = 1',
		'',
		'[other]',
		'x = 1',
	].join('\n');
	const next = ensureCodexNexusPluginToml(src);
	assert.match(next, /enabled = true/);
	assert.doesNotMatch(next, /enabled = false/);
	assert.match(next, /extra = 1/);
	assert.match(next, /\[other\]/);
});

test('ensureCodexNexusPluginToml migrates legacy nexus-web-download marketplace', () => {
	const src = [
		'[marketplaces.aimarkt-marketplace]',
		'source_type = "local"',
		'source = "nexus-web-download"',
		'',
		'[plugins."nexus@aimarkt-marketplace"]',
		'enabled = true',
	].join('\n');
	const next = ensureCodexNexusPluginToml(src);
	assert.match(next, /source_type = "git"/);
	assert.match(next, /source = "https:\/\/aimarkt\.fulltrust\.link\/marketplace\.git"/);
	assert.doesNotMatch(next, /nexus-web-download/);
});

test('installCodexNexusPlugin copies cache and enables config', () => {
	const home = tempHome();
	const pluginRoot = join(home, 'plugin-src');
	try {
		writePluginBundle(pluginRoot, '9.9.9', '9.9.9+codex.1');
		const legacyPath = join(
			home,
			'.codex',
			'plugins',
			'cache',
			'aimarkt-marketplace',
			'nexus',
			'9.9.9',
		);
		mkdirSync(join(legacyPath, '.codex-plugin'), { recursive: true });
		writeFileSync(join(legacyPath, '.codex-plugin', 'plugin.json'), JSON.stringify({
			name: 'nexus',
			version: '9.9.9+codex.1',
		}));
		const result = installCodexNexusPlugin(pluginRoot, '9.9.9', {
			home,
			sha256: 'abc123',
		});
		assert.equal(
			result.installPath,
			join(home, '.codex', 'plugins', 'cache', 'aimarkt-marketplace', 'nexus', '9.9.9+codex.1'),
		);
		assert.equal(result.version, '9.9.9+codex.1');
		assert.equal(result.manifestVerified, true);
		assert.equal(existsSync(legacyPath), false);
		assert.ok(existsSync(join(result.installPath, 'skills', 'wiki', 'SKILL.md')));
		assert.ok(existsSync(join(result.installPath, '.nexus-install.json')));
		const cfg = readFileSync(result.configPath, 'utf8');
		assert.match(cfg, /\[plugins\."nexus@aimarkt-marketplace"\]/);
		assert.match(cfg, /enabled = true/);
		assert.equal(
			result.aimarktMarketplaceManifestPath,
			join(home, '.agents', 'plugins', 'marketplace.json'),
		);
		const aimarktManifest = JSON.parse(readFileSync(result.aimarktMarketplaceManifestPath, 'utf8')) as {
			name: string;
			plugins: Array<{ name: string; source: { path: string } }>;
		};
		const nexusEntry = aimarktManifest.plugins.find((plugin) => plugin.name === 'nexus');
		assert.equal(aimarktManifest.name, 'aimarkt-marketplace');
		assert.deepEqual(nexusEntry?.source, {
			source: 'local',
			path: './.codex/plugins/cache/aimarkt-marketplace/nexus/9.9.9+codex.1',
		});
	} finally {
		rmSync(home, { recursive: true, force: true });
	}
});

test('ensureCodexAimarktMarketplaceManifest preserves existing plugins and upserts nexus', () => {
	const home = tempHome();
	try {
		const manifestDir = join(home, '.agents', 'plugins');
		mkdirSync(manifestDir, { recursive: true });
		writeFileSync(join(manifestDir, 'marketplace.json'), JSON.stringify({
			name: 'aimarkt-marketplace',
			interface: { displayName: 'AIMarkt 插件市场' },
			plugins: [{
				name: 'ray',
				source: { source: 'local', path: './.codex/plugins/ray' },
				policy: { installation: 'AVAILABLE', authentication: 'ON_INSTALL' },
				category: 'Productivity',
			}],
		}));
		const installPath = join(home, '.codex', 'plugins', 'cache', 'aimarkt-marketplace', 'nexus', '1.0.3');
		const manifestPath = ensureCodexAimarktMarketplaceManifest(home, installPath);
		const manifest = JSON.parse(readFileSync(manifestPath, 'utf8')) as {
			name: string;
			plugins: Array<{ name: string; source: { path: string } }>;
		};
		assert.equal(manifest.name, 'aimarkt-marketplace');
		assert.deepEqual(manifest.plugins.map((plugin) => plugin.name), ['ray', 'nexus']);
		assert.deepEqual(manifest.plugins.find((plugin) => plugin.name === 'nexus')?.source, {
			source: 'local',
			path: './.codex/plugins/cache/aimarkt-marketplace/nexus/1.0.3',
		});
	} finally {
		rmSync(home, { recursive: true, force: true });
	}
});

test('ensureCodexLocalMarketplaceManifest repairs legacy local plugin root', () => {
	const home = tempHome();
	const codexHome = join(home, '.codex');
	try {
		const cavemanManifest = join(codexHome, 'plugins', 'caveman', '.codex-plugin');
		mkdirSync(cavemanManifest, { recursive: true });
		writeFileSync(join(cavemanManifest, 'plugin.json'), JSON.stringify({
			name: 'caveman',
			version: '1.0.0',
		}));
		const config = [
			'[marketplaces.local]',
			'source_type = "local"',
			`source = "${join(codexHome, 'plugins')}"`,
		].join('\n');
		const manifestPath = ensureCodexLocalMarketplaceManifest(config, codexHome);
		assert.ok(manifestPath);
		const manifest = JSON.parse(readFileSync(manifestPath, 'utf8')) as {
			name: string;
			plugins: Array<{ name: string; source: { path: string } }>;
		};
		assert.equal(manifest.name, 'local');
		assert.deepEqual(manifest.plugins, [{
			name: 'caveman',
			source: { source: 'local', path: './caveman' },
			policy: { installation: 'AVAILABLE', authentication: 'ON_USE' },
			category: 'Developer Tools',
		}]);
	} finally {
		rmSync(home, { recursive: true, force: true });
	}
});

test('installCursorNexusPlugin strips claude/codex-only artifacts', () => {
	const home = tempHome();
	const pluginRoot = join(home, 'plugin-src');
	try {
		writePluginBundle(pluginRoot);
		// legacy path should be removed
		mkdirSync(join(home, '.cursor', 'plugins', 'nexus'), { recursive: true });
		writeFileSync(join(home, '.cursor', 'plugins', 'nexus', 'stale.txt'), 'x');

		const result = installCursorNexusPlugin(pluginRoot, {
			home,
			sha256: 'def456',
		});
		assert.equal(result.installPath, join(home, '.cursor', 'plugins', 'local', 'nexus'));
		assert.ok(existsSync(join(result.installPath, 'skills', 'wiki', 'SKILL.md')));
		assert.ok(existsSync(join(result.installPath, 'hooks', 'cursor-hooks.json')));
		assert.ok(existsSync(join(result.installPath, '.nexus-install.json')));
		assert.equal(existsSync(join(result.installPath, '.claude-plugin')), false);
		assert.equal(existsSync(join(result.installPath, '.codex-plugin')), false);
		assert.equal(existsSync(join(result.installPath, 'commands')), false);
		assert.equal(existsSync(join(result.installPath, 'hooks', 'claude-hooks.json')), false);
		assert.equal(existsSync(join(result.installPath, 'hooks', 'codex-hooks.json')), false);
		assert.equal(existsSync(join(home, '.cursor', 'plugins', 'nexus')), false);
	} finally {
		rmSync(home, { recursive: true, force: true });
	}
});

test('detectCodexHost / detectCursorHost respect filesystem signals', () => {
	const home = tempHome();
	try {
		assert.equal(detectCodexHost(home, {}, () => false, () => false), false);
		assert.equal(detectCursorHost(home, () => false, () => false), false);

		mkdirSync(join(home, '.codex'), { recursive: true });
		writeFileSync(join(home, '.codex', 'config.toml'), '');
		assert.equal(detectCodexHost(home, {}, existsSync, () => false), true);

		mkdirSync(join(home, '.cursor'), { recursive: true });
		assert.equal(detectCursorHost(home, existsSync, () => false), true);
	} finally {
		rmSync(home, { recursive: true, force: true });
	}
});

test('detectCodexHost accepts ChatGPT.app and Codex.app bundles', () => {
	const home = tempHome();
	const existsInTempHome = (path: string) => path.startsWith(home) && existsSync(path);
	try {
		// Simulated ~/Applications/ChatGPT.app (renamed Codex desktop)
		mkdirSync(join(home, 'Applications', 'ChatGPT.app'), { recursive: true });
		assert.equal(detectCodexHost(home, {}, existsInTempHome, () => false), true);
		assert.equal(detectChatGPTHost(home, existsInTempHome), true);

		rmSync(join(home, 'Applications', 'ChatGPT.app'), { recursive: true, force: true });
		assert.equal(detectCodexHost(home, {}, existsInTempHome, () => false), false);
		assert.equal(detectChatGPTHost(home, existsInTempHome), false);

		mkdirSync(join(home, 'Applications', 'Codex.app'), { recursive: true });
		assert.equal(detectCodexHost(home, {}, existsInTempHome, () => false), true);
	} finally {
		rmSync(home, { recursive: true, force: true });
	}
});

test('summarizeNexusPluginHostInstallResults counts installed skipped and failed hosts', () => {
	const result = summarizeNexusPluginHostInstallResults([
		{
			host: 'claude-code',
			status: 'installed',
			detected: true,
			version: '1.0.3',
			verified: true,
		},
		{
			host: 'chatgpt',
			status: 'installed',
			detected: false,
			version: '1.0.3',
			verified: true,
			details: { sharedCodexConfig: true },
		},
		{
			host: 'codex',
			status: 'skipped',
			detected: false,
			version: '1.0.3',
		},
		{
			host: 'cursor',
			status: 'failed',
			detected: true,
			version: '1.0.3',
			error: 'permission denied',
		},
	]);

	assert.deepEqual(
		{
			total: result.total,
			installed: result.installed,
			skipped: result.skipped,
			failed: result.failed,
		},
		{ total: 4, installed: 2, skipped: 1, failed: 1 },
	);
	assert.equal(result.results[3].error, 'permission denied');
});
