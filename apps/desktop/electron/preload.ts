import { contextBridge, ipcRenderer } from 'electron';
import {
	isCompanySsoLoginPage,
	normalizeSsoUsername,
	SSO_REMEMBERED_USERNAME_STORAGE_KEY,
	syncRememberedSsoUsernameStorage,
} from './sso-username-cache';

if (isCompanySsoLoginPage(window.location.href)) {
	try {
		const remembered = ipcRenderer.sendSync('desktop:get-remembered-sso-username') as string | null;
		syncRememberedSsoUsernameStorage(window.localStorage, remembered, document.cookie);
	} catch {
		/* SSO storage is best-effort; never block the login page. */
	}

	const rememberSubmittedUsername = (): void => {
		// Ant Design Form injects `id="username"` but does not consistently retain
		// a native `name` attribute across SSO releases.
		const input = document.querySelector<HTMLInputElement>(
			'input[name="username"], input#username, input[autocomplete="username"]',
		);
		const username = normalizeSsoUsername(input?.value ?? '');
		if (!username) return;
		try {
			window.localStorage.setItem(SSO_REMEMBERED_USERNAME_STORAGE_KEY, username);
		} catch {
			/* localStorage may be unavailable; main process still persists it. */
		}
		ipcRenderer.send('desktop:remember-sso-username', username);
	};

	window.addEventListener('DOMContentLoaded', () => {
		document.addEventListener('submit', rememberSubmittedUsername, true);
		window.addEventListener('beforeunload', rememberSubmittedUsername);
	}, { once: true });
}

const info = ipcRenderer.sendSync('desktop:get-gateway-info') as { baseUrl: string; token: string; running: boolean };
const version = ipcRenderer.sendSync('desktop:get-version') as string;

contextBridge.exposeInMainWorld('aicpDesktop', {
	isDesktop: true,
	version,
	gatewayBaseUrl: info?.baseUrl ?? 'http://127.0.0.1:18082',
	gatewayToken: info?.token ?? '',
	getUpdateStatus: () => ipcRenderer.invoke('desktop:get-update-status'),
	checkUpdate: () => ipcRenderer.invoke('desktop:check-update'),
	openUpdateDownload: () => ipcRenderer.invoke('desktop:open-update-download'),
	refreshSsoAuth: () => ipcRenderer.invoke('desktop:refresh-sso-auth'),
	clearAuthSession: () => ipcRenderer.invoke('desktop:clear-auth-session'),
	installGateway: () => ipcRenderer.invoke('desktop:install-gateway'),
	startCoDriveServer: () => ipcRenderer.invoke('desktop:start-codriver-server'),
	installMCP: (loginToken: string) => ipcRenderer.invoke('desktop:nexus-cli-login', { loginToken }),
	getNexusMcpStatus: () => ipcRenderer.invoke('desktop:get-nexus-mcp-status'),
	switchSwim: (profile: 'default' | 'lane1' | 'lane2' | 'lane3' | 'lane4') => ipcRenderer.invoke('desktop:switch-swim', profile),
	getGatewayStatus: () => ipcRenderer.invoke('desktop:get-gateway-status'),
	onUpdateStatus: (cb: (status: unknown) => void) => {
		const listener = (_e: Electron.IpcRendererEvent, status: unknown) => cb(status);
		ipcRenderer.on('desktop:update-status', listener);
		return () => ipcRenderer.removeListener('desktop:update-status', listener);
	},
	// Native directory picker for Topic 工作目录 binding.
	pickDir: (title?: string) => ipcRenderer.invoke('desktop:pick-dir', title),
	// Open a path/url in the OS default handler.
	openExternal: (target: string) => ipcRenderer.invoke('desktop:open-external', target),
	// 上报登录态和已认证用户名：驱动悬浮球闸门，并让 SSO 下次回填账号。
	setAuthState: (authenticated: boolean, username?: string) =>
		ipcRenderer.send('desktop:set-auth-state', authenticated, username),
	floating: {
		toggle: () => ipcRenderer.send('fb:toggle'),
		dock: () => ipcRenderer.send('fb:dock'),
		focusMain: (path?: string) => ipcRenderer.send('fb:focus-main', path),
		moveBall: (x: number, y: number) => ipcRenderer.send('fb:move-ball', x, y),
		commitBallPosition: () => ipcRenderer.send('fb:commit-ball-position'),
		getBallBounds: () => ipcRenderer.invoke('fb:get-ball-bounds'),
		getConfig: () => ipcRenderer.invoke('fb:get-config'),
		setEnabled: (v: boolean) => ipcRenderer.send('fb:set-enabled', v),
		setHotkey: (accel: string) => ipcRenderer.send('fb:set-hotkey', accel),
	},
	onMainNavigate: (cb: (path: string) => void) => {
		const listener = (_e: unknown, path: string) => cb(path);
		ipcRenderer.on('main:navigate', listener);
		return () => ipcRenderer.removeListener('main:navigate', listener);
	},
	vibeRaiseSource: (pid: number) => ipcRenderer.send('vibe:raise-source', pid),
});
