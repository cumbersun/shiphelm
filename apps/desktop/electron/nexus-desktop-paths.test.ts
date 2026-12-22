import test from 'node:test';
import assert from 'node:assert/strict';
import {
	mkdtempSync,
	mkdirSync,
	rmSync,
	writeFileSync,
	readFileSync,
	existsSync,
} from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import {
	findPluginRootInExtractDir,
	hasClaudeDesktopNexusSkills,
	installClaudeCodeNexusPlugin,
	NEXUS_DESKTOP_SKILLS_BUNDLE,
	normalizeClaudeCodeMcpServerCfg,
	readPluginVersion,
	resolveClaudeDesktopConfigPaths,
	resolveClaudeDesktopSessionBases,
	stageNexusIntoClaudeDesktop,
} from './nexus-claude-desktop.ts';

function tempHome(): string {
	return mkdtempSync(join(tmpdir(), 'nexus-desktop-paths-'));
}

function writePluginBundle(root: string, version = '1.2.3'): void {
	mkdirSync(join(root, '.claude-plugin'), { recursive: true });
	writeFileSync(join(root, '.claude-plugin', 'plugin.json'), JSON.stringify({
		name: 'nexus',
		version,
		supportedAgents: ['claude-code', 'cursor', 'codex'],
	}));
	for (const skill of ['wiki', 'query', 'ingest']) {
		const dir = join(root, 'skills', skill);
		mkdirSync(dir, { recursive: true });
		writeFileSync(join(dir, 'SKILL.md'), `# ${skill}\n`);
	}
}

test('returns empty when no Claude Desktop profile exists', () => {
	const home = tempHome();
	try {
		assert.deepEqual(resolveClaudeDesktopConfigPaths(home, 'darwin', {}), []);
		assert.deepEqual(resolveClaudeDesktopSessionBases(home, 'darwin', {}), []);
	} finally {
		rmSync(home, { recursive: true, force: true });
	}
});

test('picks Claude-3p when that profile directory exists', () => {
	const home = tempHome();
	try {
		const root = join(home, 'Library', 'Application Support', 'Claude-3p');
		mkdirSync(root, { recursive: true });
		const paths = resolveClaudeDesktopConfigPaths(home, 'darwin', {});
		assert.deepEqual(paths, [join(root, 'claude_desktop_config.json')]);
	} finally {
		rmSync(home, { recursive: true, force: true });
	}
});

test('session bases ensure creates local-agent-mode-sessions under existing profile', () => {
	const home = tempHome();
	try {
		const root = join(home, 'Library', 'Application Support', 'Claude-3p');
		mkdirSync(root, { recursive: true });
		const without = resolveClaudeDesktopSessionBases(home, 'darwin', {}, existsSync, { ensure: false });
		assert.deepEqual(without, []);
		const withEnsure = resolveClaudeDesktopSessionBases(home, 'darwin', {}, existsSync, { ensure: true });
		const expected = join(root, 'local-agent-mode-sessions');
		assert.deepEqual(withEnsure, [expected]);
		assert.equal(existsSync(expected), true);
	} finally {
		rmSync(home, { recursive: true, force: true });
	}
});

test('uses LOCALAPPDATA on win32', () => {
	const home = tempHome();
	try {
		const local = join(home, 'Local');
		const root = join(local, 'Claude-3p');
		mkdirSync(root, { recursive: true });
		const paths = resolveClaudeDesktopConfigPaths(home, 'win32', {
			LOCALAPPDATA: local,
			APPDATA: join(home, 'Roaming'),
		});
		assert.deepEqual(paths, [join(root, 'claude_desktop_config.json')]);
	} finally {
		rmSync(home, { recursive: true, force: true });
	}
});

test('stageNexusIntoClaudeDesktop creates dedicated 3p skills bundle', () => {
	const home = tempHome();
	try {
		const pluginRoot = join(home, 'plugin-src');
		writePluginBundle(pluginRoot, '9.9.9');

		const profile = join(home, 'Library', 'Application Support', 'Claude-3p');
		mkdirSync(profile, { recursive: true });

		const result = stageNexusIntoClaudeDesktop({
			home,
			platform: 'darwin',
			env: {},
			pluginRoot,
		});
		assert.equal(result.dedicatedBundles, 1);
		assert.equal(result.dedicatedBundlePaths.length, 1);
		assert.ok(result.skillNames.includes('wiki'));
		const dedicated = join(
			profile,
			'local-agent-mode-sessions',
			'skills-plugin',
			NEXUS_DESKTOP_SKILLS_BUNDLE.tenant,
			NEXUS_DESKTOP_SKILLS_BUNDLE.account,
			'skills',
			'wiki',
			'SKILL.md',
		);
		assert.equal(existsSync(dedicated), true);
		assert.equal(hasClaudeDesktopNexusSkills(home, 'darwin', {}), true);
	} finally {
		rmSync(home, { recursive: true, force: true });
	}
});

test('stageNexusIntoClaudeDesktop also injects into existing anthropic-style bundles', () => {
	const home = tempHome();
	try {
		const pluginRoot = join(home, 'plugin-src');
		writePluginBundle(pluginRoot);

		const account = join(
			home,
			'Library',
			'Application Support',
			'Claude-3p',
			'local-agent-mode-sessions',
			'skills-plugin',
			'tenant',
			'account',
		);
		mkdirSync(join(account, '.claude-plugin'), { recursive: true });
		writeFileSync(join(account, '.claude-plugin', 'plugin.json'), JSON.stringify({
			name: 'anthropic-skills',
			version: '1.0.0',
		}));
		// Simulate Desktop's enabled-skills registry (files alone are not enough).
		writeFileSync(join(account, 'manifest.json'), JSON.stringify({
			lastUpdated: Date.now(),
			skills: [
				{
					skillId: 'bundled:docx',
					name: 'docx',
					description: 'Word docs',
					creatorType: 'anthropic',
					enabled: true,
				},
			],
		}));
		mkdirSync(join(account, 'skills'), { recursive: true });

		const result = stageNexusIntoClaudeDesktop({
			home,
			platform: 'darwin',
			env: {},
			pluginRoot,
		});
		// dedicated + existing anthropic bundle
		assert.ok(result.skillsBundles >= 2);
		assert.equal(result.verified, true);
		assert.equal(existsSync(join(account, 'skills', 'query', 'SKILL.md')), true);
		const manifest = JSON.parse(readFileSync(join(account, 'manifest.json'), 'utf8')) as {
			skills: Array<{
				name: string;
				skillId: string;
				enabled: boolean;
				pluginId?: string;
				marketplaceId?: string;
			}>;
			plugins: Array<{ id: string; name: string; marketplaceId: string; installationPreference: string }>;
		};
		const names = manifest.skills.map((s) => s.name);
		assert.ok(names.includes('docx'), 'preserves anthropic skills');
		assert.ok(names.includes('wiki'));
		assert.ok(names.includes('query'));
		assert.ok(names.includes('ingest'));
		const wiki = manifest.skills.find((s) => s.name === 'wiki');
		assert.equal(wiki?.enabled, true);
		assert.equal(wiki?.skillId, 'codriver:nexus:wiki');
		assert.equal(wiki?.pluginId, 'plugin_nexus');
		assert.equal(wiki?.marketplaceId, 'marketplace_aimarkt');
		const pluginEntry = manifest.plugins.find((p) => p.id === 'plugin_nexus');
		assert.equal(pluginEntry?.name, 'nexus');
		assert.equal(pluginEntry?.marketplaceId, 'marketplace_aimarkt');
		assert.equal(pluginEntry?.installationPreference, 'available');
	} finally {
		rmSync(home, { recursive: true, force: true });
	}
});

test('stageNexusIntoClaudeDesktop writes enabled manifest on dedicated bundle', () => {
	const home = tempHome();
	try {
		const pluginRoot = join(home, 'plugin-src');
		writePluginBundle(pluginRoot, '3.0.0');
		const profile = join(home, 'Library', 'Application Support', 'Claude-3p');
		mkdirSync(profile, { recursive: true });

		const result = stageNexusIntoClaudeDesktop({
			home,
			platform: 'darwin',
			env: {},
			pluginRoot,
		});
		assert.equal(result.verified, true);
		const dedicated = result.dedicatedBundlePaths[0];
		assert.ok(dedicated);
		const manifest = JSON.parse(readFileSync(join(dedicated, 'manifest.json'), 'utf8')) as {
			skills: Array<{ name: string; enabled: boolean; pluginId?: string; marketplaceId?: string }>;
			plugins: Array<{ id: string; name: string; marketplaceId: string; installationPreference: string }>;
		};
		assert.deepEqual(
			manifest.skills.map((s) => s.name).sort(),
			['ingest', 'query', 'wiki'],
		);
		assert.ok(manifest.skills.every((s) => s.enabled === true));
		assert.ok(manifest.skills.every((s) => s.pluginId === 'plugin_nexus'));
		assert.ok(manifest.skills.every((s) => s.marketplaceId === 'marketplace_aimarkt'));
		const pluginEntry = manifest.plugins.find((p) => p.id === 'plugin_nexus');
		assert.equal(pluginEntry?.name, 'nexus');
		assert.equal(pluginEntry?.marketplaceId, 'marketplace_aimarkt');
		assert.equal(pluginEntry?.installationPreference, 'available');
	} finally {
		rmSync(home, { recursive: true, force: true });
	}
});

test('installClaudeCodeNexusPlugin registers installed_plugins.json', () => {
	const home = tempHome();
	try {
		const pluginRoot = join(home, 'plugin-src');
		writePluginBundle(pluginRoot, '2.0.0');
		const result = installClaudeCodeNexusPlugin(pluginRoot, '2.0.0', home);
		assert.equal(existsSync(join(result.installPath, 'skills', 'wiki', 'SKILL.md')), true);
		const registry = JSON.parse(readFileSync(result.installedPluginsPath, 'utf8')) as {
			plugins: Record<string, Array<{ version: string; installPath: string }>>;
		};
		const entries = registry.plugins['nexus@aimarkt-marketplace'];
		assert.ok(Array.isArray(entries));
		assert.equal(entries[0].version, '2.0.0');
		assert.equal(entries[0].installPath, result.installPath);
		const manifest = JSON.parse(readFileSync(result.manifestPath, 'utf8')) as Record<string, unknown>;
		assert.equal(manifest.name, 'nexus');
		assert.equal(manifest.version, '2.0.0');
		assert.equal('supportedAgents' in manifest, false);
		const settings = JSON.parse(readFileSync(result.settingsPath, 'utf8')) as {
			enabledPlugins: Record<string, boolean>;
			extraKnownMarketplaces: Record<string, unknown>;
		};
		assert.equal(settings.enabledPlugins['nexus@aimarkt-marketplace'], true);
		assert.ok(settings.extraKnownMarketplaces['aimarkt-marketplace']);
	} finally {
		rmSync(home, { recursive: true, force: true });
	}
});

test('normalizeClaudeCodeMcpServerCfg maps streamable-http transport to Claude type=http', () => {
	const headers = { Authorization: 'Bearer secret', 'x-api-key': 'key' };
	const normalized = normalizeClaudeCodeMcpServerCfg({
		url: 'https://nexus.example/mcp',
		transport: 'streamable-http',
		headers,
	});
	assert.deepEqual(normalized, {
		url: 'https://nexus.example/mcp',
		type: 'http',
		headers,
	});
});

test('findPluginRootInExtractDir locates nested plugin', () => {
	const home = tempHome();
	try {
		const nested = join(home, 'extract', 'pkg', 'nexus-plugin');
		writePluginBundle(nested, '1.0.1');
		assert.equal(findPluginRootInExtractDir(join(home, 'extract')), nested);
		assert.equal(readPluginVersion(nested), '1.0.1');
	} finally {
		rmSync(home, { recursive: true, force: true });
	}
});
