import { app, BrowserWindow, dialog, ipcMain, session, shell } from 'electron';
import { fileURLToPath } from 'node:url';
import { isAbsolute } from 'node:path';
import type { FloatingManager } from './floating';
import { ensureGateway, getGatewayInfo } from './gateway';
import { installMCP, getNexusMcpStatus, type NexusCliLoginResult } from './nexus';
import { raiseSourceByPid } from './vibe-raise';
import { checkForDesktopUpdate, getLastUpdateResult, openLatestUpdateDownload } from './updater';
import {
	clearAppSessionCookies,
	persistCurrentAuthCookies,
	persistRememberedSsoUsername,
} from './session-persistence';
import { BUILD } from './build-info';
import { createLogger } from './logger';
import { settings } from './settings';
import { isRequestHeaderProfile } from './request-header-profiles';
import { isCompanySsoLoginPage, normalizeSsoUsername } from './sso-username-cache';

const sessionLog = createLogger('session-persistence');
const installLog = createLogger('gateway-install');

interface DesktopSsoRefreshResult {
	ok: boolean;
	status?: number;
	message?: string;
}

interface DesktopGatewayInstallResult {
	ok: boolean;
	code?: number | null;
	message?: string;
	stdout?: string;
	stderr?: string;
}

interface DesktopNexusCliLoginPayload {
	loginToken: string;
}

let gatewayInstallRunning: Promise<DesktopGatewayInstallResult> | null = null;

function apiBaseURL(): string {
	return process.env.AICP_API_BASE || BUILD.apiBase || BUILD.webUrl;
}

function isJsonResponse(res: Response): boolean {
	const contentType = res.headers.get('content-type') ?? '';
	return /\bapplication\/json\b|\+json\b/i.test(contentType);
}

function trustedRendererOrigins(): Set<string> {
	const origins = new Set<string>();
	const urls = [BUILD.webUrl, process.env.AICP_WEB_URL];
	if (!app.isPackaged) {
		urls.push(process.env.AICP_DEV_URL);
	}
	for (const raw of urls) {
		if (!raw) continue;
		try {
			origins.add(new URL(raw).origin);
		} catch {
			/* invalid build URL ignored */
		}
	}
	return origins;
}

function assertTrustedRenderer(event: Electron.IpcMainInvokeEvent): void {
	const origins = trustedRendererOrigins();
	const senderURL = event.senderFrame?.url || event.sender.getURL();
	let senderOrigin = '';
	try {
		senderOrigin = new URL(senderURL).origin;
	} catch {
		/* invalid sender URL rejected below */
	}
	if (!senderOrigin || !origins.has(senderOrigin)) {
		throw new Error(`untrusted desktop IPC sender: ${senderURL || 'unknown'}`);
	}
}

function isCompanySsoRenderer(event: Electron.IpcMainEvent): boolean {
	return isCompanySsoLoginPage(event.senderFrame?.url || event.sender.getURL());
}

async function refreshSsoAuthWithDesktopSession(): Promise<DesktopSsoRefreshResult> {
	const base = apiBaseURL();
	if (!base) {
		return { ok: false, message: 'desktop api base is not configured' };
	}

	const url = new URL('/api/auth/login/sso', base).toString();
	let res: Response;
	try {
		res = await session.defaultSession.fetch(url, {
			method: 'POST',
			credentials: 'include',
			redirect: 'manual',
		});
	} catch (err) {
		return { ok: false, message: err instanceof Error ? err.message : 'desktop sso refresh request failed' };
	}
	if (res.status >= 300 && res.status < 400) {
		return {
			ok: false,
			status: 401,
			message: `sso redirect required: ${res.headers.get('location') ?? 'unknown location'}`,
		};
	}
	if (!res.ok) {
		return { ok: false, status: res.status, message: `desktop sso refresh failed: ${res.status}` };
	}
	if (!isJsonResponse(res)) {
		return { ok: false, status: 401, message: 'desktop sso refresh returned non-json response' };
	}

	let json: { code?: number | string; message?: string };
	try {
		json = await res.json() as { code?: number | string; message?: string };
	} catch (err) {
		return { ok: false, message: err instanceof Error ? err.message : 'desktop sso refresh parse failed' };
	}
	if (json.code !== 200 && json.code !== 201 && json.code !== '200' && json.code !== '201') {
		return { ok: false, status: Number(json.code) || 401, message: json.message ?? 'desktop sso refresh failed' };
	}

	try {
		await persistCurrentAuthCookies();
	} catch (err) {
		sessionLog.warn('persist after desktop sso refresh failed', err);
	}
	return { ok: true };
}

function installGatewayWithDesktopFlow(): Promise<DesktopGatewayInstallResult> {
	if (gatewayInstallRunning) return gatewayInstallRunning;
	gatewayInstallRunning = (async () => {
		try {
			installLog.info('ensuring gateway via desktop main flow');
			const gateway = await ensureGateway();
			installLog.info('gateway ensure completed', gateway);
			return {
				ok: gateway.running,
				message: gateway.running ? undefined : 'gateway is not running after ensureGateway',
			};
		} catch (err) {
			const message = err instanceof Error ? err.message : 'gateway ensure failed';
			installLog.warn('gateway ensure failed', { message });
			return {
				ok: false,
				message,
			};
		}
	})().finally(() => {
		gatewayInstallRunning = null;
	});
	return gatewayInstallRunning;
}

async function installGatewayForTrustedRenderer(event: Electron.IpcMainInvokeEvent): Promise<DesktopGatewayInstallResult> {
	assertTrustedRenderer(event);
	return installGatewayWithDesktopFlow();
}

async function installMCPForTrustedRenderer(
	event: Electron.IpcMainInvokeEvent,
	payload: DesktopNexusCliLoginPayload,
): Promise<NexusCliLoginResult> {
	assertTrustedRenderer(event);
	return installMCP(payload.loginToken);
}

/** Register window/native-only IPC. Gateway execution data flows over HTTP/WS directly. */
export function installIpc(floating: FloatingManager): void {
	let authUpdateCheckRunning = false;

	// Synchronous gateway info for preload (renderer reads baseUrl/token synchronously).
	ipcMain.on('desktop:get-gateway-info', (e) => {
		e.returnValue = getGatewayInfo();
	});
	ipcMain.handle('desktop:get-gateway-status', () => getGatewayInfo());

	ipcMain.on('desktop:get-version', (e) => {
		e.returnValue = BUILD.version;
	});
	ipcMain.on('desktop:get-remembered-sso-username', (e) => {
		e.returnValue = isCompanySsoRenderer(e) ? settings.getRememberedSsoUsername() : null;
	});
	ipcMain.on('desktop:remember-sso-username', (e, rawUsername: unknown) => {
		if (!isCompanySsoRenderer(e) || typeof rawUsername !== 'string') return;
		const username = normalizeSsoUsername(rawUsername);
		if (!username) return;
		void persistRememberedSsoUsername(username)
			.catch((err) => sessionLog.warn('persist submitted SSO username failed', err));
	});
	ipcMain.handle('desktop:get-update-status', () => getLastUpdateResult());
	ipcMain.handle('desktop:check-update', (e) =>
		checkForDesktopUpdate({ getMainWindow: () => BrowserWindow.fromWebContents(e.sender), silentWhenCurrent: false })
	);
	ipcMain.handle('desktop:open-update-download', () => openLatestUpdateDownload());
	ipcMain.handle('desktop:refresh-sso-auth', () => refreshSsoAuthWithDesktopSession());
	ipcMain.handle('desktop:clear-auth-session', () => clearAppSessionCookies());
	ipcMain.handle('desktop:install-gateway', (e) => installGatewayForTrustedRenderer(e));
	ipcMain.handle('desktop:start-codriver-server', async (e) => {
		assertTrustedRenderer(e);
		try {
			const info = await ensureGateway();
			return { ok: true, baseUrl: info.baseUrl, running: info.running };
		} catch (err) {
			return { ok: false, message: err instanceof Error ? err.message : String(err) };
		}
	});
	ipcMain.handle('desktop:nexus-cli-login', (e, payload: DesktopNexusCliLoginPayload) =>
		installMCPForTrustedRenderer(e, payload)
	);
	ipcMain.handle('desktop:get-nexus-mcp-status', () => getNexusMcpStatus());
	ipcMain.handle('desktop:switch-swim', (e, profile: unknown) => {
		assertTrustedRenderer(e);
		if (BUILD.env !== 'test' || !isRequestHeaderProfile(profile)) return { ok: false };
		settings.setRequestHeaderProfile(profile);
		for (const win of BrowserWindow.getAllWindows()) {
			if (!win.isDestroyed()) win.webContents.reload();
		}
		return { ok: true };
	});

	// renderer → main：登录态变化通知。AuthGuard/用户态在 /api/user/me 成功或 401 时调用。
	// 悬浮球依赖此信号决定是否拉起，避免未登录时 ball 窗口加载 /ball 被网关 302 跳 SSO 卡死。
	ipcMain.on('desktop:set-auth-state', (e, authenticated: boolean, username?: string) => {
		try {
			assertTrustedRenderer(e);
		} catch (err) {
			sessionLog.warn('ignored auth state from untrusted renderer', err);
			return;
		}
		floating.setAuthenticated(Boolean(authenticated));
		if (!authenticated) return;

		const shouldUseAuthenticatedFallback = BUILD.env !== 'local' && username !== 'local-demo';
		const persistence = Promise.all([
			persistCurrentAuthCookies(),
			typeof username === 'string' && shouldUseAuthenticatedFallback
				? persistRememberedSsoUsername(username)
				: Promise.resolve(false),
		]);
		if (authUpdateCheckRunning) {
			void persistence.catch((err) => sessionLog.warn('persist after auth failed', err));
			return;
		}

		authUpdateCheckRunning = true;
		const win = BrowserWindow.fromWebContents(e.sender);
		void persistence
			.catch((err) => sessionLog.warn('persist after auth failed', err))
			.then(() => checkForDesktopUpdate({ getMainWindow: () => win, silentWhenCurrent: true }))
			.finally(() => {
				authUpdateCheckRunning = false;
			});
	});

	// Floating window controls
	ipcMain.on('fb:toggle', () => floating.togglePanel());
	ipcMain.on('fb:dock', () => floating.dockPanel());
	ipcMain.on('fb:focus-main', (_e, path?: string) => floating.focusMain(path));
	ipcMain.on('fb:move-ball', (_e, x: number, y: number) => floating.moveBall(x, y));
	ipcMain.on('fb:commit-ball-position', () => floating.commitBallPosition());
	ipcMain.on('fb:set-enabled', (_e, v: boolean) => floating.setEnabled(v));
	ipcMain.on('fb:set-hotkey', (_e, accel: string) => floating.setHotkey(accel));
	ipcMain.handle('fb:get-ball-bounds', () => floating.getBallBounds());
	ipcMain.handle('fb:get-config', () => floating.getConfig());

	// Native: raise the source terminal/IDE of a session (renderer passes the pid).
	ipcMain.on('vibe:raise-source', (_e, pid: number) => raiseSourceByPid(pid));

	// Native directory picker for Topic 工作目录 binding.
	ipcMain.handle('desktop:pick-dir', async (e, title?: string) => {
		const win = BrowserWindow.fromWebContents(e.sender) ?? undefined;
		const res = win
			? await dialog.showOpenDialog(win, { title: title ?? '选择本地工作目录', properties: ['openDirectory', 'createDirectory'] })
			: await dialog.showOpenDialog({ title: title ?? '选择本地工作目录', properties: ['openDirectory', 'createDirectory'] });
		if (res.canceled || res.filePaths.length === 0) return { ok: false, canceled: true };
		return { ok: true, path: res.filePaths[0] };
	});

	// Native: open a file/dir/url in the OS default handler (IDE 外链/reveal).
	ipcMain.handle('desktop:open-external', async (_e, target: string) => {
		const resolved = target.startsWith('file://') ? fileURLToPath(target) : target;
		if (isAbsolute(resolved)) {
			const err = await shell.openPath(resolved);
			if (err) throw new Error(err);
		} else {
			await shell.openExternal(target);
		}
		return { ok: true };
	});
}
