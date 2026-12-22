import { execFileSync, spawnSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { copyFileSync, existsSync, mkdirSync, readdirSync, readFileSync, statSync, writeFileSync } from 'node:fs';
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
		if (!raw.startsWith('--')) {
			continue;
		}
		const body = raw.slice(2);
		if (body.startsWith('no-')) {
			args[body.slice(3)] = false;
			continue;
		}
		const eq = body.indexOf('=');
		if (eq >= 0) {
			args[body.slice(0, eq)] = body.slice(eq + 1);
			continue;
		}
		const next = argv[i + 1];
		if (next && !next.startsWith('--')) {
			args[body] = next;
			i += 1;
		} else {
			args[body] = true;
		}
	}
	return args;
}

function required(name, value) {
	if (!value) {
		console.error(`[publish-gitlab] missing ${name}`);
		process.exit(1);
	}
	return value;
}

function normalizeProject(project) {
	if (/^\d+$/.test(project) || project.includes('%2F')) {
		return project;
	}
	return encodeURIComponent(project);
}

function findNewestDmg(releaseDir) {
	const files = readdirSync(releaseDir)
		.filter((name) => name.endsWith('.dmg'))
		.map((name) => {
			const path = join(releaseDir, name);
			return { name, path, mtimeMs: statSync(path).mtimeMs };
		})
		.sort((a, b) => b.mtimeMs - a.mtimeMs);

	if (files.length === 0) {
		console.error(`[publish-gitlab] no .dmg file found in ${releaseDir}`);
		process.exit(1);
	}
	if (files.length > 1) {
		console.warn(`[publish-gitlab] found multiple DMG files; using newest: ${files[0].name}`);
	}
	return files[0].path;
}

function sha256(filePath) {
	const hash = createHash('sha256');
	hash.update(readFileSync(filePath));
	return hash.digest('hex');
}

function redactCurlArgs(args) {
	return args.map((arg, index) => {
		if (index > 0 && args[index - 1] === '--header' && String(arg).startsWith('PRIVATE-TOKEN:')) {
			return 'PRIVATE-TOKEN: ***';
		}
		return arg;
	});
}

function curl(args, options = {}) {
	const result = spawnSync('curl', args, {
		encoding: options.encoding,
		stdio: options.stdio,
	});
	if (result.status === 0) {
		return result.stdout ?? '';
	}
	const redacted = ['curl', ...redactCurlArgs(args)].join(' ');
	const stderr = typeof result.stderr === 'string' ? result.stderr.trim() : '';
	const stdout = typeof result.stdout === 'string' ? result.stdout.trim() : '';
	const detail = [stderr, stdout].filter(Boolean).join('\n');
	throw new Error(`${redacted} failed with exit code ${result.status}${detail ? `\n${detail}` : ''}`);
}

function upload({ token, dryRun, filePath, url }) {
	console.log(`[publish-gitlab] upload ${basename(filePath)}`);
	console.log(`[publish-gitlab]   -> ${url}`);
	if (dryRun) {
		return;
	}
	curl(['--fail-with-body', '--header', `PRIVATE-TOKEN: ${token}`, '--upload-file', filePath, url], { stdio: 'inherit' });
}

function gitlabJsonRequest({ token, method = 'GET', url }) {
	const output = curl(
		['--silent', '--show-error', '--fail-with-body', '--request', method, '--header', `PRIVATE-TOKEN: ${token}`, url],
		{ encoding: 'utf-8' },
	);
	if (!output.trim()) {
		return null;
	}
	return JSON.parse(output);
}

function gitlabJsonRequestIfExists({ token, dryRun, url }) {
	if (dryRun) {
		return null;
	}
	try {
		return gitlabJsonRequest({ token, url });
	} catch {
		return null;
	}
}

function deleteGitlabPackageFile({ token, dryRun, url, name }) {
	console.log(`[publish-gitlab] delete stale latest file ${name}`);
	console.log(`[publish-gitlab]   -> ${url}`);
	if (dryRun) {
		return;
	}
	curl(['--silent', '--show-error', '--fail-with-body', '--request', 'DELETE', '--header', `PRIVATE-TOKEN: ${token}`, url], {
		stdio: 'inherit',
	});
}

function deleteGitlabPackage({ token, dryRun, url, packageVersion, packageId }) {
	console.log(`[publish-gitlab] delete existing package ${packageVersion}#${packageId}`);
	console.log(`[publish-gitlab]   -> ${url}`);
	if (dryRun) {
		return;
	}
	curl(['--silent', '--show-error', '--fail-with-body', '--request', 'DELETE', '--header', `PRIVATE-TOKEN: ${token}`, url], {
		stdio: 'inherit',
	});
}

function listGitlabPackages({ token, dryRun, host, project, packageName, packageVersion }) {
	const packageQueryUrl = (page) =>
		`${host}/api/v4/projects/${project}/packages?` +
		`package_type=generic&package_name=${encodeURIComponent(packageName)}&per_page=100&page=${page}`;
	if (dryRun) {
		console.log(`[publish-gitlab]   query packages -> ${packageQueryUrl(1)}`);
		console.log(`[publish-gitlab]   filter package version -> ${packageVersion}`);
		return [{ id: `<existing package id for ${packageVersion}>` }];
	}

	const allPackages = [];
	for (let page = 1; ; page += 1) {
		const packages = gitlabJsonRequest({ token, url: packageQueryUrl(page) });
		if (!Array.isArray(packages) || packages.length === 0) {
			break;
		}
		allPackages.push(...packages);
		if (packages.length < 100) {
			break;
		}
	}
	return allPackages.filter((pkg) => pkg?.name === packageName && pkg?.version === packageVersion);
}

function listGitlabPackageFiles({ token, dryRun, host, project, packageId, packageVersion }) {
	if (dryRun) {
		return [];
	}
	const allFiles = [];
	for (let page = 1; ; page += 1) {
		const filesUrl = `${host}/api/v4/projects/${project}/packages/${packageId}/package_files?per_page=100&page=${page}`;
		const files = gitlabJsonRequest({ token, url: filesUrl });
		if (!Array.isArray(files) || files.length === 0) {
			break;
		}
		allFiles.push(...files);
		if (files.length < 100) {
			break;
		}
	}
	return allFiles.map((file) => ({
		name: file.file_name,
		url: `${host}/api/v4/projects/${project}/packages/${packageId}/package_files/${file.id}`,
		packageVersion,
		packageId,
	}));
}

function findExistingPackageFiles({ token, dryRun, host, project, packageName, packageVersion, fileNames }) {
	const names = Array.from(new Set(fileNames.filter(Boolean)));
	if (names.length === 0) {
		return [];
	}
	console.log(`[publish-gitlab] snapshot existing ${packageVersion} files: ${names.join(', ')}`);
	if (dryRun) {
		listGitlabPackages({ token, dryRun, host, project, packageName, packageVersion });
		return names.map((name) => ({ name, url: `<existing package_file id for ${name}>` }));
	}

	const packages = listGitlabPackages({ token, dryRun, host, project, packageName, packageVersion });
	if (packages.length === 0) {
		console.log(`[publish-gitlab]   no existing ${packageVersion} package found`);
		return [];
	}

	const staleFiles = [];
	for (const pkg of packages) {
		const files = listGitlabPackageFiles({ token, dryRun, host, project, packageId: pkg.id, packageVersion });
		for (const file of files) {
			if (!names.includes(file.name)) {
				continue;
			}
			staleFiles.push(file);
		}
	}
	return staleFiles;
}

function cleanExistingVersionPackage({ token, dryRun, host, project, packageName, version, fileNames }) {
	console.log(`[publish-gitlab] clean existing version package before upload: ${version}`);
	const existingFiles = findExistingPackageFiles({
		token,
		dryRun,
		host,
		project,
		packageName,
		packageVersion: version,
		fileNames,
	});
	const existingFileNames = new Set(existingFiles.map((file) => file.name));
	if (dryRun) {
		return new Set();
	}
	if (existingFiles.length === 0) {
		return existingFileNames;
	}

	const packages = listGitlabPackages({ token, dryRun, host, project, packageName, packageVersion: version });
	let failed = 0;
	for (const pkg of packages) {
		try {
			deleteGitlabPackage({
				token,
				dryRun,
				url: `${host}/api/v4/projects/${project}/packages/${pkg.id}`,
				packageVersion: version,
				packageId: pkg.id,
			});
		} catch (err) {
			failed += 1;
			console.warn(`[publish-gitlab] warning: failed to delete existing version package ${version}#${pkg.id}`);
			console.warn(`[publish-gitlab]   ${err instanceof Error ? err.message : String(err)}`);
		}
	}
	if (failed > 0) {
		console.warn(
			`[publish-gitlab] warning: ${failed} existing ${version} package(s) could not be deleted. ` +
				'Existing same-name version files will be skipped to avoid duplicates; missing files will still be uploaded.',
		);
		return existingFileNames;
	}
	return new Set();
}

function uploadVersionFile({ token, dryRun, filePath, url, existingFileNames }) {
	const name = basename(filePath);
	if (existingFileNames?.has(name)) {
		console.warn(`[publish-gitlab] skip existing version file ${name}`);
		return;
	}
	upload({ token, dryRun, filePath, url });
}

function latestAlreadyCurrent({ token, dryRun, latestJsonUrl, metadata }) {
	const current = gitlabJsonRequestIfExists({ token, dryRun, url: latestJsonUrl });
	if (!current || typeof current !== 'object') {
		return false;
	}
	return current.version === metadata.version &&
		current.env === metadata.env &&
		current.platform === metadata.platform &&
		current.fileName === metadata.fileName &&
		current.sha256 === metadata.sha256 &&
		Boolean(current.force) === Boolean(metadata.force) &&
		String(current.releaseNotes ?? '') === String(metadata.releaseNotes ?? '');
}

function deleteStaleLatestPackageFiles({ token, dryRun, staleFiles }) {
	if (staleFiles.length === 0) {
		return;
	}
	console.log('[publish-gitlab] latest upload succeeded; deleting stale same-name latest files');
	let failed = 0;
	for (const file of staleFiles) {
		try {
			deleteGitlabPackageFile({ token, dryRun, url: file.url, name: file.name });
		} catch (err) {
			failed += 1;
			console.warn(`[publish-gitlab] warning: failed to delete stale latest file ${file.name}`);
			console.warn(`[publish-gitlab]   ${err instanceof Error ? err.message : String(err)}`);
		}
	}
	if (failed > 0) {
		console.warn(
			`[publish-gitlab] warning: latest upload is complete, but ${failed} stale same-name file(s) could not be deleted. ` +
				'Use a GitLab token with package delete permission, delete them manually, or publish with --no-clean-latest.',
		);
	}
}

function readGitCommit() {
	try {
		return execFileSync('git', ['rev-parse', '--short', 'HEAD'], { cwd: desktopRoot, encoding: 'utf-8' }).trim();
	} catch {
		return '';
	}
}

function readDesktopPackageVersion() {
	const packageJsonPath = resolve(desktopRoot, 'package.json');
	try {
		const pkg = JSON.parse(readFileSync(packageJsonPath, 'utf-8'));
		return pkg.version;
	} catch (err) {
		console.error(`[publish-gitlab] failed to read package version from ${packageJsonPath}`);
		console.error(err instanceof Error ? err.message : String(err));
		process.exit(1);
	}
}

function normalizeReleaseVersion(version) {
	const raw = String(version ?? '').trim();
	if (!raw) return '';
	return raw.startsWith('v') ? raw : `v${raw}`;
}

function normalizeReleaseEnv(value) {
	const raw = String(value ?? '').trim();
	if (raw === 'production' || raw === 'prod') {
		return 'production';
	}
	if (raw === 'local') {
		return 'local';
	}
	return 'test';
}

function defaultPackageNameForEnv(env) {
	if (env === 'production') {
		return 'codriver-desktop';
	}
	if (env === 'local') {
		return 'codriver-desktop-local';
	}
	return 'codriver-desktop-test';
}

function defaultProductNameForEnv(env) {
	if (env === 'production') {
		return 'Codriver';
	}
	if (env === 'local') {
		return 'Codriver-Local';
	}
	return 'Codriver-Test';
}

function readReleaseNotes() {
	const notesFile = args['release-notes-file'] || process.env.AICP_RELEASE_NOTES_FILE;
	if (notesFile) {
		const resolved = resolve(desktopRoot, notesFile);
		if (!existsSync(resolved)) {
			console.error(`[publish-gitlab] release notes file does not exist: ${resolved}`);
			process.exit(1);
		}
		return readFileSync(resolved, 'utf-8').trim();
	}
	return args['release-notes'] || process.env.AICP_RELEASE_NOTES || '';
}

const args = parseArgs(process.argv.slice(2));

if (args.help) {
	console.log(`
Usage:
  pnpm publish:gitlab -- --token <token>

Options:
  --version <version>          Package version, for example v0.0.1. Defaults to apps/desktop/package.json.
  --env <env>                  Release env: test, production, or local. Defaults to AICP_RELEASE_ENV/AICP_BUILD_ENV/test.
  --token <token>              GitLab token. Can also use PRIVATE_TOKEN/GITLAB_TOKEN env.
  --file <path>                Source DMG. Defaults to newest .dmg in release/.
  --host <url>                 Default: https://git.fulltrust.link
  --project <id-or-path>       Default: 770
  --package <name>             Override package name. Defaults to codriver-desktop-test for test, codriver-desktop for production.
  --platform <name>            Default: darwin-arm64
  --commit <sha>               Commit written into latest json. Defaults to git rev-parse.
  --release-notes <text>       Markdown release notes written into latest json.
  --release-notes-file <path>  Markdown release notes file, relative to apps/desktop.
  --file-name <name>           Versioned DMG name. Default: <product>-<version>-<platform>.dmg
  --version-json-name <name>   Version metadata json name. Default: <version>-<platform>.json
  --latest-file-name <name>    Latest alias DMG name. Default: <product>-mac-arm64.dmg
  --latest-json-name <name>    Latest metadata json name. Default: latest-<platform>.json
  --no-latest-binary           Do not upload latest alias DMG.
  --no-clean-version           Do not delete an existing same-version package before upload.
  --no-clean-latest            Do not delete stale same-name files after latest upload succeeds.
  --force                      Mark update as forced in latest json.
  --dry-run                    Print actions without uploading.
`);
	process.exit(0);
}

const version = normalizeReleaseVersion(args.version || process.env.AICP_RELEASE_VERSION || readDesktopPackageVersion());
required('release version from --version, AICP_RELEASE_VERSION, or apps/desktop/package.json', version);
const releaseEnv = normalizeReleaseEnv(args.env || process.env.AICP_RELEASE_ENV || process.env.AICP_BUILD_ENV || 'test');
const productName = defaultProductNameForEnv(releaseEnv);
const token = args.token || process.env.PRIVATE_TOKEN || process.env.GITLAB_TOKEN || process.env.GITLAB_PRIVATE_TOKEN;
const dryRun = Boolean(args['dry-run']);
if (!dryRun) {
	required('--token or PRIVATE_TOKEN/GITLAB_TOKEN env', token);
}

const host = (args.host || process.env.GITLAB_HOST || 'https://git.fulltrust.link').replace(/\/$/, '');
const project = normalizeProject(args.project || process.env.GITLAB_PROJECT_ID || '770');
const packageName = args.package || process.env.GITLAB_PACKAGE_NAME || defaultPackageNameForEnv(releaseEnv);
const platform = args.platform || process.env.AICP_RELEASE_PLATFORM || 'darwin-arm64';
const releaseNotes = readReleaseNotes();
const force = Boolean(args.force || process.env.AICP_RELEASE_FORCE === 'true');
const uploadLatestBinary = args['latest-binary'] !== false;
const cleanVersion = args['clean-version'] !== false;
const cleanLatest = args['clean-latest'] !== false;
const commit = args.commit || process.env.CI_COMMIT_SHORT_SHA || process.env.AICP_RELEASE_COMMIT || readGitCommit();

const releaseDir = resolve(desktopRoot, args['release-dir'] || process.env.AICP_RELEASE_DIR || 'release');
const sourceDmg = resolve(desktopRoot, args.file || process.env.AICP_RELEASE_FILE || findNewestDmg(releaseDir));
if (!existsSync(sourceDmg)) {
	console.error(`[publish-gitlab] source DMG does not exist: ${sourceDmg}`);
	process.exit(1);
}
if (platform.startsWith('darwin') && process.env.AICP_SKIP_MAC_RELEASE_VERIFY !== 'true') {
	execFileSync('node', ['scripts/verify-macos-release.mjs', '--release-dir', releaseDir, '--dmg', sourceDmg], {
		cwd: desktopRoot,
		stdio: 'inherit',
		env: { ...process.env },
	});
}

const fileName = args['file-name'] || `${productName}-${version}-${platform}.dmg`;
const versionJsonName = args['version-json-name'] || process.env.AICP_RELEASE_VERSION_JSON_NAME || `${version}-${platform}.json`;
const latestFileName = args['latest-file-name'] || `${productName}-mac-arm64.dmg`;
const latestJsonName = args['latest-json-name'] || `latest-${platform}.json`;
const publishDir = join(releaseDir, 'publish', version);
mkdirSync(publishDir, { recursive: true });

const versionedDmg = join(publishDir, fileName);
copyFileSync(sourceDmg, versionedDmg);

const digest = sha256(versionedDmg);
const versionedSha = `${versionedDmg}.sha256`;
writeFileSync(versionedSha, `${digest}  ${fileName}\n`, 'utf-8');

const apiBase = `${host}/api/v4/projects/${project}/packages/generic/${packageName}`;
const versionFileUrl = `${apiBase}/${encodeURIComponent(version)}/${encodeURIComponent(fileName)}`;
const versionShaUrl = `${apiBase}/${encodeURIComponent(version)}/${encodeURIComponent(`${fileName}.sha256`)}`;
const versionJsonUrl = `${apiBase}/${encodeURIComponent(version)}/${encodeURIComponent(versionJsonName)}`;
const latestJsonUrl = `${apiBase}/latest/${encodeURIComponent(latestJsonName)}`;
const latestFileUrl = `${apiBase}/latest/${encodeURIComponent(latestFileName)}`;
const latestShaUrl = `${apiBase}/latest/${encodeURIComponent(`${latestFileName}.sha256`)}`;
const versionFileNames = [fileName, `${fileName}.sha256`, versionJsonName];

const metadata = {
	version,
	env: releaseEnv,
	platform,
	fileName,
	url: versionFileUrl,
	sha256: digest,
	commit,
	force,
	releaseNotes,
	releaseNotesFormat: 'markdown',
	releasedAt: new Date().toISOString(),
};

const versionJsonPath = join(publishDir, versionJsonName);
writeFileSync(versionJsonPath, `${JSON.stringify(metadata, null, 2)}\n`, 'utf-8');

const latestJsonPath = join(publishDir, latestJsonName);
writeFileSync(latestJsonPath, `${JSON.stringify(metadata, null, 2)}\n`, 'utf-8');

console.log(`[publish-gitlab] source: ${sourceDmg}`);
console.log(`[publish-gitlab] prepared: ${publishDir}`);
console.log(`[publish-gitlab] release env: ${releaseEnv}`);
console.log(`[publish-gitlab] package: ${packageName}`);
console.log(`[publish-gitlab] version URL: ${versionFileUrl}`);
console.log(`[publish-gitlab] version JSON: ${versionJsonUrl}`);
console.log(`[publish-gitlab] latest JSON: ${latestJsonUrl}`);

const existingVersionFileNames = cleanVersion
	? cleanExistingVersionPackage({
		token,
		dryRun,
		host,
		project,
		packageName,
		version,
		fileNames: versionFileNames,
	})
	: new Set();

uploadVersionFile({ token, dryRun, filePath: versionedDmg, url: versionFileUrl, existingFileNames: existingVersionFileNames });
uploadVersionFile({ token, dryRun, filePath: versionedSha, url: versionShaUrl, existingFileNames: existingVersionFileNames });
uploadVersionFile({ token, dryRun, filePath: versionJsonPath, url: versionJsonUrl, existingFileNames: existingVersionFileNames });

const staleLatestFiles = cleanLatest
	? findExistingPackageFiles({
		token,
		dryRun,
		host,
		project,
		packageName,
		packageVersion: 'latest',
		fileNames: [
			latestJsonName,
			...(uploadLatestBinary ? [latestFileName, `${latestFileName}.sha256`] : []),
		],
	})
	: [];

if (latestAlreadyCurrent({ token, dryRun, latestJsonUrl, metadata })) {
	console.log('[publish-gitlab] latest already points to this build; skip latest uploads');
} else {
	if (uploadLatestBinary) {
		const latestDmg = join(publishDir, latestFileName);
		const latestSha = `${latestDmg}.sha256`;
		copyFileSync(versionedDmg, latestDmg);
		writeFileSync(latestSha, `${digest}  ${latestFileName}\n`, 'utf-8');
		upload({ token, dryRun, filePath: latestDmg, url: latestFileUrl });
		upload({ token, dryRun, filePath: latestSha, url: latestShaUrl });
		console.log(`[publish-gitlab] latest binary URL: ${latestFileUrl}`);
	}

	upload({ token, dryRun, filePath: latestJsonPath, url: latestJsonUrl });

	deleteStaleLatestPackageFiles({ token, dryRun, staleFiles: staleLatestFiles });
}

console.log('[publish-gitlab] done');
