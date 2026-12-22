import { app } from 'electron';
import { execFile, spawn } from 'node:child_process';
import { accessSync, existsSync, constants, createWriteStream, mkdirSync, readFileSync, rmSync, statSync } from 'node:fs';
import { homedir } from 'node:os';
import { join } from 'node:path';
import { Readable } from 'node:stream';
import { pipeline } from 'node:stream/promises';
import { promisify } from 'node:util';
import { connectGateway } from './gateway-connection';
import { BUILD } from './build-info';
import { createLogger } from './logger';

const log = createLogger('gateway');
const execFileAsync = promisify(execFile);
export type ProgressCallback = (phase: string) => void;

export interface GatewayInfo {
	baseUrl: string;
	token: string;
	running: boolean;
}

const DEFAULT_GATEWAY_PORT = 18082;
const DEFAULT_GATEWAY_URL = `http://127.0.0.1:${DEFAULT_GATEWAY_PORT}`;
const DEFAULT_GATEWAY_INSTALL_BASE =
	'https://test-gateio-admin.s3.ap-northeast-1.amazonaws.com/prod/codriver-gateway/install';
const DEFAULT_GATEWAY_BACKEND_URL = 'http://gate-codriver.fulltrust.link';
const DEFAULT_GATEWAY_ALLOWED_ORIGINS = [
	'http://127.0.0.1:5173',
	'http://localhost:5173',
	'https://gate-codriver-test.gatexsecurity.com',
	'https://gate-codriver.gatexsecurity.com',
] as const;

interface GatewayRemoteConfig {
	gatewayUrl: string;
	installCommand: string;
	uninstallCommand: string;
	installZipUrl: string;
	startCommand: string;
	platform: string;
	arch: string;
}

let info: GatewayInfo = { baseUrl: DEFAULT_GATEWAY_URL, token: '', running: false };
let installPromise: Promise<string | null> | null = null;
let ensurePromise: Promise<GatewayInfo> | null = null;
let installHandledInSession = false;
let remoteConfigPromise: Promise<GatewayRemoteConfig | null> | null = null;

function parseAllowedOrigins(origins: string | readonly string[] | null | undefined): string[] {
	if (Array.isArray(origins)) return normalizeAllowedOrigins(origins);
	if (typeof origins !== 'string') return [];
	return normalizeAllowedOrigins(origins.split(','));
}

export function getGatewayInfo(): GatewayInfo {
	return info;
}

function normalizeAllowedOrigins(origins: readonly string[]): string[] {
	const seen = new Set<string>();
	const normalized: string[] = [];
	for (const origin of origins) {
		const value = origin.trim();
		if (!value || seen.has(value)) continue;
		seen.add(value);
		normalized.push(value);
	}
	return normalized;
}

/**
 * Ensure the local codriver-gateway (Go binary at ~/.local/bin/codriver-gateway)
 * is running.
 *
 * If the binary is not found, falls back to the current passive behaviour
 * (read AICP_GATEWAY_URL / BRIDGE_SHARED_SECRET env vars, running: false).
 */
export async function ensureGateway(onProgress?: ProgressCallback): Promise<GatewayInfo> {
	if (ensurePromise) return ensurePromise;
	ensurePromise = ensureGatewayInternal(onProgress ?? (() => {})).finally(() => {
		ensurePromise = null;
	});
	return ensurePromise;
}

export async function retryEnsureGateway(onProgress?: ProgressCallback): Promise<GatewayInfo> {
	ensurePromise = null;
	installPromise = null;
	remoteConfigPromise = null;
	return ensureGateway(onProgress);
}

function readGatewaySecret(configured?: string): string {
 try { return readFileSync(join(homedir(), '.gate-codriver/bridge-token'), 'utf8').trim(); }
 catch { return configured || process.env.BRIDGE_SHARED_SECRET || ''; }
}

async function ensureGatewayInternal(onProgress: ProgressCallback): Promise<GatewayInfo> {
 const remoteConfig = await getRemoteGatewayConfig();
 // Prefer the installed configuration: switching entry points must not rebind
 // accounts or silently overwrite the environment selected by the installer.
 const configPath = join(homedir(), '.gate-codriver/config.json');
 let installed: { Port?: number; SharedSecret?: string } = {};
 try { installed = JSON.parse(readFileSync(configPath, 'utf8')); } catch { /* first install */ }
 const baseUrl = process.env.AICP_GATEWAY_URL || (installed.Port ? `http://127.0.0.1:${installed.Port}` : remoteConfig?.gatewayUrl?.trim()) || DEFAULT_GATEWAY_URL;
 info = { baseUrl, token: readGatewaySecret(installed.SharedSecret), running: false };
 await connectGateway({
  probe: () => waitHealthy(baseUrl, 1),
  install: () => resolveOrInstallGatewayBinary(remoteConfig, onProgress),
  start: async binary => {
   onProgress('连接本机服务');
   try { await execFileAsync(binary, ['start', '--help'], { timeout: 10000 }); }
   catch { throw new Error('旧版本需要更新，请在本机连接中运行兼容安装命令；已有配置和账号连接会保留'); }
   await execFileAsync(binary, ['start'], { timeout: 60000 });
  },
 });
 try { installed = JSON.parse(readFileSync(configPath, 'utf8')); } catch { /* external service */ }
 info = { baseUrl, token: readGatewaySecret(installed.SharedSecret), running: true };
 return info;
}

/**
 * Install gateway skills (SKILL.md → ~/.claude/skills/, ~/.cursor/skills/, ~/.codex/skills/).
 * Fire-and-forget Gateway CLI setup.
 *
 * Delegates to `codriver-gateway service install --no-service` which handles:
 *   - skill copy from disk (preferred) or S3 download (fallback)
 *   - PATH ensure (~/.local/bin)
 *   - skips system service registration (--no-service)
 */
export function installGatewaySkills(): void {
	if (installHandledInSession) {
		log.info('skills install already covered by auto-install; skipping');
		return;
	}

	const binary = resolveGatewayBinary();
	if (!binary) {
		log.warn('binary not found; skipping skills install');
		return;
	}

	const port = resolveGatewayPort();
	const serverUrl =
		process.env.CODRIVER_BACKEND_URL ?? process.env.AICP_BACKEND_URL ?? BUILD.apiBase ?? 'http://127.0.0.1:3460';

	const env = {
		...process.env,
		CODRIVER_GATEWAY_PORT: String(port),
		CODRIVER_BACKEND_URL: serverUrl,
	};

	try {
		const child = spawn(binary, ['service', 'install', '--no-service'], {
			cwd: app.getPath('userData'),
			env,
			stdio: 'inherit',
		});
		child.on('exit', (code) => {
			if (code === 0) log.info('skills install complete');
			else log.warn('skills install exited', code);
		});
		child.on('error', (err) => log.warn('skills install spawn failed', err));
	} catch (err) {
		log.warn('skills install spawn error', err);
	}
}

async function resolveOrInstallGatewayBinary(
	remoteConfig: GatewayRemoteConfig | null,
	onProgress: ProgressCallback,
): Promise<string | null> {
	const override = process.env.AICP_GATEWAY_ENTRY;
	if (override && isUsableBinary(override)) return override;

	const existing = resolveGatewayBinary();
	if (existing) return existing; // Updates are explicit and use Gateway's guarded updater.

	if (!isAutoInstallSupported()) {
		log.warn('auto-install unsupported on', process.platform, process.arch);
		return null;
	}
	if (!installPromise) {
		installPromise = installGatewayBinary(remoteConfig, onProgress);
	}
	return installPromise;
}

async function installGatewayBinary(
	remoteConfig: GatewayRemoteConfig | null,
	onProgress: ProgressCallback,
): Promise<string | null> {
	const target = gatewayBinaryPath();
	const tempRoot = join(app.getPath('temp'), `codriver-gateway-install-${Date.now()}`);
	const zipPath = join(tempRoot, gatewayZipFileName());
	const unpackDir = join(tempRoot, 'codriver');
	const zipUrl = remoteConfig?.installZipUrl.trim() || resolveGatewayZipUrl();
	const serviceBackendUrl =
		process.env.CODRIVER_BACKEND_URL?.trim() ||
		process.env.AICP_BACKEND_URL?.trim() ||
		readBackendUrlFromCommand(remoteConfig?.startCommand ?? '') ||
		resolveGatewayBackendUrl();
	const serviceAllowedOrigins =
		readAllowedOriginsFromCommand(remoteConfig?.startCommand ?? '') ??
		resolveGatewayAllowedOrigins();

	try {
		log.info('gateway missing; starting auto-install');
		mkdirSync(unpackDir, { recursive: true });

		onProgress('下载网关程序');
		await downloadFile(zipUrl, zipPath);
		onProgress('解压安装');
		await runCommand('unzip', ['-o', zipPath, '-d', unpackDir]);

		const extractedBinary = join(
			unpackDir,
			process.platform === 'win32' ? 'codriver-gateway.exe' : 'codriver-gateway',
		);
		if (!isUsableBinary(extractedBinary)) {
			throw new Error(`extracted binary missing: ${extractedBinary}`);
		}

		onProgress('配置服务');
        // The Web package and desktop use the same guarded installer. It owns
        // rollback, locking and legacy migration; never overwrite a concurrent install.
        const concurrent = resolveGatewayBinary();
        if (concurrent) return concurrent;
        const installer = join(unpackDir, 'install.sh');
        if (!existsSync(installer)) throw new Error('安装包缺少兼容安装入口，请联系管理员更新发布包');
        const installArgs = [installer, '--backend-url', serviceBackendUrl];
        if (serviceAllowedOrigins) installArgs.push('--allowed-origins', serviceAllowedOrigins, '--conversation-allowed-origins', serviceAllowedOrigins);
        await runCommand('/bin/bash', installArgs);

		if (!isUsableBinary(target)) {
			throw new Error(`installed binary missing: ${target}`);
		}

		installHandledInSession = true;
		log.info('gateway auto-install complete');
		return target;
	} catch (err) {
		log.error('gateway auto-install failed', err);
		return null;
	} finally {
		try {
			rmSync(tempRoot, { recursive: true, force: true });
		} catch {
			/* best effort */
		}
	}
}

function resolveGatewayBinary(): string | null {
	const override = process.env.AICP_GATEWAY_ENTRY;
	if (override && isUsableBinary(override)) return override;

	const standard = gatewayBinaryPath();
	if (isUsableBinary(standard)) return standard;

	return null;
}

function gatewayBinaryPath(): string {
	const binName = process.platform === 'win32' ? 'codriver-gateway.exe' : 'codriver-gateway';
	return join(homedir(), '.local', 'bin', binName);
}

function isUsableBinary(path: string): boolean {
	try {
		accessSync(path, constants.X_OK);
		const stat = statSync(path);
		if (!stat.isFile() || stat.size <= 0) return false;
		return true;
	} catch {
		return false;
	}
}

function resolveGatewayPort(): number {
	const raw = process.env.AICP_GATEWAY_PORT ?? process.env.CODRIVER_GATEWAY_PORT ?? '';
	const port = Number.parseInt(raw, 10);
	return Number.isFinite(port) && port > 0 && port < 65536 ? port : DEFAULT_GATEWAY_PORT;
}

export function getConfiguredGatewayPort(): number {
	return resolveGatewayPort();
}

function resolveGatewayBackendUrl(): string {
	return (
		process.env.CODRIVER_BACKEND_URL ??
		process.env.AICP_BACKEND_URL ??
		BUILD.apiBaseUnauth ??
		BUILD.apiBase ??
		DEFAULT_GATEWAY_BACKEND_URL
	);
}

function resolveGatewayAllowedOrigins(): string {
	return process.env.CODRIVER_ALLOWED_ORIGINS ?? DEFAULT_GATEWAY_ALLOWED_ORIGINS.join(',');
}

function isAutoInstallSupported(): boolean {
	return process.platform === 'darwin' && ['arm64', 'x64'].includes(process.arch);
}

function gatewayZipFileName(): string {
	if (process.platform === 'darwin' && ['arm64', 'x64'].includes(process.arch)) return `codriver-gateway-darwin-${normalizeClientArch(process.arch)}.zip`;
	throw new Error(`unsupported gateway package for ${process.platform}/${process.arch}`);
}

function resolveGatewayInstallBase(): string {
	return process.env.CODRIVER_GATEWAY_INSTALL_BASE_URL ?? DEFAULT_GATEWAY_INSTALL_BASE;
}

function resolveGatewayZipUrl(): string {
	return process.env.CODRIVER_GATEWAY_ZIP_URL ?? `${resolveGatewayInstallBase()}/${gatewayZipFileName()}`;
}

async function downloadFile(url: string, outputPath: string): Promise<void> {
	log.info('downloading', url);
	const res = await fetch(url);
	if (!res.ok || !res.body) {
		throw new Error(`download failed: ${url} (${res.status})`);
	}
	await pipeline(
		Readable.fromWeb(res.body as unknown as Parameters<typeof Readable.fromWeb>[0]),
		createWriteStream(outputPath),
	);
}

async function runCommand(
	command: string,
	args: string[],
	options: { ignoreExitCode?: boolean } = {},
): Promise<void> {
	await new Promise<void>((resolve, reject) => {
		const child = spawn(command, args, {
			cwd: app.getPath('userData'),
			env: process.env,
			stdio: 'inherit',
		});
		child.on('error', reject);
		child.on('exit', (code) => {
			if (code === 0 || options.ignoreExitCode) {
				resolve();
				return;
			}
			reject(new Error(`${command} exited with code ${code}`));
		});
	});
}

async function getRemoteGatewayConfig(): Promise<GatewayRemoteConfig | null> {
	if (!remoteConfigPromise) {
		remoteConfigPromise = fetchRemoteGatewayConfig().catch((error) => {
			log.warn('failed to fetch remote gateway config', {
				error: error instanceof Error ? error.message : String(error),
			});
			return null;
		});
	}
	return remoteConfigPromise;
}

async function fetchRemoteGatewayConfig(): Promise<GatewayRemoteConfig | null> {
	const endpoint = resolveGatewayConfigEndpoint();
	if (!endpoint) return null;

	log.info('fetching remote gateway config', { endpoint });
	const res = await fetch(endpoint, {
		signal: AbortSignal.timeout(10000),
		headers: {
			'X-Client-Arch': normalizeClientArch(process.arch),
			'X-Client-Origin': BUILD.webUrl,
			'User-Agent': `codriver-desktop/${BUILD.version || '0.0.0'} (${process.platform}; ${process.arch})`,
		},
	});
	if (!res.ok) {
		throw new Error(`gateway config request failed: ${res.status}`);
	}

	const payload = (await res.json()) as {
		code?: number;
		message?: string;
		data?: {
			gateway_url?: string;
			install_command?: string;
			uninstall_command?: string;
			install_zip_url?: string;
			start_command?: string;
			platform?: string;
			arch?: string;
		};
	};
	if ((payload.code ?? 0) !== 200 || !payload.data) {
		throw new Error(`gateway config payload invalid: ${JSON.stringify(payload)}`);
	}

	const config: GatewayRemoteConfig = {
		gatewayUrl: payload.data.gateway_url?.trim() || DEFAULT_GATEWAY_URL,
		installCommand: payload.data.install_command?.trim() || '',
		uninstallCommand: payload.data.uninstall_command?.trim() || '',
		installZipUrl: payload.data.install_zip_url?.trim() || '',
		startCommand: payload.data.start_command?.trim() || '',
		platform: payload.data.platform?.trim() || process.platform,
		arch: payload.data.arch?.trim() || normalizeClientArch(process.arch),
	};
	log.info('remote gateway config loaded', config);
	return config;
}

function resolveGatewayConfigEndpoint(): string {
	const base = process.env.AICP_API_BASE_UNAUTH ?? BUILD.apiBaseUnauth ?? BUILD.apiBase ?? '';
	return base ? `${base.replace(/\/$/, '')}/internal/v1/gateway/config` : '';
}

function normalizeClientArch(arch: string): string {
	if (arch === 'x64') return 'amd64';
	return arch;
}

function parseShellCommand(
	command: string,
	defaultBinary: string,
): { binary: string; args: string[]; env: Record<string, string> } | null {
	const tokens = tokenizeShellCommand(command);
	if (tokens.length === 0) return null;

	const env: Record<string, string> = {};
	let index = 0;
	while (index < tokens.length && /^[A-Za-z_][A-Za-z0-9_]*=.*/.test(tokens[index] ?? '')) {
		const [key, ...rest] = (tokens[index] ?? '').split('=');
		env[key] = rest.join('=');
		index++;
	}

	const binaryToken = tokens[index];
	if (!binaryToken) return null;
	const binary = expandHome(binaryToken) || defaultBinary;
	const args = tokens.slice(index + 1);
	return { binary, args, env };
}

function tokenizeShellCommand(command: string): string[] {
	const tokens: string[] = [];
	let current = '';
	let quote: '"' | "'" | null = null;

	for (let index = 0; index < command.length; index++) {
		const char = command[index];
		if (char === '\\') {
			index++;
			if (index < command.length) current += command[index];
			continue;
		}
		if (quote) {
			if (char === quote) {
				quote = null;
				continue;
			}
			current += char;
			continue;
		}
		if (char === '"' || char === "'") {
			quote = char;
			continue;
		}
		if (/\s/.test(char)) {
			if (current) {
				tokens.push(current);
				current = '';
			}
			continue;
		}
		current += char;
	}

	if (current) tokens.push(current);
	return tokens;
}

function expandHome(value: string): string {
	if (value === '~') return homedir();
	if (value.startsWith('~/')) return join(homedir(), value.slice(2));
	return value;
}

function readFlagValue(args: readonly string[], flag: string): string | null {
	const equals = args.find(value => value.startsWith(`${flag}=`));
    if (equals) return equals.slice(flag.length + 1);
	const index = args.indexOf(flag);
	return index >= 0 ? args[index + 1] ?? null : null;
}

function readBackendUrlFromCommand(command: string): string | null {
	const parsed = parseShellCommand(command, '');
	return parsed ? readFlagValue(parsed.args, '--backend-url') : null;
}

function readAllowedOriginsFromCommand(command: string): string | null {
	const parsed = parseShellCommand(command, '');
	return parsed ? readFlagValue(parsed.args, '--allowed-origins') : null;
}

async function waitHealthy(baseUrl: string, retries: number): Promise<boolean> {
	for (let i = 0; i < retries; i++) {
		try {
			const res = await fetch(`${baseUrl}/api/gateway/version`, { signal: AbortSignal.timeout(7000) });
            if (res.ok) { const payload = await res.json() as { data?: { local_version?: string } }; if (payload.data?.local_version) return true; }
		} catch {
			/* not up yet */
		}
		await new Promise((r) => setTimeout(r, 400));
	}
	log.warn('health check timed out');
	return false;
}
