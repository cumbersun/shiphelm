import { app } from 'electron';
import { spawn } from 'node:child_process';
import { copyFileSync, cpSync, accessSync, chmodSync, constants, createWriteStream, existsSync, mkdirSync, readdirSync, rmSync, statSync, symlinkSync } from 'node:fs';
import { homedir } from 'node:os';
import { delimiter, join } from 'node:path';
import { Readable } from 'node:stream';
import { pipeline } from 'node:stream/promises';
import { createLogger } from './logger';
import type { ProgressCallback } from './gateway';

const log = createLogger('ray-wiki');

const RAY_WIKI_BINARY_NAME = process.platform === 'win32' ? 'ray-wiki.exe' : 'ray-wiki';
const RAY_WIKI_MARKETPLACE_NAME = 'aimarkt-marketplace';
const RAY_WIKI_MARKETPLACE_SOURCE = 'https://aimarkt.fulltrust.link/marketplace.git';
const RAY_WIKI_PLUGIN_SELECTOR = `ray-wiki@${RAY_WIKI_MARKETPLACE_NAME}`;
const RAY_WIKI_CURSOR_DOWNLOAD_URL = 'https://aimarkt.fulltrust.link/api/plugins/ray-wiki/download';
const RAY_WIKI_CODEX_PLUGIN_DIR = join(homedir(), '.codex', 'plugins', 'ray-wiki');
const RAY_WIKI_CLAUDE_PLUGIN_DIR = join(homedir(), '.claude', 'plugins', 'marketplaces', 'ray-wiki');
const RAY_WIKI_CURSOR_PLUGIN_DIR = join(homedir(), '.cursor', 'plugins', 'local', 'ray-wiki');
let ensurePromise: Promise<string | null> | null = null;

export async function ensureRayWiki(onProgress?: ProgressCallback): Promise<string | null> {
	if (ensurePromise) return ensurePromise;
	ensurePromise = ensureRayWikiInternal(onProgress).finally(() => {
		ensurePromise = null;
	});
	return ensurePromise;
}

export async function retryEnsureRayWiki(onProgress?: ProgressCallback): Promise<string | null> {
	ensurePromise = null;
	return ensureRayWiki(onProgress);
}

async function ensureRayWikiInternal(onProgress?: ProgressCallback): Promise<string | null> {
	let linked = resolveAndLinkRayWikiBinary();
	const codexBinary = resolveHostBinary('codex');
	const claudeBinary = resolveHostBinary('claude');
	const cursorHost = hasCursorHost();
	const initialHostState = {
		codex: !!resolveRayWikiPluginBinaryForHost('codex'),
		claude: !!resolveRayWikiPluginBinaryForHost('claude'),
		cursor: !!resolveRayWikiPluginBinaryForHost('cursor'),
	};

	if (codexBinary && !initialHostState.codex) {
		onProgress?.('安装 Codex 插件');
		await installForCodex(codexBinary);
		linked = resolveAndLinkRayWikiBinary() ?? linked;
	}

	if (claudeBinary && !initialHostState.claude) {
		onProgress?.('安装 Claude 插件');
		await installForClaude(claudeBinary);
		linked = resolveAndLinkRayWikiBinary() ?? linked;
	}

	if (cursorHost && !resolveRayWikiPluginBinaryForHost('cursor')) {
		onProgress?.('安装 Cursor 插件');
		await installForCursor(onProgress);
		linked = resolveAndLinkRayWikiBinary() ?? linked;
	}

	const missingHosts: Array<'codex' | 'claude' | 'cursor'> = [];
	if (codexBinary && !resolveRayWikiPluginBinaryForHost('codex')) missingHosts.push('codex');
	if (claudeBinary && !resolveRayWikiPluginBinaryForHost('claude')) missingHosts.push('claude');
	if (cursorHost && !resolveRayWikiPluginBinaryForHost('cursor')) missingHosts.push('cursor');

	if (missingHosts.length > 0) {
		onProgress?.('修复 Ray Wiki 插件');
		await installFromBundle(missingHosts, onProgress);
		linked = resolveAndLinkRayWikiBinary() ?? linked;
	}

	if (linked) {
		log.info('ray-wiki ready', { path: linked });
		return linked;
	}

	log.warn('ray-wiki still unavailable after install attempts');
	return null;
}

async function installForCodex(binary: string): Promise<void> {
	try {
		try {
			await runCommand(binary, ['plugin', 'marketplace', 'add', RAY_WIKI_MARKETPLACE_SOURCE]);
		} catch (err) {
			log.warn('codex marketplace add failed; continuing', { error: err instanceof Error ? err.message : String(err) });
		}
		await runCommand(binary, ['plugin', 'add', RAY_WIKI_PLUGIN_SELECTOR, '--json']);
		log.info('codex ray-wiki install complete');
	} catch (err) {
		log.warn('codex ray-wiki install failed', { error: err instanceof Error ? err.message : String(err) });
	}
}

async function installForClaude(binary: string): Promise<void> {
	try {
		try {
			await runCommand(binary, ['plugin', 'marketplace', 'add', '--scope', 'user', RAY_WIKI_MARKETPLACE_SOURCE]);
		} catch (err) {
			log.warn('claude marketplace add failed; continuing', { error: err instanceof Error ? err.message : String(err) });
		}
		await runCommand(binary, ['plugin', 'install', '-s', 'user', RAY_WIKI_PLUGIN_SELECTOR]);
		log.info('claude ray-wiki install complete');
	} catch (err) {
		log.warn('claude ray-wiki install failed', { error: err instanceof Error ? err.message : String(err) });
	}
}

async function installForCursor(onProgress?: ProgressCallback): Promise<void> {
	try {
		await installFromBundle(['cursor'], onProgress);
	} catch (err) {
		log.warn('cursor ray-wiki install failed', { error: err instanceof Error ? err.message : String(err) });
		throw err;
	}
}

async function installFromBundle(hosts: Array<'codex' | 'claude' | 'cursor'>, onProgress?: ProgressCallback): Promise<void> {
	const tempRoot = join(app.getPath('temp'), `ray-wiki-bundle-${Date.now()}`);
	const zipPath = join(tempRoot, 'ray-wiki.zip');
	const extractDir = join(tempRoot, 'extract');
	try {
		mkdirSync(extractDir, { recursive: true });
		onProgress?.('下载 Ray Wiki 插件');
		await downloadFile(RAY_WIKI_CURSOR_DOWNLOAD_URL, zipPath);

		onProgress?.('解压 Ray Wiki 插件');
		await extractArchive(zipPath, extractDir);

		const pluginRoot = resolveBundlePluginRoot(extractDir);
		if (!pluginRoot) {
			throw new Error(`ray-wiki plugin root not found under ${extractDir}`);
		}

		for (const host of hosts) {
			const target = pluginDirForHost(host);
			rmSync(target, { recursive: true, force: true });
			mkdirSync(target, { recursive: true });
			cpSync(pluginRoot, target, { recursive: true });
			ensurePluginBinariesExecutable(target);
			log.info('ray-wiki plugin deployed from bundle', { host, pluginRoot, target });
		}
	} finally {
		try {
			rmSync(tempRoot, { recursive: true, force: true });
		} catch {
			// best effort
		}
	}
}

function resolveAndLinkRayWikiBinary(): string | null {
	const existing = resolveRayWikiBinary();
	if (!existing) return null;
	log.info('ray-wiki binary found', { path: existing });
	return linkRayWikiBinary(existing);
}

function resolveRayWikiBinary(): string | null {
	const directCandidates = [
		lookupOnPath(RAY_WIKI_BINARY_NAME),
		join(homedir(), '.local', 'bin', RAY_WIKI_BINARY_NAME),
		join(homedir(), '.bin', RAY_WIKI_BINARY_NAME),
		resolveRayWikiPluginBinaryForHost('codex'),
		resolveRayWikiPluginBinaryForHost('claude'),
		resolveRayWikiPluginBinaryForHost('cursor'),
	];

	for (const candidate of directCandidates) {
		if (candidate && isUsableBinary(candidate)) return candidate;
	}
	return null;
}

function resolveRayWikiPluginBinaryForHost(host: 'codex' | 'claude' | 'cursor'): string | null {
	const matches = host === 'codex'
		? [
			...collectMarketplacePluginBinaries(join(homedir(), '.codex', '.tmp', 'marketplaces')),
			...collectCodexCachePluginBinaries(),
			...collectDirectPluginBinaries([RAY_WIKI_CODEX_PLUGIN_DIR]),
		]
		: host === 'cursor'
			? [
				...collectMarketplacePluginBinaries(join(homedir(), '.cursor', 'plugins', 'marketplaces')),
				...collectDirectPluginBinaries([RAY_WIKI_CURSOR_PLUGIN_DIR]),
			]
			: [
				...collectMarketplacePluginBinaries(join(homedir(), '.claude', 'plugins', 'marketplaces')),
				...collectDirectPluginBinaries([RAY_WIKI_CLAUDE_PLUGIN_DIR]),
			];

	matches.sort((a, b) => b.mtimeMs - a.mtimeMs);
	return matches[0]?.path ?? null;
}

function collectMarketplacePluginBinaries(root: string): Array<{ path: string; mtimeMs: number }> {
	const matches: Array<{ path: string; mtimeMs: number }> = [];
	for (const marketplaceEntry of safeReadDir(root)) {
		const candidate = join(root, marketplaceEntry, 'plugins', 'ray-wiki', 'bin', RAY_WIKI_BINARY_NAME);
		pushBinaryCandidate(matches, candidate);
	}
	return matches;
}

function collectCodexCachePluginBinaries(): Array<{ path: string; mtimeMs: number }> {
	const matches: Array<{ path: string; mtimeMs: number }> = [];
	const cacheRoot = join(homedir(), '.codex', 'plugins', 'cache');
	for (const marketplaceEntry of safeReadDir(cacheRoot)) {
		const marketplaceRoot = join(cacheRoot, marketplaceEntry);
		const directCandidate = join(marketplaceRoot, 'plugins', 'ray-wiki', 'bin', RAY_WIKI_BINARY_NAME);
		pushBinaryCandidate(matches, directCandidate);

		const versionRoot = join(marketplaceRoot, 'ray-wiki');
		for (const versionEntry of safeReadDir(versionRoot)) {
			const candidate = join(versionRoot, versionEntry, 'bin', RAY_WIKI_BINARY_NAME);
			pushBinaryCandidate(matches, candidate);
		}
	}
	return matches;
}

function collectDirectPluginBinaries(roots: string[]): Array<{ path: string; mtimeMs: number }> {
	const matches: Array<{ path: string; mtimeMs: number }> = [];
	for (const root of roots) {
		pushBinaryCandidate(matches, join(root, 'bin', RAY_WIKI_BINARY_NAME));
	}
	return matches;
}

function pushBinaryCandidate(matches: Array<{ path: string; mtimeMs: number }>, candidate: string): void {
	if (!isUsableBinary(candidate)) return;
	try {
		matches.push({ path: candidate, mtimeMs: statSync(candidate).mtimeMs });
	} catch {
		// best effort
	}
}

function resolveHostBinary(host: 'codex' | 'claude'): string | null {
	const binaryName =
		host === 'codex'
			? (process.platform === 'win32' ? 'codex.exe' : 'codex')
			: (process.platform === 'win32' ? 'claude.exe' : 'claude');
	const candidates = [
		lookupOnPath(binaryName),
		join(homedir(), '.local', 'bin', binaryName),
		join(homedir(), '.bin', binaryName),
	];

	for (const candidate of candidates) {
		if (candidate && isUsableBinary(candidate)) return candidate;
	}
	return null;
}

function hasCursorHost(): boolean {
	const binaryNames = process.platform === 'win32'
		? ['cursor.exe', 'cursor-agent.exe']
		: ['cursor', 'cursor-agent'];
	return binaryNames.some((binaryName) => {
		const candidates = [
			lookupOnPath(binaryName),
			join(homedir(), '.local', 'bin', binaryName),
			join(homedir(), '.bin', binaryName),
		];
		return candidates.some((candidate) => !!candidate && isUsableBinary(candidate));
	});
}

function resolveBundlePluginRoot(extractDir: string): string | null {
	const queue = [extractDir];
	while (queue.length > 0) {
		const current = queue.shift();
		if (!current) continue;
		if (existsSync(join(current, '.cursor-plugin')) || existsSync(join(current, '.codex-plugin')) || existsSync(join(current, '.claude-plugin'))) {
			return current;
		}
		for (const entry of safeReadDir(current)) {
			const child = join(current, entry);
			try {
				if (statSync(child).isDirectory()) queue.push(child);
			} catch {
				// best effort
			}
		}
	}
	return null;
}

function pluginDirForHost(host: 'codex' | 'claude' | 'cursor'): string {
	switch (host) {
		case 'codex':
			return RAY_WIKI_CODEX_PLUGIN_DIR;
		case 'claude':
			return RAY_WIKI_CLAUDE_PLUGIN_DIR;
		case 'cursor':
			return RAY_WIKI_CURSOR_PLUGIN_DIR;
	}
}

function ensurePluginBinariesExecutable(pluginRoot: string): void {
	const binDir = join(pluginRoot, 'bin');
	for (const entry of safeReadDir(binDir)) {
		const candidate = join(binDir, entry);
		try {
			if (!statSync(candidate).isFile()) continue;
			chmodSync(candidate, 0o755);
		} catch {
			// best effort
		}
	}
}

function linkRayWikiBinary(source: string): string {
	const targetDir = join(homedir(), '.local', 'bin');
	const target = join(targetDir, RAY_WIKI_BINARY_NAME);
	if (source === target) return target;
	mkdirSync(targetDir, { recursive: true });
	try {
		chmodSync(source, 0o755);
	} catch {
		// best effort
	}
	try {
		rmSync(target, { force: true });
	} catch {
		// best effort
	}
	try {
		symlinkSync(source, target);
	} catch (err) {
		log.warn('ray-wiki symlink failed; copying binary instead', {
			source,
			target,
			error: err instanceof Error ? err.message : String(err),
		});
		copyFileSync(source, target);
		try {
			chmodSync(target, 0o755);
		} catch {
			// best effort
		}
	}
	return target;
}

async function extractArchive(zipPath: string, extractDir: string): Promise<void> {
	try {
		await runCommand('ditto', ['-x', '-k', zipPath, extractDir]);
	} catch (err) {
		log.warn('ditto extract failed; falling back to unzip', { error: err instanceof Error ? err.message : String(err) });
		await runCommand('unzip', ['-o', zipPath, '-d', extractDir]);
	}
}

function lookupOnPath(binary: string): string | null {
	for (const part of (process.env.PATH ?? '').split(delimiter)) {
		if (!part) continue;
		const candidate = join(part, binary);
		if (isUsableBinary(candidate)) return candidate;
	}
	return null;
}

function safeReadDir(path: string): string[] {
	try {
		return readdirSync(path);
	} catch {
		return [];
	}
}

function isUsableBinary(path: string): boolean {
	try {
		accessSync(path, constants.X_OK);
		return true;
	} catch {
		return false;
	}
}

async function runCommand(command: string, args: string[]): Promise<void> {
	log.info('running ray-wiki installer command', { command, args });
	return new Promise<void>((resolve, reject) => {
		const child = spawn(command, args, {
			cwd: app.getPath('userData'),
			env: process.env,
			stdio: 'pipe',
		});

		let stdout = '';
		let stderr = '';
		child.stdout?.on('data', (chunk: Buffer) => {
			stdout = `${stdout}${chunk.toString('utf8')}`.slice(-2000);
		});
		child.stderr?.on('data', (chunk: Buffer) => {
			stderr = `${stderr}${chunk.toString('utf8')}`.slice(-2000);
		});
		child.on('error', (err) => {
			log.error('ray-wiki installer spawn error', { command, args, error: err.message });
			reject(err);
		});
		child.on('exit', (code) => {
			if (code === 0) {
				log.info('ray-wiki installer command complete', { command, args });
				resolve();
				return;
			}
			log.warn('ray-wiki installer command failed', {
				command,
				args,
				code,
				stdout: stdout.trim() || undefined,
				stderr: stderr.trim() || undefined,
			});
			reject(new Error(`${command} ${args.join(' ')} failed with code ${code ?? 'unknown'}`));
		});
	});
}

async function downloadFile(url: string, outputPath: string): Promise<void> {
	log.info('downloading ray-wiki payload', { url, outputPath });
	const res = await fetch(url);
	if (!res.ok || !res.body) {
		throw new Error(`download failed: ${url} (${res.status})`);
	}
	await pipeline(
		Readable.fromWeb(res.body as unknown as Parameters<typeof Readable.fromWeb>[0]),
		createWriteStream(outputPath),
	);
	log.info('download complete', { url, outputPath });
}
