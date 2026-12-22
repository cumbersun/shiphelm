import { execFileSync, spawn } from 'node:child_process';
import { createHash } from 'node:crypto';
import { accessSync, constants, existsSync, mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { homedir } from 'node:os';
import { delimiter, dirname, join } from 'node:path';
import { createLogger } from './logger';
import type { ProgressCallback } from './gateway';
import {
	findPluginRootInExtractDir,
	hasClaudeDesktopApp,
	hasClaudeDesktopNexusSkills,
	installClaudeCodeNexusPlugin,
	normalizeClaudeCodeMcpServerCfg,
	readPluginVersion,
	resolveClaudeDesktopConfigPaths,
	resolveLocalNexusPluginRoot,
	stageNexusIntoClaudeDesktop,
} from './nexus-claude-desktop';
import { sanitizeCodexNexusConfigFile, syncCodexNexusConfigFiles } from './nexus-codex-config';
import {
	detectChatGPTHost,
	detectCodexHost,
	detectCursorHost,
	installCodexNexusPlugin,
	installCursorNexusPlugin,
	summarizeNexusPluginHostInstallResults,
} from './nexus-plugin-hosts';
import type { NexusPluginHostInstallResult } from './nexus-plugin-hosts';

const log = createLogger('nexus');

declare const __AICP_NEXUS_API_BASE__: string | undefined;

// Nexus wiki origin for the current build env. test/local → test wiki; production → prod wiki.
const NEXUS_WEB_BASE = typeof __AICP_NEXUS_API_BASE__ !== 'undefined' && __AICP_NEXUS_API_BASE__
	? __AICP_NEXUS_API_BASE__
	: 'https://nexus-wiki.gateio.tech';

const NEXUS_PLUGIN_URL = `${NEXUS_WEB_BASE}/downloads/nexus-plugin.tar.gz`;
const NEXUS_DOWNLOAD_DIR = join(homedir(), '.nexus-download');
const CODEX_CONFIG_PATH = join(homedir(), '.codex', 'config.toml');

let pluginPromise: Promise<void> | null = null;

export interface NexusCliLoginResult {
    ok: boolean;
    code?: number | null;
    message?: string;
    stdout?: string;
    stderr?: string;
}

export interface NexusMcpAgentStatus {
    installed: boolean;
    configured: boolean;
}

export interface NexusMcpStatus {
    codex: NexusMcpAgentStatus;
    /** ChatGPT desktop uses the same Codex CLI plugin and MCP configuration. */
    chatgpt: NexusMcpAgentStatus;
    claude: NexusMcpAgentStatus;
    claudeDotMcp: NexusMcpAgentStatus;
    /** Anthropic Claude Desktop app (`claude_desktop_config.json`, 1p and/or 3p). */
    claudeDesktop: NexusMcpAgentStatus;
    /**
     * Claude Desktop Local Agent / Cowork skills staged under
     * `local-agent-mode-sessions/skills-plugin` (includes Claude-3p).
     */
    claudeDesktopSkills: NexusMcpAgentStatus;
    cursor: NexusMcpAgentStatus;
}

// Exchanges a backend-signed CLI login token for a complete Nexus MCP server
// config via POST ${NEXUS_WEB_BASE}/api/developer/api-credentials/mcp-config/signed-token,
// then upserts that config into the Codex / Claude / Cursor MCP config files
// so agents can talk to the Nexus remote MCP endpoint directly.
export async function installMCP(loginToken: string): Promise<NexusCliLoginResult> {
	const token = loginToken.trim();
	if (!token) {
		log.warn('nexus login skipped: empty token');
		return { ok: false, message: 'nexus login token is empty' };
	}

	let serverCfg: Record<string, unknown>;
	try {
		serverCfg = await fetchNexusMcpConfig(token);
	} catch (err) {
		const message = err instanceof Error ? err.message : String(err);
		log.warn('nexus mcp signed-token fetch failed', { error: message });
		return { ok: false, message };
	}

	log.info('nexus mcp server config obtained', { keys: Object.keys(serverCfg) });

	const failures: string[] = [];
	try { configureCodexMcp(serverCfg); } catch (err) {
		const m = err instanceof Error ? err.message : String(err);
		log.warn('codex mcp config failed', { error: m });
		failures.push(`codex: ${m}`);
	}
	try { configureClaudeMcp(serverCfg); } catch (err) {
		const m = err instanceof Error ? err.message : String(err);
		log.warn('claude mcp config failed', { error: m });
		failures.push(`claude: ${m}`);
	}
	try { configureCursorMcp(serverCfg); } catch (err) {
		const m = err instanceof Error ? err.message : String(err);
		log.warn('cursor mcp config failed', { error: m });
		failures.push(`cursor: ${m}`);
	}

	if (failures.length > 0) {
		return { ok: false, message: `nexus mcp config failed for: ${failures.join('; ')}` };
	}

	log.info('nexus mcp configured for codex, claude, claude-desktop, cursor');
	return { ok: true, code: 0, message: 'nexus mcp configured for codex, claude, claude-desktop, cursor' };
}

// Returns the nexus entry from the API's mcpServers map (the complete server
// config block: url, transport, auth, headers, …). Throws if the response is
// not shaped as expected.
async function fetchNexusMcpConfig(cliLoginToken: string): Promise<Record<string, unknown>> {
	const url = `${NEXUS_WEB_BASE}/api/developer/api-credentials/mcp-config/signed-token`;
	log.info('requesting nexus mcp signed token', { url });
	const res = await fetch(url, {
		method: 'POST',
		headers: { 'Content-Type': 'application/json' },
		body: JSON.stringify({ token: cliLoginToken }),
	});
	if (!res.ok) {
		const body = await res.text().catch(() => '');
		throw new Error(`signed-token ${res.status}: ${body.slice(0, 500) || res.statusText}`);
	}
	const payload = (await res.json()) as unknown;
	const root = (payload && typeof payload === 'object' ? payload : undefined) as Record<string, unknown> | undefined;
	// Unwrap a possible go-zero envelope: {code, message, data: {...}}
	const data = (root && typeof root.data === 'object' && root.data !== null
		? root.data as Record<string, unknown>
		: root) as Record<string, unknown> | undefined;
	const servers = (data && typeof data.mcpServers === 'object' && data.mcpServers !== null
		? data.mcpServers as Record<string, unknown>
		: undefined);
	const nexus = servers && typeof servers.nexus === 'object' && servers.nexus !== null
		? servers.nexus as Record<string, unknown>
		: undefined;
	log.info('nexus mcp signed-token response', {
		rootKeys: root ? Object.keys(root) : null,
		dataKeys: data ? Object.keys(data) : null,
		serverNames: servers ? Object.keys(servers) : null,
		nexusKeys: nexus ? Object.keys(nexus) : null,
	});
	if (!nexus) {
		throw new Error(`signed-token response missing mcpServers.nexus (root=${root ? Object.keys(root).join(',') : 'null'})`);
	}
	return nexus;
}

// Codex: ~/.codex/config.toml — TOML table `[mcp_servers.nexus]`.
// The Nexus bearer token and x-api-key are written inline in that table.
function configureCodexMcp(serverCfg: Record<string, unknown>): void {
	const dir = join(homedir(), '.codex');
	const configPath = join(dir, 'config.toml');
	mkdirSync(dir, { recursive: true });

	const url = typeof serverCfg.url === 'string' ? upgradeMcpUrl(serverCfg.url) : '';
	const headers = (serverCfg.headers && typeof serverCfg.headers === 'object'
		? serverCfg.headers
		: {}) as Record<string, unknown>;
	const auth = (serverCfg.auth && typeof serverCfg.auth === 'object'
		? serverCfg.auth
		: {}) as Record<string, unknown>;

	const xApiKey = typeof headers['x-api-key'] === 'string' ? headers['x-api-key'] : '';
	const bearerRaw = typeof auth.token === 'string' ? auth.token
		: typeof auth.bearer === 'string' ? auth.bearer
		: typeof headers.Authorization === 'string' ? headers.Authorization.replace(/^Bearer\s+/i, '')
		: typeof headers.authorization === 'string' ? headers.authorization.replace(/^Bearer\s+/i, '')
		: '';
	if (!url || !xApiKey || !bearerRaw) {
		throw new Error(`nexus config missing url/x-api-key/bearer (url=${url || '(none)'}, apiKey=${xApiKey ? 'yes' : 'no'}, bearer=${bearerRaw ? 'yes' : 'no'})`);
	}

	// Line-edit only (no whole-file TOML.parse) so invalid plugins redefine
	// pairs elsewhere in config.toml cannot abort the install.
	// Dedupe: strip every existing mcp_servers.nexus* / inline nexus, then write one block.
	const { stats } = syncCodexNexusConfigFiles({
		configPath,
		url,
		bearerRaw,
		xApiKey,
	});
	log.info('codex mcp config written', {
		path: configPath,
		mode: 'surgical-line-edit',
		removedTableCount: stats.removedTableCount,
		removedInlineCount: stats.removedInlineCount,
		hadDuplicates: stats.hadDuplicates,
		rootTableCountBefore: stats.rootTableCountBefore,
		pluginsRemovedTableCount: stats.pluginsRemovedTableCount,
		pluginsRemovedInlineCount: stats.pluginsRemovedInlineCount,
		pluginsHadRedefines: stats.pluginsHadRedefines,
	});
}

// Force https for non-loopback MCP endpoints (the API may return http for dev
// environments; agents should always connect over TLS outside localhost).
function upgradeMcpUrl(url: string): string {
	try {
		const u = new URL(url);
		if (u.protocol === 'http:' && u.hostname !== 'localhost' && u.hostname !== '127.0.0.1') {
			u.protocol = 'https:';
			return u.toString();
		}
	} catch {
		/* fall through */
	}
	return url;
}

// Claude Code: ~/.claude.json and ~/.claude/.mcp.json
// Claude Desktop: ~/Library/Application Support/Claude[-3p]/claude_desktop_config.json
//   (Windows: %LOCALAPPDATA%\Claude[-3p]\…; 3p is enterprise/managed deployment)
// — JSON { mcpServers: { nexus: … } }, preserving other desktop preferences.
//
// Claude Code accepts remote HTTP entries with `type: "http"`.
// Claude Desktop does not: it only validates stdio (command/args) and skips
// { url, transport: "streamable-http", headers } with
// "not valid MCP server configurations and were skipped: nexus".
// Desktop therefore gets an npx mcp-remote stdio bridge.
function configureClaudeMcp(serverCfg: Record<string, unknown>): void {
    const normalized = normalizeMcpServerCfg(serverCfg);
	const claudeCodeCfg = normalizeClaudeCodeMcpServerCfg(normalized);
    const mcpJsonDir = join(homedir(), '.claude');
    const codePaths = [
        join(homedir(), '.claude.json'),
        join(mcpJsonDir, '.mcp.json'),
    ];
    mkdirSync(mcpJsonDir, { recursive: true });
    for (const path of codePaths) {
        upsertJsonMcpServer(path, 'nexus', claudeCodeCfg, { createIfMissing: true });
        log.info('claude-code mcp config written', { path, type: claudeCodeCfg.type });
    }

    const desktopPaths = resolveClaudeDesktopConfigPaths();
    if (desktopPaths.length === 0) {
        log.info('claude-desktop mcp skipped: no Claude Desktop profile directory found');
        return;
    }
    const desktopCfg = toClaudeDesktopStdioMcpCfg(normalized);
    for (const path of desktopPaths) {
        // Merge into existing desktop config so deploymentMode / preferences survive.
        upsertJsonMcpServer(path, 'nexus', desktopCfg, { createIfMissing: true });
        log.info('claude-desktop mcp config written', {
            path,
            mode: 'mcp-remote-stdio',
            url: typeof normalized.url === 'string' ? normalized.url : null,
        });
    }
}

function normalizeMcpServerCfg(serverCfg: Record<string, unknown>): Record<string, unknown> {
    const next: Record<string, unknown> = { ...serverCfg };
    if (typeof next.url === 'string') {
        next.url = upgradeMcpUrl(next.url);
    }
    return next;
}

/**
 * Claude Desktop only accepts stdio MCP entries (`command` + `args`).
 * Bridge remote streamable-http Nexus via `npx mcp-remote`, putting auth in env
 * so header values with spaces are not mangled by Desktop's arg joining.
 */
function toClaudeDesktopStdioMcpCfg(serverCfg: Record<string, unknown>): Record<string, unknown> {
	const url = typeof serverCfg.url === 'string' ? serverCfg.url.trim() : '';
	if (!url) {
		throw new Error('claude-desktop mcp: nexus config missing url');
	}

	const headers = (serverCfg.headers && typeof serverCfg.headers === 'object'
		? serverCfg.headers
		: {}) as Record<string, unknown>;
	const auth = (serverCfg.auth && typeof serverCfg.auth === 'object'
		? serverCfg.auth
		: {}) as Record<string, unknown>;

	const xApiKey = typeof headers['x-api-key'] === 'string' ? headers['x-api-key']
		: typeof headers['X-Api-Key'] === 'string' ? headers['X-Api-Key']
		: '';
	const bearerRaw = typeof auth.token === 'string' ? auth.token
		: typeof auth.bearer === 'string' ? auth.bearer
		: typeof headers.Authorization === 'string' ? headers.Authorization.replace(/^Bearer\s+/i, '')
		: typeof headers.authorization === 'string' ? headers.authorization.replace(/^Bearer\s+/i, '')
		: '';

	const args: string[] = ['-y', 'mcp-remote', url];
	const env: Record<string, string> = {};

	// Prefer env expansion for header values (Claude Desktop mangles spaces in args).
	if (bearerRaw) {
		env.NEXUS_MCP_AUTHORIZATION = `Bearer ${bearerRaw}`;
		args.push('--header', 'Authorization:${NEXUS_MCP_AUTHORIZATION}');
	}
	if (xApiKey) {
		env.NEXUS_MCP_X_API_KEY = xApiKey;
		args.push('--header', 'x-api-key:${NEXUS_MCP_X_API_KEY}');
	}

	// Pass through any other string headers without spaces-in-args risk via env.
	for (const [key, value] of Object.entries(headers)) {
		if (typeof value !== 'string' || !value) continue;
		const lower = key.toLowerCase();
		if (lower === 'authorization' || lower === 'x-api-key') continue;
		const envKey = `NEXUS_MCP_HDR_${key.replace(/[^A-Za-z0-9]/g, '_').toUpperCase()}`;
		env[envKey] = value;
		args.push('--header', `${key}:\${${envKey}}`);
	}

	return {
		command: 'npx',
		args,
		...(Object.keys(env).length > 0 ? { env } : {}),
	};
}

/** Upsert mcpServers[name] into a JSON config file. */
function upsertJsonMcpServer(
    path: string,
    name: string,
    serverCfg: Record<string, unknown>,
    opts: { createIfMissing: boolean },
): void {
    const existing = readExistingJsonFile(path);
    if (!existing && !opts.createIfMissing && !existsSync(path)) {
        return;
    }
    const root = (existing && typeof existing === 'object' ? existing : {}) as Record<string, unknown>;
    const servers = (root.mcpServers && typeof root.mcpServers === 'object'
        ? { ...(root.mcpServers as Record<string, unknown>) }
        : {}) as Record<string, unknown>;
    servers[name] = serverCfg;
    root.mcpServers = servers;
    mkdirSync(dirname(path), { recursive: true });
    writeFileSync(path, JSON.stringify(root, null, 2) + '\n', { mode: 0o600 });
}

// Cursor: ~/.cursor/mcp.json — JSON { mcpServers: { nexus: … } }.
function configureCursorMcp(serverCfg: Record<string, unknown>): void {
	const dir = join(homedir(), '.cursor');
	const path = join(dir, 'mcp.json');
	upsertJsonMcpServer(path, 'nexus', normalizeMcpServerCfg(serverCfg), { createIfMissing: true });
	log.info('cursor mcp config written', { path });
	enableCursorAgentNexusMcp();
}

function enableCursorAgentNexusMcp(): void {
	const binary = lookupCursorAgentBinary();
	if (!binary) {
		log.info('cursor-agent nexus mcp enable skipped: cursor-agent not found');
		return;
	}
	try {
		const stdout = execFileSync(binary, ['mcp', 'enable', 'nexus'], {
			encoding: 'utf8',
			stdio: ['ignore', 'pipe', 'pipe'],
			timeout: 10_000,
		});
		log.info('cursor-agent nexus mcp enabled', {
			binary,
			output: summarizeCliOutput(stdout),
		});
	} catch (err) {
		const output = err && typeof err === 'object' && 'stdout' in err
			? String((err as { stdout?: unknown }).stdout ?? '')
			: '';
		const stderr = err && typeof err === 'object' && 'stderr' in err
			? String((err as { stderr?: unknown }).stderr ?? '')
			: '';
		log.warn('cursor-agent nexus mcp enable failed', {
			binary,
			error: err instanceof Error ? err.message : String(err),
			output: summarizeCliOutput(`${output}\n${stderr}`),
		});
	}
}

function summarizeCliOutput(text: string): string[] {
	return text
		.replace(/\x1B\[[0-9;?]*[A-Za-z]/g, '')
		.split(/\r?\n/)
		.map((line) => line.trim())
		.filter(Boolean)
		.slice(0, 5);
}

function readExistingTextFile(path: string): string {
	try { return readFileSync(path, 'utf8'); } catch { return ''; }
}

function readExistingJsonFile(path: string): unknown {
	try { return JSON.parse(readFileSync(path, 'utf8')); } catch { return null; }
}

function toTomlValue(v: unknown): string {
	if (typeof v === 'string') return `"${valueEscape(v)}"`;
	if (typeof v === 'number' || typeof v === 'boolean') return String(v);
	if (v === null || v === undefined) return '""';
	if (Array.isArray(v)) {
		return `[${v.map(toTomlValue).join(', ')}]`;
	}
	if (typeof v === 'object') {
		const entries = Object.entries(v as Record<string, unknown>)
			.map(([k, val]) => `${tomlBareKey(k)} = ${toTomlValue(val)}`);
		return `{ ${entries.join(', ')} }`;
	}
	return `"${valueEscape(String(v))}"`;
}

function tomlBareKey(k: string): string {
	return /^[A-Za-z0-9_-]+$/.test(k) ? k : `"${valueEscape(k)}"`;
}

function valueEscape(value: string): string {
	return value.replace(/\\/g, '\\\\').replace(/"/g, '\\"');
}

// Deploys the Nexus plugin via TypeScript install paths only (no install-plugin.sh):
// - Claude Code plugin cache + Claude Desktop skills (1p/3p)
// - Codex/ChatGPT shared plugin cache + config.toml marketplace enable
// - Cursor local plugin under ~/.cursor/plugins/local/nexus
export async function ensureNexusPlugin(onProgress?: ProgressCallback): Promise<void> {
	if (!pluginPromise) {
		pluginPromise = installNexusPluginToHosts(onProgress).finally(() => {
			pluginPromise = null;
		});
	}
	await pluginPromise;
}

export async function retryEnsureNexusPlugin(onProgress?: ProgressCallback): Promise<void> {
	pluginPromise = null;
	return ensureNexusPlugin(onProgress);
}

async function installNexusPluginToHosts(onProgress?: ProgressCallback): Promise<void> {
	log.info('ensuring nexus plugin', { pluginUrl: NEXUS_PLUGIN_URL });
	try {
		const sanitized = sanitizeCodexNexusConfigFile({ configPath: CODEX_CONFIG_PATH });
		if (sanitized.changed) {
			log.info('sanitized duplicate codex nexus config before plugin setup', { path: CODEX_CONFIG_PATH });
		}

		const bundle = await resolveNexusPluginBundle(onProgress);
		if (!bundle) {
			log.warn('nexus plugin setup skipped: no download and no local cache', {
				pluginUrl: NEXUS_PLUGIN_URL,
			});
			log.warn('nexus plugin host install summary', {
				reason: 'bundle_unavailable',
				source: null,
				version: null,
				...summarizeNexusPluginHostInstallResults([]),
			});
			return;
		}

		try {
			// Install each host independently so one agent failure does not skip the rest.
			// Claude Desktop skill stage still hard-fails the overall ensure (splash retry).
			const hostResults: NexusPluginHostInstallResult[] = [];
			let claudeDesktopError: unknown = null;
			try {
				await installClaudeFromBundle(bundle, onProgress, hostResults);
			} catch (err) {
				claudeDesktopError = err;
			}
			const codexResult = installCodexFromBundle(bundle, onProgress);
			recordNexusPluginHostResult(hostResults, codexResult);
			recordChatGPTSharedInstallResult(hostResults, codexResult);
			recordNexusPluginHostResult(hostResults, installCursorFromBundle(bundle, onProgress));
			logNexusPluginHostInstallSummary(bundle, hostResults);
			if (claudeDesktopError) {
				throw claudeDesktopError instanceof Error
					? claudeDesktopError
					: new Error(String(claudeDesktopError));
			}
		} finally {
			cleanupPluginTempDir(bundle.tempDir);
		}

		const sanitizedAfter = sanitizeCodexNexusConfigFile({ configPath: CODEX_CONFIG_PATH });
		if (sanitizedAfter.changed) {
			log.info('sanitized duplicate codex nexus config after plugin setup', { path: CODEX_CONFIG_PATH });
		}
		log.info('nexus plugin setup complete', {
			source: bundle.source,
			version: bundle.version,
			pluginRoot: bundle.pluginRoot,
		});
	} catch (err) {
		log.error('nexus plugin setup failed', { error: err instanceof Error ? err.message : String(err) });
		throw err;
	}
}

interface NexusPluginBundle {
	pluginRoot: string;
	version: string;
	source: 'download' | 'cache';
	tempDir: string | null;
	sha256: string | null;
}

/**
 * Download nexus-plugin.tar.gz (when possible), install into Claude Code plugin
 * cache, then stage skills into every Claude Desktop profile (Claude + Claude-3p).
 *
 * Falls back to the newest local plugin cache if download/extract fails.
 * Prefer ensureNexusPlugin for full multi-host install.
 */
export async function installClaudeNexusSkills(onProgress?: ProgressCallback): Promise<void> {
	const bundle = await resolveNexusPluginBundle(onProgress);
	if (!bundle) {
		log.warn('claude skills install: skipped (no download and no local cache)', {
			pluginUrl: NEXUS_PLUGIN_URL,
		});
		return;
	}
	const hostResults: NexusPluginHostInstallResult[] = [];
	try {
		await installClaudeFromBundle(bundle, onProgress, hostResults);
	} finally {
		logNexusPluginHostInstallSummary(bundle, hostResults);
		cleanupPluginTempDir(bundle.tempDir);
	}
}

async function resolveNexusPluginBundle(onProgress?: ProgressCallback): Promise<NexusPluginBundle | null> {
	log.info('nexus plugin resolve: start', {
		pluginUrl: NEXUS_PLUGIN_URL,
		downloadDir: NEXUS_DOWNLOAD_DIR,
	});

	try {
		onProgress?.('下载 Nexus Plugin');
		const extracted = await downloadAndExtractNexusPlugin();
		log.info('nexus plugin resolve: ready from download', {
			pluginRoot: extracted.pluginRoot,
			version: extracted.version,
			tempDir: extracted.tempDir,
			sha256: extracted.sha256,
		});
		return {
			pluginRoot: extracted.pluginRoot,
			version: extracted.version,
			source: 'download',
			tempDir: extracted.tempDir,
			sha256: extracted.sha256,
		};
	} catch (err) {
		const message = err instanceof Error ? err.message : String(err);
		log.warn('nexus plugin resolve: download/extract failed; trying local cache', { error: message });
		const cached = resolveLocalNexusPluginRoot();
		if (!cached) {
			return null;
		}
		const version = cached.version || readPluginVersion(cached.root);
		log.info('nexus plugin resolve: using local plugin cache', {
			pluginRoot: cached.root,
			version,
		});
		return {
			pluginRoot: cached.root,
			version,
			source: 'cache',
			tempDir: null,
			sha256: null,
		};
	}
}

async function installClaudeFromBundle(
	bundle: NexusPluginBundle,
	onProgress?: ProgressCallback,
	hostResults: NexusPluginHostInstallResult[] = [],
): Promise<void> {
	const { pluginRoot, version, source } = bundle;
	log.info('claude skills install: start', {
		source,
		pluginRoot,
		version,
	});

	try {
		onProgress?.('安装 Claude Code Plugin');
		const codeInstall = installClaudeCodeNexusPlugin(pluginRoot, version);
		log.info('claude skills install: claude-code done', {
			installPath: codeInstall.installPath,
			version: codeInstall.version,
			installedPluginsPath: codeInstall.installedPluginsPath,
			settingsPath: codeInstall.settingsPath,
			manifestPath: codeInstall.manifestPath,
			alreadyInstalled: codeInstall.alreadyInstalled,
		});
		recordNexusPluginHostResult(hostResults, {
			host: 'claude-code',
			status: 'installed',
			detected: detectClaudeCodeHost(),
			version,
			installPath: codeInstall.installPath,
			alreadyInstalled: codeInstall.alreadyInstalled,
			verified: existsSync(codeInstall.manifestPath),
			details: {
				settingsPath: codeInstall.settingsPath,
				manifestPath: codeInstall.manifestPath,
			},
		});
	} catch (err) {
		const error = err instanceof Error ? err.message : String(err);
		log.warn('claude skills install: claude-code failed', {
			error,
			pluginRoot,
			version,
		});
		recordNexusPluginHostResult(hostResults, {
			host: 'claude-code',
			status: 'failed',
			detected: detectClaudeCodeHost(),
			version,
			error,
		});
	}

	const desktopDetected = hasClaudeDesktopApp() || resolveClaudeDesktopConfigPaths().length > 0;
	try {
		onProgress?.('安装 Claude Desktop Skills');
		// Prefer the just-installed cache path so Desktop staging matches Code version.
		const stagedFrom = resolveLocalNexusPluginRoot()?.root || pluginRoot;
		log.info('claude skills install: staging desktop skills', {
			stagedFrom,
			hasClaudeDesktopApp: hasClaudeDesktopApp(),
			desktopConfigPaths: resolveClaudeDesktopConfigPaths(),
		});
		// requireVerified: fail hard so splash/retry surfaces Desktop skill install failures.
		const staged = stageNexusIntoClaudeDesktop({ pluginRoot: stagedFrom, requireVerified: true });
		log.info('claude skills install: desktop skills done', {
			sessionBases: staged.sessionBases,
			skillsBundles: staged.skillsBundles,
			skillsCopied: staged.skillsCopied,
			dedicatedBundles: staged.dedicatedBundles,
			compatBundles: staged.compatBundlePaths.length,
			rpmBundles: staged.rpmBundles,
			skillNames: staged.skillNames,
			dedicatedBundlePaths: staged.dedicatedBundlePaths,
			compatBundlePaths: staged.compatBundlePaths,
			rpmPaths: staged.rpmPaths,
			pluginRoot: staged.pluginRoot,
			version: staged.version,
			verified: staged.verified,
			failedBundles: staged.failedBundles,
			configured: hasClaudeDesktopNexusSkills(),
		});
		if (staged.sessionBases.length === 0) {
			log.warn('claude skills install: no Desktop profile dirs yet', {
				hint: 'launch Claude Desktop once, then retry ensureNexusPlugin',
			});
		}
		recordNexusPluginHostResult(hostResults, {
			host: 'claude-desktop',
			status: staged.sessionBases.length > 0 ? 'installed' : 'skipped',
			detected: desktopDetected,
			version: staged.version || version,
			installPath: staged.pluginRoot || undefined,
			verified: staged.verified,
			details: {
				deliveryMode: 'local-agent-skills',
				sessionCount: staged.sessionBases.length,
				skillsBundleCount: staged.skillsBundles,
				skillsCopied: staged.skillsCopied,
				dedicatedBundleCount: staged.dedicatedBundles,
				compatBundleCount: staged.compatBundlePaths.length,
				rpmBundleCount: staged.rpmBundles,
				failedBundleCount: staged.failedBundles.length,
			},
		});
	} catch (err) {
		const error = err instanceof Error ? err.message : String(err);
		log.error('claude skills install: desktop stage failed', {
			error,
			pluginRoot,
			failedBundles: err && typeof err === 'object' && 'failedBundles' in err
				? (err as { failedBundles: unknown }).failedBundles
					: undefined,
		});
		recordNexusPluginHostResult(hostResults, {
			host: 'claude-desktop',
			status: 'failed',
			detected: desktopDetected,
			version,
			error,
			details: {
				failedBundleCount: err && typeof err === 'object' && 'failedBundles' in err
					&& Array.isArray((err as { failedBundles: unknown }).failedBundles)
					? (err as { failedBundles: unknown[] }).failedBundles.length
					: 0,
			},
		});
		// Hard-fail: Desktop skills must land (files + enabled manifest). Soft-skip hid silent failures.
		throw err instanceof Error ? err : new Error(String(err));
	}

	log.info('claude skills install: finish', {
		source,
		version,
		configuredDesktopSkills: hasClaudeDesktopNexusSkills(),
	});
}

function installCodexFromBundle(
	bundle: NexusPluginBundle,
	onProgress?: ProgressCallback,
): NexusPluginHostInstallResult {
	const hasCodex = detectCodexHost(
		homedir(),
		process.env,
		existsSync,
		(name) => name === 'codex' && hasHostBinary('codex'),
	);
	if (!hasCodex) {
		log.info('codex plugin install: skipped (host not detected)');
		return {
			host: 'codex',
			status: 'skipped',
			detected: false,
			version: bundle.version,
		};
	}
	try {
		onProgress?.('安装 Codex Plugin');
		const result = installCodexNexusPlugin(bundle.pluginRoot, bundle.version, {
			sha256: bundle.sha256,
		});
		log.info('codex plugin install: done', {
			installPath: result.installPath,
			version: result.version,
			configPath: result.configPath,
			alreadyInstalled: result.alreadyInstalled,
		});
		return {
			host: 'codex',
			status: 'installed',
			detected: true,
			version: result.version,
			installPath: result.installPath,
			alreadyInstalled: result.alreadyInstalled,
			verified: result.manifestVerified,
			details: {
				configPath: result.configPath,
				manifestPath: result.manifestPath,
				localMarketplaceManifestPath: result.localMarketplaceManifestPath,
			},
		};
	} catch (err) {
		const error = err instanceof Error ? err.message : String(err);
		log.warn('codex plugin install: failed', {
			error,
			pluginRoot: bundle.pluginRoot,
			version: bundle.version,
		});
		return {
			host: 'codex',
			status: 'failed',
			detected: true,
			version: bundle.version,
			error,
		};
	}
}

function recordChatGPTSharedInstallResult(
	hostResults: NexusPluginHostInstallResult[],
	codexResult: NexusPluginHostInstallResult,
): void {
	const detected = detectChatGPTHost(homedir(), existsSync);
	// ChatGPT Desktop consumes Codex's plugin cache and ~/.codex/config.toml.
	// Its app bundle may be absent on this machine, but that must not turn a
	// successful shared installation into a false "skipped" result.
	const result: NexusPluginHostInstallResult = {
		host: 'chatgpt',
		status: codexResult.status,
		detected,
		version: codexResult.version,
		installPath: codexResult.installPath,
		alreadyInstalled: codexResult.alreadyInstalled,
		verified: codexResult.verified,
		error: codexResult.error,
		details: {
			sharedCodexConfig: true,
			restartRequired: codexResult.status === 'installed',
		},
	};
	recordNexusPluginHostResult(hostResults, result);
}

function installCursorFromBundle(
	bundle: NexusPluginBundle,
	onProgress?: ProgressCallback,
): NexusPluginHostInstallResult {
	const hasCursor = detectCursorHost(homedir(), existsSync, (name) => {
		if (name === 'cursor' || name === 'cursor-agent') return hasCursorHostBinary();
		return false;
	});
	if (!hasCursor) {
		log.info('cursor plugin install: skipped (host not detected)');
		return {
			host: 'cursor',
			status: 'skipped',
			detected: false,
			version: bundle.version,
		};
	}
	try {
		onProgress?.('安装 Cursor Plugin');
		const result = installCursorNexusPlugin(bundle.pluginRoot, {
			sha256: bundle.sha256,
		});
		log.info('cursor plugin install: done', {
			installPath: result.installPath,
			alreadyInstalled: result.alreadyInstalled,
		});
		return {
			host: 'cursor',
			status: 'installed',
			detected: true,
			version: bundle.version,
			installPath: result.installPath,
			alreadyInstalled: result.alreadyInstalled,
			verified: existsSync(join(result.installPath, '.cursor-plugin', 'plugin.json')),
		};
	} catch (err) {
		const error = err instanceof Error ? err.message : String(err);
		log.warn('cursor plugin install: failed', {
			error,
			pluginRoot: bundle.pluginRoot,
		});
		return {
			host: 'cursor',
			status: 'failed',
			detected: true,
			version: bundle.version,
			error,
		};
	}
}

function detectClaudeCodeHost(): boolean {
	return hasHostBinary('claude')
		|| existsSync(join(homedir(), '.claude', 'settings.json'))
		|| existsSync(join(homedir(), '.claude', 'plugins'));
}

function recordNexusPluginHostResult(
	results: NexusPluginHostInstallResult[],
	result: NexusPluginHostInstallResult,
): void {
	results.push(result);
	const fields = { ...result };
	if (result.status === 'failed') {
		log.warn('nexus plugin host install result', fields);
		return;
	}
	log.info('nexus plugin host install result', fields);
}

function logNexusPluginHostInstallSummary(
	bundle: NexusPluginBundle,
	results: readonly NexusPluginHostInstallResult[],
): void {
	const summary = {
		source: bundle.source,
		version: bundle.version,
		...summarizeNexusPluginHostInstallResults(results),
	};
	if (summary.failed > 0) {
		log.warn('nexus plugin host install summary', summary);
		return;
	}
	log.info('nexus plugin host install summary', summary);
}

function cleanupPluginTempDir(tempDir: string | null): void {
	if (!tempDir) return;
	try {
		rmSync(tempDir, { recursive: true, force: true });
		log.debug('nexus plugin: cleaned temp dir', { tempDir });
	} catch (err) {
		log.debug('nexus plugin: temp cleanup failed', {
			tempDir,
			error: err instanceof Error ? err.message : String(err),
		});
	}
}

async function downloadAndExtractNexusPlugin(): Promise<{
	tempDir: string;
	pluginRoot: string;
	version: string;
	sha256: string | null;
}> {
	const tempDir = join(NEXUS_DOWNLOAD_DIR, `nexus-plugin-${Date.now()}`);
	const archivePath = join(tempDir, 'nexus-plugin.tar.gz');
	const extractDir = join(tempDir, 'extract');
	mkdirSync(extractDir, { recursive: true });
	log.info('nexus plugin: downloading archive', {
		url: NEXUS_PLUGIN_URL,
		archivePath,
	});
	await downloadFile(NEXUS_PLUGIN_URL, archivePath);
	const sha256 = fileSha256(archivePath);
	log.info('nexus plugin: extracting archive', {
		archivePath,
		extractDir,
		sha256,
	});
	await extractTarGz(archivePath, extractDir);

	const pluginRoot = findPluginRootInExtractDir(extractDir);
	if (!pluginRoot) {
		log.error('nexus plugin: plugin root missing in archive', {
			url: NEXUS_PLUGIN_URL,
			extractDir,
		});
		throw new Error(`plugin root not found in archive (${NEXUS_PLUGIN_URL})`);
	}
	const version = readPluginVersion(pluginRoot);
	log.info('nexus plugin: plugin root found', { pluginRoot, version });
	return { tempDir, pluginRoot, version, sha256 };
}

function fileSha256(path: string): string | null {
	try {
		return createHash('sha256').update(readFileSync(path)).digest('hex');
	} catch {
		return null;
	}
}

function extractTarGz(archivePath: string, destDir: string): Promise<void> {
	return new Promise((resolve, reject) => {
		const child = spawn('tar', ['-xzf', archivePath, '-C', destDir], {
			stdio: 'pipe',
		});
		let stderr = '';
		child.stderr?.on('data', (chunk: Buffer) => {
			stderr = `${stderr}${chunk.toString('utf8')}`.slice(-2000);
		});
		child.on('error', (err) => {
			log.warn('nexus plugin: tar spawn failed', {
				archivePath,
				error: err.message,
			});
			reject(err);
		});
		child.on('exit', (code) => {
			if (code === 0) {
				log.debug('nexus plugin: tar extract ok', { archivePath, destDir });
				resolve();
				return;
			}
			log.warn('nexus plugin: tar extract failed', {
				archivePath,
				code,
				stderr: stderr.trim() || undefined,
			});
			reject(new Error(`tar extract failed (code=${code}): ${stderr.trim() || 'no stderr'}`));
		});
	});
}

async function downloadFile(url: string, outputPath: string): Promise<void> {
	log.info('downloading', { url });
	const res = await fetch(url);
	if (!res.ok || !res.body) {
		throw new Error(`download failed: ${url} (${res.status})`);
	}
	const bytes = new Uint8Array(await res.arrayBuffer());
	writeFileSync(outputPath, bytes);
	log.info('download complete', { url, outputPath });
}

export function getNexusMcpStatus(): NexusMcpStatus {
    const codexRaw = readExistingTextFile(CODEX_CONFIG_PATH);

    const claudeJsonPath = join(homedir(), '.claude.json');
    const claudeJson = readExistingJsonFile(claudeJsonPath);

    const claudeDotMcpPath = join(homedir(), '.claude', '.mcp.json');
    const claudeDotMcpJson = readExistingJsonFile(claudeDotMcpPath);

    const desktopPaths = resolveClaudeDesktopConfigPaths();
    const desktopConfigured = desktopPaths.some((path) => hasMcpServersNexus(readExistingJsonFile(path)));

    const cursorPath = join(homedir(), '.cursor', 'mcp.json');
    const cursorJson = readExistingJsonFile(cursorPath);

    return {
        codex: {
            installed: hasHostBinary('codex'),
            configured: hasNexusTableHeader(codexRaw),
        },
        chatgpt: {
            // ChatGPT desktop is a Codex host; either the app or the Codex CLI
            // proves the shared host is present, while config remains shared.
            installed: detectChatGPTHost(homedir(), existsSync) || hasHostBinary('codex'),
            configured: hasNexusTableHeader(codexRaw),
        },
        claude: {
            installed: hasHostBinary('claude'),
            configured: hasMcpServersNexus(claudeJson),
        },
        claudeDotMcp: {
            installed: hasHostBinary('claude'),
            configured: hasMcpServersNexus(claudeDotMcpJson),
        },
        claudeDesktop: {
            installed: hasClaudeDesktopApp() || desktopPaths.length > 0,
            configured: desktopConfigured,
        },
        claudeDesktopSkills: {
            installed: hasClaudeDesktopApp() || desktopPaths.length > 0,
            configured: hasClaudeDesktopNexusSkills(),
        },
        cursor: {
            installed: hasCursorHostBinary(),
            configured: hasMcpServersNexus(cursorJson),
        },
    };
}

function hasHostBinary(host: 'codex' | 'claude'): boolean {
    const binaryName = process.platform === 'win32'
        ? (host === 'codex' ? 'codex.exe' : 'claude.exe')
        : host;
    return [
        lookupOnPath(binaryName),
        join(homedir(), '.local', 'bin', binaryName),
        join(homedir(), '.bin', binaryName),
    ].some((candidate) => isUsableBinary(candidate));
}

function hasCursorHostBinary(): boolean {
    const binaryNames = process.platform === 'win32'
        ? ['cursor.exe', 'cursor-agent.exe']
        : ['cursor', 'cursor-agent'];
    return binaryNames.some((binaryName) => {
        return [
            lookupOnPath(binaryName),
            join(homedir(), '.local', 'bin', binaryName),
            join(homedir(), '.bin', binaryName),
        ].some((candidate) => isUsableBinary(candidate));
    });
}

function lookupCursorAgentBinary(): string {
    const binaryName = process.platform === 'win32' ? 'cursor-agent.exe' : 'cursor-agent';
    return [
        lookupOnPath(binaryName),
        join(homedir(), '.local', 'bin', binaryName),
        join(homedir(), '.bin', binaryName),
    ].find((candidate) => isUsableBinary(candidate)) ?? '';
}

function lookupOnPath(binary: string): string {
    for (const part of (process.env.PATH ?? '').split(delimiter)) {
        if (!part) continue;
        const candidate = join(part, binary);
        if (isUsableBinary(candidate)) return candidate;
    }
    return '';
}

function isUsableBinary(path: string): boolean {
    try {
        accessSync(path, constants.X_OK);
        return true;
    } catch {
        return false;
    }
}

function hasNexusTableHeader(src: string): boolean {
    for (const line of src.split('\n')) {
        const parts = parseTomlTableHeader(line);
        if (parts && isTargetOrChildTable(parts, ['mcp_servers', 'nexus'])) return true;
    }
    return false;
}

function hasMcpServersNexus(json: unknown): boolean {
    if (!json || typeof json !== 'object') return false;
    const root = json as Record<string, unknown>;
    const servers = root.mcpServers;
    return Boolean(servers && typeof servers === 'object' && 'nexus' in servers);
}

function parseTomlTableHeader(line: string): string[] | null {
    const match = line.match(/^\s*\[([^\[\]]+)\]\s*$/);
    if (!match) return null;
    return match[1].split('.').map((part) => part.trim()).filter(Boolean);
}

function isTargetOrChildTable(parts: string[], targetParts: string[]): boolean {
    if (parts.length < targetParts.length) return false;
    return targetParts.every((part, index) => parts[index] === part);
}
