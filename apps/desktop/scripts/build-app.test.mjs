import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { chmodSync, copyFileSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import test from 'node:test';
import { fileURLToPath } from 'node:url';

const scriptsRoot = dirname(fileURLToPath(import.meta.url));

test('packaging uses the pinned Electron version even when installed dependencies are stale', () => {
	const fixture = mkdtempSync(join(tmpdir(), 'codriver-build-app-test-'));
	try {
		const desktopRoot = join(fixture, 'apps', 'desktop');
		const scripts = join(desktopRoot, 'scripts');
		const bin = join(desktopRoot, 'node_modules', '.bin');
		const electron = join(desktopRoot, 'node_modules', 'electron');
		for (const dir of [scripts, bin, electron]) mkdirSync(dir, { recursive: true });
		for (const name of ['build-app.mjs', 'build-env.mjs']) {
			copyFileSync(join(scriptsRoot, name), join(scripts, name));
		}
		writeFileSync(join(desktopRoot, 'package.json'), JSON.stringify({
			version: '0.1.0', devDependencies: { electron: '44.7.0' },
		}));
		writeFileSync(join(electron, 'package.json'), JSON.stringify({ version: '32.3.3' }));
		const builder = join(bin, 'electron-builder');
		// Model the builder's installed-version fallback at the external CLI boundary.
		writeFileSync(builder, `#!${process.execPath}
const { readFileSync, writeFileSync } = require('node:fs');
const argv = process.argv.slice(2);
const index = argv.indexOf('-c.electronVersion');
const installed = JSON.parse(readFileSync('node_modules/electron/package.json', 'utf-8')).version;
writeFileSync('packaged-electron-version.json', JSON.stringify({
	version: index >= 0 ? argv[index + 1] : installed,
}));
`);
		chmodSync(builder, 0o755);
		const result = spawnSync(process.execPath, [join(scripts, 'build-app.mjs')], {
			cwd: desktopRoot,
			encoding: 'utf-8',
			env: { PATH: process.env.PATH, AICP_BUILD_ENV: 'production', AICP_BUILD_SIGN: 'false' },
		});
		assert.equal(result.status, 0, result.stderr);
		const packaged = JSON.parse(readFileSync(join(desktopRoot, 'packaged-electron-version.json'), 'utf-8'));
		assert.equal(packaged.version, '44.7.0');
	} finally {
		rmSync(fixture, { recursive: true, force: true });
	}
});
