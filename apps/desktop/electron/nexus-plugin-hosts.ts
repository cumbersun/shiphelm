/**
 * Per-agent Nexus plugin install (Codex / Cursor), ported from install-plugin.sh.
 * Claude Code + Desktop stay in nexus-claude-desktop.ts.
 */
import {
	cpSync,
	existsSync,
	mkdirSync,
	readdirSync,
	readFileSync,
	rmSync,
	statSync,
	writeFileSync,
} from 'node:fs';
import { homedir } from 'node:os';
import { join, relative } from 'node:path';

export type FsExists = (path: string) => boolean;

export interface InstallCodexPluginResult {
	installPath: string;
	version: string;
	configPath: string;
	manifestPath: string;
	manifestVerified: boolean;
	localMarketplaceManifestPath: string | null;
	aimarktMarketplaceManifestPath: string;
	alreadyInstalled: boolean;
}

export interface InstallCursorPluginResult {
	installPath: string;
	alreadyInstalled: boolean;
}

export type NexusPluginHost = 'claude-code' | 'claude-desktop' | 'codex' | 'chatgpt' | 'cursor';

export type NexusPluginHostInstallStatus = 'installed' | 'skipped' | 'failed';

export interface NexusPluginHostInstallResult {
	host: NexusPluginHost;
	status: NexusPluginHostInstallStatus;
	detected: boolean;
	version: string;
	installPath?: string;
	alreadyInstalled?: boolean;
	verified?: boolean;
	error?: string;
	details?: Record<string, string | number | boolean | null>;
}

export interface NexusPluginHostInstallSummary {
	total: number;
	installed: number;
	skipped: number;
	failed: number;
	results: NexusPluginHostInstallResult[];
}

export function summarizeNexusPluginHostInstallResults(
	results: readonly NexusPluginHostInstallResult[],
): NexusPluginHostInstallSummary {
	return {
		total: results.length,
		installed: results.filter((result) => result.status === 'installed').length,
		skipped: results.filter((result) => result.status === 'skipped').length,
		failed: results.filter((result) => result.status === 'failed').length,
		results: [...results],
	};
}

function copyDirContents(src: string, dest: string): void {
	if (src === dest) return;
	try {
		if (existsSync(src) && existsSync(dest) && statSync(src).ino === statSync(dest).ino) {
			return;
		}
	} catch {
		/* fall through */
	}
	rmSync(dest, { recursive: true, force: true });
	mkdirSync(dest, { recursive: true });
	cpSync(src, dest, { recursive: true });
}

function writeInstallMarker(dest: string, sha256?: string | null): void {
	if (!sha256) return;
	writeFileSync(join(dest, '.nexus-install.json'), `${JSON.stringify({ sha256 }, null, 2)}\n`, {
		mode: 0o600,
	});
}

/**
 * Ensure Codex marketplace + plugin enable tables exist (surgical append / enable).
 * Mirrors install-plugin.sh `ensure_codex_config`.
 */
export function ensureCodexNexusPluginToml(
	src: string,
	nowIso = new Date().toISOString().replace(/\.\d{3}Z$/, 'Z'),
): string {
	let text = migrateLegacyAimarktMarketplace(src.replace(/\s*$/, ''));
	const marketplaceHeader = '[marketplaces.aimarkt-marketplace]';
	if (!text.includes(marketplaceHeader)) {
		const block = [
			'',
			marketplaceHeader,
			`last_updated = "${nowIso}"`,
			'source_type = "git"',
			'source = "https://aimarkt.fulltrust.link/marketplace.git"',
		].join('\n');
		text = text ? `${text}\n${block}` : block.trimStart();
	}

	const pluginHeader = '[plugins."nexus@aimarkt-marketplace"]';
	if (!text.includes(pluginHeader)) {
		const block = ['', pluginHeader, 'enabled = true'].join('\n');
		text = `${text.replace(/\s*$/, '')}\n${block}`;
		return finalizeToml(text);
	}

	// Force enabled = true inside the existing plugin table (first match).
	const lines = text.split('\n');
	const headerIdx = lines.findIndex((line) => line.trim() === pluginHeader);
	if (headerIdx < 0) return finalizeToml(text);

	let end = lines.length;
	for (let i = headerIdx + 1; i < lines.length; i++) {
		if (/^\s*\[/.test(lines[i])) {
			end = i;
			break;
		}
	}

	let sawEnabled = false;
	for (let i = headerIdx + 1; i < end; i++) {
		if (/^\s*enabled\s*=/.test(lines[i])) {
			lines[i] = 'enabled = true';
			sawEnabled = true;
		}
	}
	if (!sawEnabled) {
		lines.splice(headerIdx + 1, 0, 'enabled = true');
	}
	return finalizeToml(lines.join('\n'));
}

function finalizeToml(src: string): string {
	return `${src.replace(/\s*$/, '')}\n`;
}

function migrateLegacyAimarktMarketplace(src: string): string {
	const header = '[marketplaces.aimarkt-marketplace]';
	if (readTomlStringFromTable(src, header, 'source_type') !== 'local') return src;
	if (readTomlStringFromTable(src, header, 'source') !== 'nexus-web-download') return src;

	const lines = src.split(/\r?\n/);
	const start = lines.findIndex((line) => line.trim() === header);
	if (start < 0) return src;
	for (let i = start + 1; i < lines.length; i++) {
		if (/^\s*\[/.test(lines[i])) break;
		if (/^\s*source_type\s*=/.test(lines[i])) lines[i] = 'source_type = "git"';
		if (/^\s*source\s*=/.test(lines[i])) {
			lines[i] = 'source = "https://aimarkt.fulltrust.link/marketplace.git"';
		}
	}
	return lines.join('\n');
}

function readText(path: string): string {
	try {
		return readFileSync(path, 'utf8');
	} catch {
		return '';
	}
}

function readJsonObject(path: string): Record<string, unknown> | null {
	try {
		const parsed = JSON.parse(readFileSync(path, 'utf8')) as unknown;
		return parsed && typeof parsed === 'object' ? parsed as Record<string, unknown> : null;
	} catch {
		return null;
	}
}

function readTomlStringFromTable(src: string, tableHeader: string, key: string): string | null {
	const lines = src.split(/\r?\n/);
	const start = lines.findIndex((line) => line.trim() === tableHeader);
	if (start < 0) return null;
	for (let i = start + 1; i < lines.length; i++) {
		if (/^\s*\[/.test(lines[i])) break;
		const match = lines[i].match(new RegExp(`^\\s*${key}\\s*=\\s*"([^"]*)"\\s*$`));
		if (match) return match[1];
	}
	return null;
}

/** Repair the legacy `local = $CODEX_HOME/plugins` marketplace when present. */
export function ensureCodexLocalMarketplaceManifest(
	configText: string,
	codexHome: string,
): string | null {
	const localRoot = join(codexHome, 'plugins');
	const header = '[marketplaces.local]';
	if (readTomlStringFromTable(configText, header, 'source_type') !== 'local') return null;
	if (readTomlStringFromTable(configText, header, 'source') !== localRoot) return null;

	const manifestPath = join(localRoot, '.agents', 'plugins', 'marketplace.json');
	const existing = readJsonObject(manifestPath);
	if (existing && typeof existing.name === 'string' && Array.isArray(existing.plugins)) {
		return manifestPath;
	}

	const plugins: Array<Record<string, unknown>> = [];
	let entries: Array<{ isDirectory(): boolean; name: string }> = [];
	try {
		entries = readdirSync(localRoot, { withFileTypes: true });
	} catch {
		entries = [];
	}
	for (const entry of entries) {
		if (!entry.isDirectory() || entry.name.startsWith('.') || entry.name === 'cache') continue;
		const pluginManifest = readJsonObject(join(localRoot, entry.name, '.codex-plugin', 'plugin.json'));
		const name = typeof pluginManifest?.name === 'string' ? pluginManifest.name : '';
		if (!name) continue;
		plugins.push({
			name,
			source: { source: 'local', path: `./${entry.name}` },
			policy: { installation: 'AVAILABLE', authentication: 'ON_USE' },
			category: 'Developer Tools',
		});
	}

	mkdirSync(join(localRoot, '.agents', 'plugins'), { recursive: true });
	writeFileSync(manifestPath, `${JSON.stringify({
		name: 'local',
		interface: { displayName: 'Local' },
		plugins,
	}, null, 2)}\n`, { mode: 0o600 });
	return manifestPath;
}

function localSourcePath(root: string, target: string): string {
	const rel = relative(root, target).replace(/\\/g, '/');
	if (!rel || rel.startsWith('..')) return target;
	return rel.startsWith('./') ? rel : `./${rel}`;
}

export function ensureCodexAimarktMarketplaceManifest(
	home: string,
	installPath: string,
): string {
	const manifestPath = join(home, '.agents', 'plugins', 'marketplace.json');
	const existing = readJsonObject(manifestPath);
	const existingPlugins = Array.isArray(existing?.plugins)
		? existing.plugins.filter((plugin): plugin is Record<string, unknown> => (
			!!plugin
			&& typeof plugin === 'object'
			&& (plugin as Record<string, unknown>).name !== 'nexus'
		))
		: [];
	const sourcePath = localSourcePath(home, installPath);
	const plugins = [
		...existingPlugins,
		{
			name: 'nexus',
			source: { source: 'local', path: sourcePath },
			policy: { installation: 'AVAILABLE', authentication: 'ON_USE' },
			category: 'Productivity',
		},
	];

	mkdirSync(join(home, '.agents', 'plugins'), { recursive: true });
	writeFileSync(manifestPath, `${JSON.stringify({
		name: 'aimarkt-marketplace',
		interface: existing && typeof existing.interface === 'object'
			? existing.interface
			: { displayName: 'AIMarkt 插件市场' },
		plugins,
	}, null, 2)}\n`, { mode: 0o600 });
	return manifestPath;
}

/**
 * Install Nexus plugin into Codex plugin cache and enable it in config.toml.
 *
 * Dest: `$CODEX_HOME/plugins/cache/aimarkt-marketplace/nexus/<version>`
 * (default CODEX_HOME = ~/.codex)
 */
export function installCodexNexusPlugin(
	pluginRoot: string,
	version: string,
	opts?: {
		home?: string;
		codexHome?: string;
		sha256?: string | null;
		env?: NodeJS.ProcessEnv;
	},
): InstallCodexPluginResult {
	const home = opts?.home ?? homedir();
	const env = opts?.env ?? process.env;
	const codexHome = opts?.codexHome
		?? (typeof env.CODEX_HOME === 'string' && env.CODEX_HOME.trim()
			? env.CODEX_HOME.trim()
			: join(home, '.codex'));
	const sourceManifest = readJsonObject(join(pluginRoot, '.codex-plugin', 'plugin.json'));
	const codexVersion = typeof sourceManifest?.version === 'string' && sourceManifest.version.trim()
		? sourceManifest.version.trim()
		: version;
	if (sourceManifest?.name !== 'nexus' || !codexVersion) {
		throw new Error(`Codex plugin manifest missing required nexus name/version: ${pluginRoot}`);
	}
	const installPath = join(codexHome, 'plugins', 'cache', 'aimarkt-marketplace', 'nexus', codexVersion);
	const legacyVersionPath = join(codexHome, 'plugins', 'cache', 'aimarkt-marketplace', 'nexus', version);
	const configPath = join(codexHome, 'config.toml');
	const alreadyInstalled = pluginRoot === installPath;

	copyDirContents(pluginRoot, installPath);
	const manifestPath = join(installPath, '.codex-plugin', 'plugin.json');
	const installedManifest = readJsonObject(manifestPath);
	const manifestVerified = installedManifest?.name === 'nexus'
		&& installedManifest.version === codexVersion;
	if (!manifestVerified) {
		throw new Error(`Codex plugin manifest verification failed: ${manifestPath}`);
	}
	if (legacyVersionPath !== installPath) {
		const legacyManifest = readJsonObject(join(legacyVersionPath, '.codex-plugin', 'plugin.json'));
		if (legacyManifest?.name === 'nexus' && legacyManifest.version === codexVersion) {
			rmSync(legacyVersionPath, { recursive: true, force: true });
		}
	}
	writeInstallMarker(installPath, opts?.sha256);

	mkdirSync(codexHome, { recursive: true });
	const existing = readText(configPath);
	const next = ensureCodexNexusPluginToml(existing);
	const localMarketplaceManifestPath = ensureCodexLocalMarketplaceManifest(next, codexHome);
	const aimarktMarketplaceManifestPath = ensureCodexAimarktMarketplaceManifest(home, installPath);
	if (next !== existing) {
		writeFileSync(configPath, next, { mode: 0o600 });
	} else if (!existsSync(configPath)) {
		writeFileSync(configPath, next, { mode: 0o600 });
	}

	return {
		installPath,
		version: codexVersion,
		configPath,
		manifestPath,
		manifestVerified,
		localMarketplaceManifestPath,
		aimarktMarketplaceManifestPath,
		alreadyInstalled,
	};
}

const CURSOR_STRIP_DIRS = ['.claude', '.claude-plugin', '.codex-plugin', 'commands'] as const;
const CURSOR_STRIP_HOOKS = [
	'claude-code-hooks.json',
	'claude-gui-hooks.json',
	'claude-hooks.json',
	'codex-cli-hooks.json',
	'codex-gui-hooks.json',
	'codex-hooks.json',
] as const;

/**
 * Install Nexus plugin for Cursor.
 *
 * Dest: `$CURSOR_NEXUS_PLUGIN_DIR` or `~/.cursor/plugins/local/nexus`.
 * Strips Claude/Codex-only markers so Cursor loads a clean local plugin.
 */
export function installCursorNexusPlugin(
	pluginRoot: string,
	opts?: {
		home?: string;
		dest?: string;
		sha256?: string | null;
		env?: NodeJS.ProcessEnv;
	},
): InstallCursorPluginResult {
	const home = opts?.home ?? homedir();
	const env = opts?.env ?? process.env;
	const installPath = opts?.dest
		?? (typeof env.CURSOR_NEXUS_PLUGIN_DIR === 'string' && env.CURSOR_NEXUS_PLUGIN_DIR.trim()
			? env.CURSOR_NEXUS_PLUGIN_DIR.trim()
			: join(home, '.cursor', 'plugins', 'local', 'nexus'));
	const alreadyInstalled = pluginRoot === installPath;

	// Legacy path from older installs.
	rmSync(join(home, '.cursor', 'plugins', 'nexus'), { recursive: true, force: true });

	copyDirContents(pluginRoot, installPath);

	for (const name of CURSOR_STRIP_DIRS) {
		rmSync(join(installPath, name), { recursive: true, force: true });
	}
	for (const name of CURSOR_STRIP_HOOKS) {
		rmSync(join(installPath, 'hooks', name), { force: true });
	}
	writeInstallMarker(installPath, opts?.sha256);

	return { installPath, alreadyInstalled };
}

/**
 * macOS app bundles that ship the Codex desktop / CLI.
 * OpenAI renamed Codex.app → ChatGPT.app (same bundle id com.openai.codex);
 * older installs and some CLI installers still leave Codex.app.
 */
export const CODEX_DESKTOP_APP_NAMES = ['ChatGPT.app', 'Codex.app'] as const;

export function detectChatGPTHost(
	home = homedir(),
	exists: FsExists = existsSync,
): boolean {
	return exists('/Applications/ChatGPT.app') || exists(join(home, 'Applications', 'ChatGPT.app'));
}

/** Candidate dirs that may contain a bundled `codex` executable. */
export function listCodexDesktopResourceDirs(home = homedir()): string[] {
	const dirs: string[] = [];
	for (const appName of CODEX_DESKTOP_APP_NAMES) {
		dirs.push(join('/Applications', appName, 'Contents', 'Resources'));
		dirs.push(join(home, 'Applications', appName, 'Contents', 'Resources'));
	}
	return dirs;
}

/** True when Codex CLI or prior Codex / ChatGPT desktop app / config is present. */
export function detectCodexHost(
	home = homedir(),
	env: NodeJS.ProcessEnv = process.env,
	exists: FsExists = existsSync,
	hasBinary: (name: string) => boolean = () => false,
): boolean {
	if (hasBinary('codex')) return true;
	if (typeof env.CODEX_HOME === 'string' && env.CODEX_HOME.trim()) return true;
	if (exists(join(home, '.codex', 'config.toml'))) return true;
	if (exists(join(home, '.codex', 'plugins'))) return true;
	if (exists(join(home, '.codex', 'hooks.json'))) return true;
	for (const appName of CODEX_DESKTOP_APP_NAMES) {
		if (exists(join('/Applications', appName))) return true;
		if (exists(join(home, 'Applications', appName))) return true;
	}
	return false;
}

/** True when Cursor agent or ~/.cursor profile is present. */
export function detectCursorHost(
	home = homedir(),
	exists: FsExists = existsSync,
	hasBinary: (name: string) => boolean = () => false,
): boolean {
	if (hasBinary('cursor-agent') || hasBinary('cursor')) return true;
	if (exists(join(home, '.cursor'))) return true;
	return false;
}
