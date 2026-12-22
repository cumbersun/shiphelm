import { app, BrowserWindow, dialog, session, shell } from 'electron';
import { BUILD } from './build-info';
import { createLogger } from './logger';

const log = createLogger('updater');

const DEFAULT_UPDATE_URLS = buildUpdateUrls();

export interface ReleaseMetadata {
	version?: string;
	env?: string;
	platform?: string;
	fileName?: string;
	url?: string;
	sha256?: string;
	commit?: string;
	force?: boolean;
	releaseNotes?: string;
	releaseNotesFormat?: 'markdown' | 'text';
	releasedAt?: string;
}

export interface UpdateCheckResult {
	updateAvailable: boolean;
	required: boolean;
	currentVersion: string;
	latest?: ReleaseMetadata;
}

let startupCheckScheduled = false;
let lastUpdateResult: UpdateCheckResult | null = null;

export function scheduleStartupUpdateCheck(getMainWindow: () => BrowserWindow | null): void {
	if (startupCheckScheduled) return;
	startupCheckScheduled = true;
	const runAfterFirstPaint = () => {
		setTimeout(() => {
			void checkForDesktopUpdate({ getMainWindow, silentWhenCurrent: true });
		}, 300);
	};

	const win = getMainWindow();
	if (!win || win.isDestroyed() || !win.webContents.isLoading()) {
		runAfterFirstPaint();
		return;
	}

	win.webContents.once('did-finish-load', runAfterFirstPaint);
}

export async function checkForDesktopUpdate(options: {
	getMainWindow?: () => BrowserWindow | null;
	silentWhenCurrent?: boolean;
	promptOnAvailable?: boolean;
} = {}): Promise<UpdateCheckResult | null> {
	const currentVersion = getCurrentVersion();
	let latest: ReleaseMetadata;

	try {
		latest = await fetchLatestRelease();
	} catch (err) {
		log.error('failed to fetch latest release', err);
		if (!options.silentWhenCurrent) {
			await showMessage(options.getMainWindow?.(), {
				type: 'warning',
				title: '检查更新失败',
				message: '暂时无法获取最新版本信息。',
				detail: err instanceof Error ? err.message : String(err),
			});
		}
		return publishUpdateResult({ updateAvailable: false, required: false, currentVersion });
	}

	if (!latest.version || !latest.url) {
		log.warn('latest release metadata is incomplete', latest);
		if (!options.silentWhenCurrent) {
			await showMessage(options.getMainWindow?.(), {
				type: 'warning',
				title: '检查更新失败',
				message: '最新版本信息不完整。',
				detail: '缺少 version 或 url 字段。',
			});
		}
		return publishUpdateResult({ updateAvailable: false, required: false, currentVersion, latest });
	}

	if (!isPlatformSupported(latest.platform)) {
		log.warn('latest release platform mismatch', { current: process.platform, latest: latest.platform });
		if (!options.silentWhenCurrent) {
			await showMessage(options.getMainWindow?.(), {
				type: 'info',
				title: '暂无可用更新',
				message: '当前平台暂无可用更新包。',
				detail: latest.platform ? `最新包平台: ${latest.platform}` : undefined,
			});
		}
		return publishUpdateResult({ updateAvailable: false, required: false, currentVersion, latest });
	}

	const updateAvailable = isNewerVersion(latest.version, currentVersion);
	const required = Boolean(latest.force);
	log.info('checked', {
		env: BUILD.env,
		isPackaged: app.isPackaged,
		currentVersion,
		latestVersion: latest.version,
		latestPlatform: latest.platform,
		updateAvailable,
		required,
	});

	if (!updateAvailable) {
		if (!options.silentWhenCurrent) {
			await showMessage(options.getMainWindow?.(), {
				type: 'info',
				title: '已是最新版本',
				message: `当前版本 ${formatVersion(currentVersion)} 已是最新。`,
			});
		}
		return publishUpdateResult({ updateAvailable: false, required: false, currentVersion, latest });
	}

	const result = publishUpdateResult({ updateAvailable: true, required, currentVersion, latest });
	if (options.promptOnAvailable !== false) {
		showUpdateWindow(options.getMainWindow?.());
	}
	return result;
}

function getCurrentVersion(): string {
	return BUILD.version || app.getVersion();
}

function buildUpdateUrls(): string[] {
	const runtimeApiBase = app.isPackaged ? '' : process.env.AICP_BACKEND_URL || process.env.CODRIVER_BACKEND_URL || '';
	const env = encodeURIComponent(BUILD.env || 'test');
	const bases = [
		runtimeApiBase,
		BUILD.apiBase,
		BUILD.webUrl,
	].filter((base): base is string => Boolean(base?.trim()));

	return [...new Set(bases.map((base) => base.replace(/\/$/, '')))].map(
		(apiBase) => `${apiBase}/api/desktop/releases/latest?env=${env}&platform=darwin-arm64`,
	);
}

export function getLastUpdateResult(): UpdateCheckResult | null {
	return lastUpdateResult;
}

export async function openLatestUpdateDownload(): Promise<{ ok: boolean }> {
	const url = lastUpdateResult?.latest?.url;
	if (!url) {
		throw new Error('no update download url available');
	}
	await shell.openExternal(url);
	return { ok: true };
}

function publishUpdateResult(result: UpdateCheckResult): UpdateCheckResult {
	lastUpdateResult = result;
	for (const win of BrowserWindow.getAllWindows()) {
		if (!win.isDestroyed()) {
			win.webContents.send('desktop:update-status', result);
		}
	}
	return result;
}

async function fetchLatestRelease(): Promise<ReleaseMetadata> {
	const errors: string[] = [];
	for (const url of DEFAULT_UPDATE_URLS) {
		try {
			const res = await fetchWithDesktopSession(url);
			if (!res.ok) {
				throw new Error(`latest release request failed: ${res.status} ${res.statusText}`);
			}
			const contentType = res.headers.get('content-type') || '';
			const body = await res.text();
			if (!contentType.includes('application/json')) {
				throw new Error(`latest release returned non-json from ${url}: ${contentType}; body=${body.slice(0, 120)}`);
			}
			return JSON.parse(body) as ReleaseMetadata;
		} catch (err) {
			errors.push(err instanceof Error ? err.message : String(err));
		}
	}
	throw new Error(errors.join('\n'));
}

function fetchWithDesktopSession(url: string): Promise<Response> {
	return session.defaultSession.fetch(url, {
		headers: {
			Accept: 'application/json',
		},
	});
}

function showUpdateWindow(win: BrowserWindow | null | undefined): void {
	if (!win || win.isDestroyed()) return;
	if (win.isMinimized()) win.restore();
	win.show();
	win.focus();
}

function showMessage(win: BrowserWindow | null | undefined, options: Electron.MessageBoxOptions): Promise<Electron.MessageBoxReturnValue> {
	return win && !win.isDestroyed() ? dialog.showMessageBox(win, options) : dialog.showMessageBox(options);
}

function formatVersion(version: string): string {
	return version.startsWith('v') ? version : `v${version}`;
}

function isPlatformSupported(platform: string | undefined): boolean {
	if (!platform) return true;
	if (process.platform === 'darwin') {
		return platform === 'darwin-arm64' || platform === 'darwin-x64';
	}
	return platform.startsWith(process.platform);
}

export function isNewerVersion(remote: string, current: string): boolean {
	const a = parseVersion(remote);
	const b = parseVersion(current);
	const len = Math.max(a.length, b.length);
	for (let i = 0; i < len; i += 1) {
		const av = a[i] ?? 0;
		const bv = b[i] ?? 0;
		if (av > bv) return true;
		if (av < bv) return false;
	}
	return false;
}

function parseVersion(version: string): number[] {
	return version
		.trim()
		.replace(/^v/i, '')
		.split(/[.-]/)
		.map((part) => Number.parseInt(part, 10))
		.map((part) => (Number.isFinite(part) ? part : 0));
}

log.info(`env=${BUILD.env} latest=${DEFAULT_UPDATE_URLS.join(', ')}`);
