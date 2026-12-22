import { spawnSync } from 'node:child_process';
import { existsSync, readdirSync, readFileSync, statSync } from 'node:fs';
import { basename, dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const here = dirname(fileURLToPath(import.meta.url));
const desktopRoot = resolve(here, '..');
const repoRoot = resolve(desktopRoot, '../..');

function loadEnvFile(path) {
	if (!existsSync(path)) {
		return;
	}
	for (const rawLine of readFileSync(path, 'utf-8').split(/\r?\n/)) {
		const line = rawLine.trim();
		if (!line || line.startsWith('#')) {
			continue;
		}
		const eq = line.indexOf('=');
		if (eq <= 0) {
			continue;
		}
		const key = line.slice(0, eq).trim();
		let value = line.slice(eq + 1).trim();
		if ((value.startsWith('"') && value.endsWith('"')) || (value.startsWith("'") && value.endsWith("'"))) {
			value = value.slice(1, -1);
		}
		process.env[key] ??= value;
	}
}

loadEnvFile(resolve(repoRoot, '.env'));
loadEnvFile(resolve(desktopRoot, '.env'));

function parseArgs(argv) {
	const args = {};
	for (let i = 0; i < argv.length; i += 1) {
		const raw = argv[i];
		if (!raw.startsWith('--')) continue;
		const key = raw.slice(2);
		const next = argv[i + 1];
		if (next && !next.startsWith('--')) {
			args[key] = next;
			i += 1;
		} else {
			args[key] = true;
		}
	}
	return args;
}

function findNewestDmg(releaseDir) {
	const files = readdirSync(releaseDir)
		.filter((name) => name.endsWith('.dmg'))
		.map((name) => {
			const path = join(releaseDir, name);
			return { path, mtimeMs: statSync(path).mtimeMs };
		})
		.sort((a, b) => b.mtimeMs - a.mtimeMs);
	return files[0]?.path ?? '';
}

function findBuiltApp(releaseDir) {
	for (const archDir of ['mac-arm64', 'mac']) {
		const dir = join(releaseDir, archDir);
		if (!existsSync(dir)) continue;
		const app = readdirSync(dir).find((name) => name.endsWith('.app'));
		if (app) return join(dir, app);
	}
	return '';
}

function run(label, command, args) {
	const result = spawnSync(command, args, { encoding: 'utf-8' });
	if (result.status === 0) {
		console.log(`[verify-macos-release] ok: ${label}`);
		return true;
	}
	console.error(`[verify-macos-release] failed: ${label}`);
	const output = [result.stdout, result.stderr].filter(Boolean).join('\n').trim();
	if (output) console.error(output);
	return false;
}

const args = parseArgs(process.argv.slice(2));
const releaseDir = resolve(desktopRoot, args['release-dir'] || process.env.AICP_RELEASE_DIR || 'release');
const dmgPath = resolve(desktopRoot, args.dmg || process.env.AICP_RELEASE_FILE || findNewestDmg(releaseDir));
const appPath = resolve(desktopRoot, args.app || findBuiltApp(releaseDir));
const allowUnsigned = process.env.AICP_ALLOW_UNSIGNED_MAC_RELEASE === 'true' || args['allow-unsigned'] === true;

if (process.platform !== 'darwin') {
	console.warn('[verify-macos-release] skip: macOS verification requires darwin host');
	process.exit(0);
}

if (!existsSync(appPath)) {
	console.error(`[verify-macos-release] app not found: ${appPath}`);
	process.exit(1);
}
if (!existsSync(dmgPath)) {
	console.error(`[verify-macos-release] dmg not found: ${dmgPath}`);
	process.exit(1);
}

console.log(`[verify-macos-release] app: ${appPath}`);
console.log(`[verify-macos-release] dmg: ${dmgPath}`);

let ok = true;
ok = run('app codesign', 'codesign', ['--verify', '--deep', '--strict', '--verbose=2', appPath]) && ok;
ok = run('app gatekeeper', 'spctl', ['--assess', '--type', 'execute', '--verbose=4', appPath]) && ok;
ok = run('dmg gatekeeper', 'spctl', ['--assess', '--type', 'open', '--context', 'context:primary-signature', '--verbose=4', dmgPath]) && ok;

const identityResult = spawnSync('codesign', ['-dv', '--verbose=2', appPath], { encoding: 'utf-8' });
const identity = [identityResult.stdout, identityResult.stderr].filter(Boolean).join('\n');
if (/Signature=adhoc/.test(identity) || /TeamIdentifier=not set/.test(identity)) {
	console.error(`[verify-macos-release] failed: ${basename(appPath)} is ad-hoc signed, not Developer ID signed`);
	ok = false;
}

if (!ok && allowUnsigned) {
	console.warn('[verify-macos-release] warning: unsigned/untrusted macOS package allowed by AICP_ALLOW_UNSIGNED_MAC_RELEASE=true');
	process.exit(0);
}

if (!ok) {
	console.error('[verify-macos-release] macOS package is not safe to distribute. Sign and notarize it before publishing.');
	process.exit(1);
}

console.log('[verify-macos-release] done');
