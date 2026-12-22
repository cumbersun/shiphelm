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
import { basename, dirname, join } from 'node:path';

export type FsExists = (path: string) => boolean;

/** Dedicated Desktop skills-plugin bundle owned by Codriver (not Anthropic-managed). */
export const NEXUS_DESKTOP_SKILLS_BUNDLE = {
	tenant: 'marketplace_aimarkt',
	account: 'nexus',
	pluginName: 'nexus',
} as const;

export const NEXUS_CORE_SKILLS = ['wiki', 'query', 'ingest'] as const;

const CLAUDE_NEXUS_PLUGIN_KEY = 'nexus@aimarkt-marketplace';
const CLAUDE_DESKTOP_NEXUS_PLUGIN_ID = 'plugin_nexus';
const CLAUDE_DESKTOP_NEXUS_MARKETPLACE_ID = 'marketplace_aimarkt';
const CLAUDE_DESKTOP_NEXUS_MARKETPLACE_NAME = 'aimarkt-marketplace';
const AIMARKT_MARKETPLACE_URL = 'https://aimarkt.fulltrust.link/marketplace.git';

/**
 * Claude Desktop userData roots. 3p (enterprise/managed) uses a `Claude-3p`
 * suffix; 1p (consumer) uses plain `Claude`.
 */
export function listClaudeDesktopUserDataRoots(
	home = homedir(),
	platform: NodeJS.Platform = process.platform,
	env: NodeJS.ProcessEnv = process.env,
): string[] {
	if (platform === 'darwin') {
		const support = join(home, 'Library', 'Application Support');
		return [join(support, 'Claude-3p'), join(support, 'Claude')];
	}
	if (platform === 'win32') {
		const local = env.LOCALAPPDATA || join(home, 'AppData', 'Local');
		const roaming = env.APPDATA || join(home, 'AppData', 'Roaming');
		return [
			join(local, 'Claude-3p'),
			join(local, 'Claude'),
			join(roaming, 'Claude-3p'),
			join(roaming, 'Claude'),
		];
	}
	const config = env.XDG_CONFIG_HOME || join(home, '.config');
	return [join(config, 'Claude-3p'), join(config, 'Claude')];
}

/**
 * Only returns config paths for profiles the user has already launched
 * (support dir or config file exists), so install does not invent empty profiles.
 */
export function resolveClaudeDesktopConfigPaths(
	home = homedir(),
	platform: NodeJS.Platform = process.platform,
	env: NodeJS.ProcessEnv = process.env,
	exists: FsExists = existsSync,
): string[] {
	const paths: string[] = [];
	for (const root of listClaudeDesktopUserDataRoots(home, platform, env)) {
		const cfg = join(root, 'claude_desktop_config.json');
		if (exists(cfg) || exists(root)) {
			paths.push(cfg);
		}
	}
	return paths;
}

/**
 * `local-agent-mode-sessions` bases for every Claude Desktop profile that exists.
 * Creates the sessions directory under existing userData roots so first-time
 * skill install works after Desktop has been launched once.
 */
export function resolveClaudeDesktopSessionBases(
	home = homedir(),
	platform: NodeJS.Platform = process.platform,
	env: NodeJS.ProcessEnv = process.env,
	exists: FsExists = existsSync,
	opts?: { ensure?: boolean },
): string[] {
	const bases: string[] = [];
	for (const root of listClaudeDesktopUserDataRoots(home, platform, env)) {
		if (!exists(root)) continue;
		const base = join(root, 'local-agent-mode-sessions');
		if (exists(base)) {
			bases.push(base);
			continue;
		}
		if (opts?.ensure) {
			mkdirSync(base, { recursive: true });
			bases.push(base);
		}
	}
	return bases;
}

export function hasClaudeDesktopApp(
	platform: NodeJS.Platform = process.platform,
	env: NodeJS.ProcessEnv = process.env,
	home = homedir(),
	exists: FsExists = existsSync,
): boolean {
	if (platform === 'darwin') {
		return exists('/Applications/Claude.app');
	}
	if (platform === 'win32') {
		const local = env.LOCALAPPDATA || join(home, 'AppData', 'Local');
		return [
			join(local, 'Programs', 'claude', 'Claude.exe'),
			join(local, 'AnthropicClaude', 'Claude.exe'),
		].some((p) => exists(p));
	}
	return resolveClaudeDesktopConfigPaths(home, platform, env, exists).length > 0;
}

export interface StageClaudeDesktopResult {
	sessionBases: string[];
	skillsBundles: number;
	skillsCopied: number;
	rpmBundles: number;
	dedicatedBundles: number;
	pluginRoot: string | null;
	version: string | null;
	skillNames: string[];
	/** Absolute paths of dedicated Codriver skills bundles written this run. */
	dedicatedBundlePaths: string[];
	/** Absolute paths of compat/existing bundles that received skills. */
	compatBundlePaths: string[];
	/** Absolute paths of rpm plugin_nexus dirs written this run. */
	rpmPaths: string[];
	/** Bundles that failed post-write verification (empty when ok). */
	failedBundles: Array<{ path: string; missing: string[] }>;
	/** True when every required target bundle has core skills + enabled manifest entries. */
	verified: boolean;
}

export class ClaudeDesktopSkillInstallError extends Error {
	readonly failedBundles: Array<{ path: string; missing: string[] }>;

	constructor(message: string, failedBundles: Array<{ path: string; missing: string[] }> = []) {
		super(message);
		this.name = 'ClaudeDesktopSkillInstallError';
		this.failedBundles = failedBundles;
	}
}

export interface InstallClaudeCodePluginResult {
	installPath: string;
	version: string;
	installedPluginsPath: string;
	settingsPath: string;
	manifestPath: string;
	/** True when installPath already pointed at the same tree (no-op copy). */
	alreadyInstalled: boolean;
}

/**
 * Adapt the signed-token MCP entry to Claude Code's remote-server schema.
 * Claude Code 2.1.90+ requires `type` when `url` is present and ignores the
 * cross-host `transport` field returned by Nexus.
 */
export function normalizeClaudeCodeMcpServerCfg(
	serverCfg: Record<string, unknown>,
): Record<string, unknown> {
	const next: Record<string, unknown> = { ...serverCfg };
	const transport = typeof next.transport === 'string' ? next.transport.trim().toLowerCase() : '';
	if (typeof next.url === 'string' && typeof next.type !== 'string') {
		next.type = transport === 'sse' ? 'sse'
			: transport === 'ws' || transport === 'websocket' ? 'ws'
			: 'http';
	}
	delete next.transport;
	return next;
}

function copyDirContents(src: string, dest: string): void {
	// Node rejects cp when src and dest resolve to the same path.
	if (src === dest) return;
	try {
		if (existsSync(src) && existsSync(dest) && statSync(src).ino === statSync(dest).ino) {
			return;
		}
	} catch {
		/* fall through and attempt copy */
	}
	rmSync(dest, { recursive: true, force: true });
	mkdirSync(dest, { recursive: true });
	cpSync(src, dest, { recursive: true });
}

function listSubdirs(dir: string): string[] {
	try {
		return readdirSync(dir)
			.map((name) => join(dir, name))
			.filter((p) => {
				try {
					return statSync(p).isDirectory();
				} catch {
					return false;
				}
			});
	} catch {
		return [];
	}
}

function readJsonFile(path: string): Record<string, unknown> | null {
	try {
		const data = JSON.parse(readFileSync(path, 'utf8')) as unknown;
		return data && typeof data === 'object' ? data as Record<string, unknown> : null;
	} catch {
		return null;
	}
}

function writeJsonFile(path: string, data: unknown): void {
	mkdirSync(dirname(path), { recursive: true });
	writeFileSync(path, `${JSON.stringify(data, null, 2)}\n`, { mode: 0o600 });
}

function sanitizeClaudePluginManifest(installPath: string): string {
	const manifestPath = join(installPath, '.claude-plugin', 'plugin.json');
	const manifest = readJsonFile(manifestPath);
	if (!manifest) {
		throw new Error(`Claude plugin manifest missing or invalid JSON: ${manifestPath}`);
	}
	if (manifest.name !== 'nexus' || typeof manifest.version !== 'string' || !manifest.version.trim()) {
		throw new Error(`Claude plugin manifest missing required nexus name/version: ${manifestPath}`);
	}

	// AIMarkt routing metadata is not part of Claude Code's plugin schema.
	delete manifest.supportedAgents;
	writeJsonFile(manifestPath, manifest);
	return manifestPath;
}

function enableClaudeCodeNexusPlugin(home: string): string {
	const settingsPath = join(home, '.claude', 'settings.json');
	const settings = readJsonFile(settingsPath) ?? {};
	const enabledPlugins = (settings.enabledPlugins && typeof settings.enabledPlugins === 'object'
		? settings.enabledPlugins
		: {}) as Record<string, unknown>;
	enabledPlugins[CLAUDE_NEXUS_PLUGIN_KEY] = true;
	settings.enabledPlugins = enabledPlugins;

	const marketplaces = (settings.extraKnownMarketplaces
		&& typeof settings.extraKnownMarketplaces === 'object'
		? settings.extraKnownMarketplaces
		: {}) as Record<string, unknown>;
	if (!marketplaces['aimarkt-marketplace']) {
		marketplaces['aimarkt-marketplace'] = {
			source: { source: 'git', url: AIMARKT_MARKETPLACE_URL },
		};
	}
	settings.extraKnownMarketplaces = marketplaces;
	writeJsonFile(settingsPath, settings);
	return settingsPath;
}

/**
 * Pick the best local Nexus plugin root (prefers explicit override, then
 * newest install under ~/.claude/plugins/cache/aimarkt-marketplace/nexus/).
 */
export function resolveLocalNexusPluginRoot(
	home = homedir(),
	exists: FsExists = existsSync,
	override?: string,
): { root: string; version: string | null } | null {
	if (override && exists(join(override, 'skills'))) {
		const version = readJsonFile(join(override, '.claude-plugin', 'plugin.json'))?.version
			?? readJsonFile(join(override, '.codex-plugin', 'plugin.json'))?.version;
		return {
			root: override,
			version: typeof version === 'string' ? version : null,
		};
	}

	const cacheRoot = join(home, '.claude', 'plugins', 'cache', 'aimarkt-marketplace', 'nexus');
	if (!exists(cacheRoot)) return null;

	const candidates = listSubdirs(cacheRoot)
		.filter((dir) => exists(join(dir, 'skills')))
		.sort((a, b) => {
			try {
				return statSync(b).mtimeMs - statSync(a).mtimeMs;
			} catch {
				return 0;
			}
		});
	if (candidates.length === 0) return null;

	const root = candidates[0];
	const versionFromDir = basename(root) || null;
	const versionFromJson = readJsonFile(join(root, '.claude-plugin', 'plugin.json'))?.version
		?? readJsonFile(join(root, '.codex-plugin', 'plugin.json'))?.version;
	return {
		root,
		version: typeof versionFromJson === 'string' ? versionFromJson : versionFromDir,
	};
}

/**
 * Install plugin bundle into Claude Code's plugin cache and register it in
 * `installed_plugins.json`.
 */
export function installClaudeCodeNexusPlugin(
	pluginRoot: string,
	version: string,
	home = homedir(),
): InstallClaudeCodePluginResult {
	const pluginsRoot = join(home, '.claude', 'plugins');
	const installPath = join(pluginsRoot, 'cache', 'aimarkt-marketplace', 'nexus', version);
	const installedPluginsPath = join(pluginsRoot, 'installed_plugins.json');
	const alreadyInstalled = pluginRoot === installPath;

	copyDirContents(pluginRoot, installPath);
	const manifestPath = sanitizeClaudePluginManifest(installPath);
	const settingsPath = enableClaudeCodeNexusPlugin(home);
	// Claude Code loads skills/commands from the plugin; commands stay.
	// (Desktop only needs skills; Code wants full bundle.)

	const now = new Date().toISOString();
	const existing = readJsonFile(installedPluginsPath) ?? { version: 2, plugins: {} };
	const plugins = (existing.plugins && typeof existing.plugins === 'object'
		? existing.plugins
		: {}) as Record<string, unknown>;
	const key = CLAUDE_NEXUS_PLUGIN_KEY;
	const entry = {
		scope: 'user',
		installPath,
		version,
		installedAt: now,
		lastUpdated: now,
	};
	const prev = plugins[key];
	if (Array.isArray(prev) && prev.length > 0) {
		const first = prev[0] && typeof prev[0] === 'object' ? prev[0] as Record<string, unknown> : {};
		entry.installedAt = typeof first.installedAt === 'string' ? first.installedAt : now;
		plugins[key] = [{ ...first, ...entry, lastUpdated: now }];
	} else {
		plugins[key] = [entry];
	}
	existing.version = typeof existing.version === 'number' ? existing.version : 2;
	existing.plugins = plugins;
	writeJsonFile(installedPluginsPath, existing);

	return {
		installPath,
		version,
		installedPluginsPath,
		settingsPath,
		manifestPath,
		alreadyInstalled,
	};
}

function listSkillDirs(pluginRoot: string): string[] {
	return listSubdirs(join(pluginRoot, 'skills')).filter((dir) => {
		return existsSync(join(dir, 'SKILL.md')) || existsSync(join(dir, 'skill.md'));
	});
}

function skillMarkdownPath(skillDir: string): string | null {
	const upper = join(skillDir, 'SKILL.md');
	if (existsSync(upper)) return upper;
	const lower = join(skillDir, 'skill.md');
	if (existsSync(lower)) return lower;
	return null;
}

/** Pull YAML-ish frontmatter fields from SKILL.md for Desktop manifest entries. */
function readSkillFrontmatter(skillDir: string): { name: string; description: string } {
	const name = basename(skillDir);
	const mdPath = skillMarkdownPath(skillDir);
	if (!mdPath) {
		return { name, description: `Nexus skill: ${name}` };
	}
	try {
		const text = readFileSync(mdPath, 'utf8');
		const match = text.match(/^---\r?\n([\s\S]*?)\r?\n---/);
		if (!match) {
			const first = text.split(/\r?\n/).find((line) => line.trim())?.replace(/^#\s*/, '').trim();
			return { name, description: first || `Nexus skill: ${name}` };
		}
		const fm: Record<string, string> = {};
		for (const line of match[1].split(/\r?\n/)) {
			const idx = line.indexOf(':');
			if (idx <= 0) continue;
			const key = line.slice(0, idx).trim();
			let value = line.slice(idx + 1).trim();
			if (
				(value.startsWith('"') && value.endsWith('"'))
				|| (value.startsWith("'") && value.endsWith("'"))
			) {
				value = value.slice(1, -1);
			}
			fm[key] = value;
		}
		return {
			name: fm.name?.trim() || name,
			description: fm.description?.trim() || `Nexus skill: ${name}`,
		};
	} catch {
		return { name, description: `Nexus skill: ${name}` };
	}
}

function ensureDedicatedSkillsBundle(
	sessionBase: string,
	version: string,
): string {
	const bundleRoot = join(
		sessionBase,
		'skills-plugin',
		NEXUS_DESKTOP_SKILLS_BUNDLE.tenant,
		NEXUS_DESKTOP_SKILLS_BUNDLE.account,
	);
	const markerDir = join(bundleRoot, '.claude-plugin');
	mkdirSync(markerDir, { recursive: true });
	writeJsonFile(join(markerDir, 'plugin.json'), {
		name: NEXUS_DESKTOP_SKILLS_BUNDLE.pluginName,
		version,
		description: 'Nexus context storage engine skills for Claude Desktop (installed by Codriver)',
	});
	mkdirSync(join(bundleRoot, 'skills'), { recursive: true });
	return bundleRoot;
}

function copySkillsIntoBundle(skillDirs: string[], bundleRoot: string): number {
	const skillsDestRoot = join(bundleRoot, 'skills');
	mkdirSync(skillsDestRoot, { recursive: true });
	let copied = 0;
	for (const skillDir of skillDirs) {
		const name = basename(skillDir);
		if (!name) continue;
		copyDirContents(skillDir, join(skillsDestRoot, name));
		copied += 1;
	}
	return copied;
}

/**
 * Claude Desktop Local Agent loads skills from skills-plugin account
 * manifest.json entries with enabled=true, not from filesystem alone.
 * File copy without manifest registration is why users saw files on disk
 * but could not invoke skills.
 */
function upsertDesktopSkillsManifest(bundleRoot: string, skillDirs: string[], version: string): void {
	const manifestPath = join(bundleRoot, 'manifest.json');
	const existing = readJsonFile(manifestPath) ?? {};
	const prevSkills = Array.isArray(existing.skills) ? existing.skills : [];
	const prevPlugins = Array.isArray(existing.plugins) ? existing.plugins : [];
	const kept: unknown[] = [];
	const coreNames = new Set<string>(NEXUS_CORE_SKILLS as unknown as string[]);
	const skillDirNames = new Set(skillDirs.map((d) => basename(d)));

	for (const item of prevSkills) {
		if (!item || typeof item !== 'object') {
			kept.push(item);
			continue;
		}
		const rec = item as Record<string, unknown>;
		const name = typeof rec.name === 'string' ? rec.name : '';
		const skillId = typeof rec.skillId === 'string' ? rec.skillId : '';
		const isOurs =
			skillId.startsWith('codriver:nexus:')
			|| skillId.startsWith('nexus:')
			|| coreNames.has(name)
			|| skillDirNames.has(name);
		if (isOurs) continue; // replace with fresh enabled entries below
		kept.push(item);
	}

	const nowSec = String(Math.floor(Date.now() / 1000));
	for (const skillDir of skillDirs) {
		const folder = basename(skillDir);
		if (!folder) continue;
		const meta = readSkillFrontmatter(skillDir);
		kept.push({
			skillId: `codriver:nexus:${folder}`,
			name: meta.name || folder,
			description: meta.description,
			creatorType: 'user',
			pluginId: CLAUDE_DESKTOP_NEXUS_PLUGIN_ID,
			pluginName: NEXUS_DESKTOP_SKILLS_BUNDLE.pluginName,
			marketplaceId: CLAUDE_DESKTOP_NEXUS_MARKETPLACE_ID,
			marketplaceName: CLAUDE_DESKTOP_NEXUS_MARKETPLACE_NAME,
			updatedAt: nowSec,
			enabled: true,
		});
	}

	existing.plugins = [
		...prevPlugins.filter((item) => {
			if (!item || typeof item !== 'object') return true;
			const rec = item as Record<string, unknown>;
			return rec.id !== CLAUDE_DESKTOP_NEXUS_PLUGIN_ID
				&& rec.name !== NEXUS_DESKTOP_SKILLS_BUNDLE.pluginName
				&& rec.marketplaceId !== CLAUDE_DESKTOP_NEXUS_MARKETPLACE_ID;
		}),
		{
			id: CLAUDE_DESKTOP_NEXUS_PLUGIN_ID,
			name: NEXUS_DESKTOP_SKILLS_BUNDLE.pluginName,
			version,
			marketplaceId: CLAUDE_DESKTOP_NEXUS_MARKETPLACE_ID,
			marketplaceName: CLAUDE_DESKTOP_NEXUS_MARKETPLACE_NAME,
			installedBy: 'user',
			installationPreference: 'available',
			enabled: true,
			updatedAt: new Date().toISOString().replace(/\.\d{3}Z$/, 'Z'),
		},
	];
	existing.skills = kept;
	existing.lastUpdated = Date.now();
	writeJsonFile(manifestPath, existing);
}

/** Copy skill dirs + register enabled entries in Desktop manifest.json. */
function injectSkillsIntoBundle(skillDirs: string[], bundleRoot: string, version: string): number {
	const copied = copySkillsIntoBundle(skillDirs, bundleRoot);
	upsertDesktopSkillsManifest(bundleRoot, skillDirs, version);
	return copied;
}

function verifyBundleCoreSkills(
	bundleRoot: string,
	exists: FsExists = existsSync,
): { ok: boolean; missing: string[] } {
	const missing: string[] = [];
	for (const skill of NEXUS_CORE_SKILLS) {
		const md = join(bundleRoot, 'skills', skill, 'SKILL.md');
		const mdLower = join(bundleRoot, 'skills', skill, 'skill.md');
		if (!exists(md) && !exists(mdLower)) {
			missing.push(`file:${skill}`);
		}
	}
	const manifest = readJsonFile(join(bundleRoot, 'manifest.json'));
	const skills = Array.isArray(manifest?.skills) ? manifest!.skills : null;
	const plugins = Array.isArray(manifest?.plugins) ? manifest!.plugins : null;
	if (!skills) {
		missing.push('manifest:missing');
		return { ok: false, missing };
	}
	if (!plugins) {
		missing.push('manifest-plugins:missing');
	} else {
		const pluginEntry = plugins.find((item) => {
			if (!item || typeof item !== 'object') return false;
			const rec = item as Record<string, unknown>;
			return rec.id === CLAUDE_DESKTOP_NEXUS_PLUGIN_ID
				&& rec.name === NEXUS_DESKTOP_SKILLS_BUNDLE.pluginName
				&& rec.marketplaceId === CLAUDE_DESKTOP_NEXUS_MARKETPLACE_ID
				&& rec.installationPreference === 'available';
		});
		if (!pluginEntry) {
			missing.push('manifest-plugin:plugin_nexus');
		}
	}
	for (const skill of NEXUS_CORE_SKILLS) {
		const entry = skills.find((item) => {
			if (!item || typeof item !== 'object') return false;
			const rec = item as Record<string, unknown>;
			const name = typeof rec.name === 'string' ? rec.name : '';
			const skillId = typeof rec.skillId === 'string' ? rec.skillId : '';
			return name === skill || skillId === `codriver:nexus:${skill}` || skillId.endsWith(`:${skill}`);
		}) as Record<string, unknown> | undefined;
		if (!entry) {
			missing.push(`manifest:${skill}`);
			continue;
		}
		if (entry.enabled === false) {
			missing.push(`manifest-disabled:${skill}`);
		}
		if (entry.pluginId !== CLAUDE_DESKTOP_NEXUS_PLUGIN_ID
			|| entry.marketplaceId !== CLAUDE_DESKTOP_NEXUS_MARKETPLACE_ID) {
			missing.push(`manifest-plugin-link:${skill}`);
		}
	}
	return { ok: missing.length === 0, missing };
}

/**
 * Every live skills-plugin account tree under a session base.
 * Includes anthropic account bundles (with manifest.json) and our dedicated path.
 */
function findSkillInjectionTargets(sessionBase: string): string[] {
	const skillsPluginRoot = join(sessionBase, 'skills-plugin');
	const found = new Set<string>();
	if (!existsSync(skillsPluginRoot)) return [];

	for (const tenant of listSubdirs(skillsPluginRoot)) {
		for (const account of listSubdirs(tenant)) {
			const hasPlugin = existsSync(join(account, '.claude-plugin', 'plugin.json'));
			const hasManifest = existsSync(join(account, 'manifest.json'));
			const hasSkillsDir = existsSync(join(account, 'skills'));
			if (hasPlugin || hasManifest || hasSkillsDir) {
				found.add(account);
			}
		}
	}
	return Array.from(found);
}

function upsertRpmPluginManifest(manifestPath: string, version: string): void {
	const root = readJsonFile(manifestPath) ?? {};
	const pluginsRaw = root.plugins;
	const plugins = Array.isArray(pluginsRaw) ? [...pluginsRaw] : [];
	const filtered = plugins.filter((item) => {
		if (!item || typeof item !== 'object') return true;
		const rec = item as Record<string, unknown>;
		return rec.name !== 'nexus' && rec.id !== 'plugin_nexus';
	});
	filtered.push({
		id: 'plugin_nexus',
		name: 'nexus',
		updatedAt: new Date().toISOString().replace(/\.\d{3}Z$/, 'Z'),
		marketplaceId: 'marketplace_aimarkt',
		marketplaceName: 'aimarkt-marketplace',
		installedBy: 'user',
		installationPreference: 'available',
		version,
	});
	root.plugins = filtered;
	root.lastUpdated = Date.now();
	writeJsonFile(manifestPath, root);
}

/**
 * Stage Nexus skills into every Claude Desktop profile (Claude + Claude-3p).
 *
 * Hardening for "must install successfully":
 * 1. Dedicated Codriver bundle (marketplace_aimarkt/nexus) + manifest.json
 * 2. Inject into ALL live skills-plugin account trees (Anthropic account bundle etc.)
 *    — files under skills/ AND enabled entries in manifest.json (Desktop reads this)
 * 3. rpm session plugin dirs when present
 * 4. Post-write verification; throws ClaudeDesktopSkillInstallError if any target fails
 */
export function stageNexusIntoClaudeDesktop(opts?: {
	home?: string;
	platform?: NodeJS.Platform;
	env?: NodeJS.ProcessEnv;
	pluginRoot?: string;
	exists?: FsExists;
	/** Create local-agent-mode-sessions under existing userData roots. Default true. */
	ensureSessions?: boolean;
	/** When true (default), throw if verification fails after staging. */
	requireVerified?: boolean;
}): StageClaudeDesktopResult {
	const home = opts?.home ?? homedir();
	const platform = opts?.platform ?? process.platform;
	const env = opts?.env ?? process.env;
	const exists = opts?.exists ?? existsSync;
	const ensureSessions = opts?.ensureSessions !== false;
	const requireVerified = opts?.requireVerified !== false;

	const sessionBases = resolveClaudeDesktopSessionBases(home, platform, env, exists, {
		ensure: ensureSessions,
	});
	const plugin = resolveLocalNexusPluginRoot(home, exists, opts?.pluginRoot);
	const result: StageClaudeDesktopResult = {
		sessionBases,
		skillsBundles: 0,
		skillsCopied: 0,
		rpmBundles: 0,
		dedicatedBundles: 0,
		pluginRoot: plugin?.root ?? null,
		version: plugin?.version ?? null,
		skillNames: [],
		dedicatedBundlePaths: [],
		compatBundlePaths: [],
		rpmPaths: [],
		failedBundles: [],
		verified: false,
	};

	if (!plugin) {
		if (requireVerified) {
			throw new ClaudeDesktopSkillInstallError('nexus plugin root not found for Desktop skill install');
		}
		return result;
	}
	if (sessionBases.length === 0) {
		// No Claude userData yet — not a hard failure unless app is installed and we expected profiles.
		result.verified = !hasClaudeDesktopApp(platform, env, home, exists);
		if (requireVerified && hasClaudeDesktopApp(platform, env, home, exists)) {
			throw new ClaudeDesktopSkillInstallError(
				'Claude Desktop is installed but no userData profile was found; launch Desktop once then retry',
			);
		}
		return result;
	}

	const skillDirs = listSkillDirs(plugin.root);
	result.skillNames = skillDirs.map((d) => basename(d));
	if (skillDirs.length === 0) {
		if (requireVerified) {
			throw new ClaudeDesktopSkillInstallError(`plugin has no skills under ${plugin.root}`);
		}
		return result;
	}
	const missingCore = NEXUS_CORE_SKILLS.filter((s) => !result.skillNames.includes(s));
	if (missingCore.length > 0 && requireVerified) {
		throw new ClaudeDesktopSkillInstallError(
			`plugin missing core skills: ${missingCore.join(', ')} (found: ${result.skillNames.join(', ') || 'none'})`,
		);
	}

	const version = plugin.version || '0.0.0';
	const verifyTargets: string[] = [];

	for (const base of sessionBases) {
		// 1) Codriver-owned dedicated bundle (always)
		const dedicated = ensureDedicatedSkillsBundle(base, version);
		const dedicatedCopied = injectSkillsIntoBundle(skillDirs, dedicated, version);
		result.dedicatedBundles += 1;
		result.skillsBundles += 1;
		result.skillsCopied += dedicatedCopied;
		result.dedicatedBundlePaths.push(dedicated);
		verifyTargets.push(dedicated);

		// 2) Every other live skills-plugin account tree (Anthropic UUID bundle, etc.)
		for (const bundle of findSkillInjectionTargets(base)) {
			if (bundle === dedicated) continue;
			const copied = injectSkillsIntoBundle(skillDirs, bundle, version);
			result.skillsBundles += 1;
			result.skillsCopied += copied;
			result.compatBundlePaths.push(bundle);
			verifyTargets.push(bundle);
		}

		// 3) rpm session plugin bundles (if present)
		const walkRpm = (dir: string, depth: number): void => {
			if (depth > 6) return;
			let entries: string[] = [];
			try {
				entries = readdirSync(dir);
			} catch {
				return;
			}
			for (const name of entries) {
				const full = join(dir, name);
				let isDir = false;
				try {
					isDir = statSync(full).isDirectory();
				} catch {
					continue;
				}
				if (!isDir) continue;
				if (name === 'rpm') {
					const pluginNexus = join(full, 'plugin_nexus');
					copyDirContents(plugin.root, pluginNexus);
					const parentManifest = join(dir, 'manifest.json');
					const selfManifest = join(full, 'manifest.json');
					if (exists(parentManifest)) {
						upsertRpmPluginManifest(parentManifest, version);
					} else if (exists(selfManifest)) {
						upsertRpmPluginManifest(selfManifest, version);
					}
					result.rpmBundles += 1;
					result.rpmPaths.push(pluginNexus);
					continue;
				}
				if (name === 'skills-plugin') continue; // already handled
				walkRpm(full, depth + 1);
			}
		};
		walkRpm(base, 0);
	}

	for (const target of verifyTargets) {
		const check = verifyBundleCoreSkills(target, exists);
		if (!check.ok) {
			result.failedBundles.push({ path: target, missing: check.missing });
		}
	}
	result.verified = result.failedBundles.length === 0 && result.dedicatedBundles > 0;

	if (requireVerified && !result.verified) {
		const detail = result.failedBundles
			.map((f) => `${f.path} missing=[${f.missing.join(',')}]`)
			.join('; ');
		throw new ClaudeDesktopSkillInstallError(
			`Claude Desktop skill install verification failed: ${detail || 'no dedicated bundle'}`,
			result.failedBundles,
		);
	}

	return result;
}

/** True when at least one Desktop skills-plugin bundle contains a nexus skill. */
export function hasClaudeDesktopNexusSkills(
	home = homedir(),
	platform: NodeJS.Platform = process.platform,
	env: NodeJS.ProcessEnv = process.env,
	exists: FsExists = existsSync,
): boolean {
	for (const base of resolveClaudeDesktopSessionBases(home, platform, env, exists)) {
		const skillsPluginRoot = join(base, 'skills-plugin');
		if (!exists(skillsPluginRoot)) continue;
		for (const tenant of listSubdirs(skillsPluginRoot)) {
			for (const account of listSubdirs(tenant)) {
				for (const skill of NEXUS_CORE_SKILLS) {
					if (exists(join(account, 'skills', skill, 'SKILL.md'))) {
						return true;
					}
				}
			}
		}
	}
	return false;
}

/**
 * Locate plugin root inside an extracted archive directory
 * (looks for .claude-plugin/plugin.json or .codex-plugin/plugin.json).
 */
export function findPluginRootInExtractDir(
	extractDir: string,
	exists: FsExists = existsSync,
): string | null {
	const queue = [extractDir];
	const seen = new Set<string>();
	while (queue.length > 0) {
		const dir = queue.shift()!;
		if (seen.has(dir)) continue;
		seen.add(dir);
		if (
			exists(join(dir, '.claude-plugin', 'plugin.json'))
			|| exists(join(dir, '.codex-plugin', 'plugin.json'))
		) {
			if (exists(join(dir, 'skills'))) return dir;
		}
		for (const child of listSubdirs(dir)) {
			// avoid walking huge trees
			if (basename(child).startsWith('.')) continue;
			queue.push(child);
		}
	}
	return null;
}

export function readPluginVersion(pluginRoot: string): string {
	const fromClaude = readJsonFile(join(pluginRoot, '.claude-plugin', 'plugin.json'))?.version;
	if (typeof fromClaude === 'string' && fromClaude.trim()) return fromClaude.trim();
	const fromCodex = readJsonFile(join(pluginRoot, '.codex-plugin', 'plugin.json'))?.version;
	if (typeof fromCodex === 'string' && fromCodex.trim()) return fromCodex.trim();
	return '0.0.0';
}
