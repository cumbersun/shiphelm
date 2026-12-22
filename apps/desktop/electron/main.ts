import { app, BrowserWindow, Menu, powerMonitor, shell, type MenuItemConstructorOptions } from 'electron';
import { existsSync, mkdirSync } from 'node:fs';
import { homedir } from 'node:os';
import { join, resolve } from 'node:path';
import { cleanupRetiredBridgeHooks } from './retired-bridge-hooks';
import { fixPathFromLoginShell } from './fix-path';
import { ensureGateway, retryEnsureGateway } from './gateway';
import { FloatingManager } from './floating';
import { installIpc } from './ipc';
import { ensureNexusPlugin, retryEnsureNexusPlugin } from './nexus';
import { sanitizeCodexNexusConfigFile } from './nexus-codex-config';
import { createMainWindow, rendererBase } from './window';
import { settings } from './settings';
import { installSessionPersistence } from './session-persistence';
import { checkForDesktopUpdate, scheduleStartupUpdateCheck } from './updater';
import { BUILD } from './build-info';
import { createLogger, flushLogs } from './logger';
import { isBlankMainWindowUrl, MainWindowRecoveryBudget, shouldRecreateMainWindow } from './main-window-recovery';
import { closeSplashWindow, createSplashWindow, setSplashRetryHandler, type SplashRetryService, updateSplashService } from './splash';
import { installTestRequestHeaders } from './request-headers';

const log = createLogger('main');
const DESKTOP_PROTOCOL = 'codriver';
const CODEX_CONFIG_PATH = join(homedir(), '.codex', 'config.toml');
const REQUIRED_STARTUP_SERVICES: SplashRetryService[] = ['gateway', 'nexus'];

let mainWin: BrowserWindow | null = null;
let floating: FloatingManager | null = null;
let pendingProtocolUrl: string | null = extractProtocolUrl(process.argv);
let mainWindowRecoveryTimer: NodeJS.Timeout | null = null;
let mainWindowUnresponsiveTimer: NodeJS.Timeout | null = null;
const mainWindowRecoveryBudget = new MainWindowRecoveryBudget(3, 60_000);

function installApplicationMenu(): void {
	const checkForUpdates = (): void => {
		void checkForDesktopUpdate({ getMainWindow: () => mainWin, silentWhenCurrent: false });
	};

	const template: MenuItemConstructorOptions[] = [
		...(process.platform === 'darwin'
			? [{
				label: app.getName(),
				submenu: [
					{ role: 'about' as const },
					{ type: 'separator' as const },
					{ label: 'Check for Updates', click: checkForUpdates },
					{ type: 'separator' as const },
					{ role: 'services' as const },
					{ type: 'separator' as const },
					{ role: 'hide' as const },
					{ role: 'hideOthers' as const },
					{ role: 'unhide' as const },
					{ type: 'separator' as const },
					{ role: 'quit' as const },
				],
			}] satisfies MenuItemConstructorOptions[]
			: [{ role: 'fileMenu' as const }]),
		{ role: 'editMenu' },
		{ role: 'viewMenu' },
		{ role: 'windowMenu' },
		{
			label: '帮助',
			submenu: [
				{
					label: '打开项目主页',
					click: () => {
						const url = BUILD.webUrl || BUILD.apiBase;
						if (url) void shell.openExternal(url);
					},
				},
			],
		},
	];

	Menu.setApplicationMenu(Menu.buildFromTemplate(template));
}

function formatStartupError(error: unknown, fallback: string): string {
	return fallback;
}

function createStartupGate(services: readonly SplashRetryService[]): {
	resolve: (service: SplashRetryService) => void;
	waitForAll: () => Promise<void>;
} {
	const done = new Set<SplashRetryService>();
	let resolveGate: (() => void) | null = null;
	const promise = new Promise<void>((resolve) => {
		resolveGate = resolve;
	});
	return {
		resolve(service) {
			done.add(service);
			if (done.size === services.length) resolveGate?.();
		},
		waitForAll() {
			return promise;
		},
	};
}

// 打包态由 electron-builder 注入图标（见 electron-builder.yml mac.icon）；dev 态 Electron
// 默认显示自己的 logo。BrowserWindow.icon 在 macOS 不影响 Dock，必须显式 dock.setIcon
// 才能换成产品 logo。__dirname = desktop/dist/electron → ../../icons 指向源 icons/。
export const DEV_ICON_PATH = join(__dirname, '..', '..', 'icons', 'icon.iconset', 'icon_512x512@2x.png');

function configureAppIdentity(): void {
	const productName = BUILD.productName || app.getName();
	if (!productName) return;
	app.setName(productName);
	if (app.isPackaged) {
		// Electron can otherwise fall back to "Electron" as userData when launched from
		// renamed/test builds. Keep cookies/cache isolated per desktop flavor.
		const userDataPath = join(app.getPath('appData'), productName);
		mkdirSync(userDataPath, { recursive: true });
		app.setPath('userData', userDataPath);
	}
}

function registerDesktopProtocol(): void {
	log.info('registering desktop protocol', {
		protocol: DESKTOP_PROTOCOL,
		defaultApp: process.defaultApp,
		execPath: process.execPath,
		argv: process.argv,
		isPackaged: app.isPackaged,
	});
	if (process.defaultApp && process.argv[1]) {
		const entry = resolve(process.argv[1]);
		const ok = app.setAsDefaultProtocolClient(DESKTOP_PROTOCOL, process.execPath, [entry]);
		log.info('desktop protocol register attempt', {
			mode: 'defaultApp',
			protocol: DESKTOP_PROTOCOL,
			execPath: process.execPath,
			entry,
			ok,
			isDefaultClient: app.isDefaultProtocolClient(DESKTOP_PROTOCOL),
		});
		return;
	}
	const ok = app.setAsDefaultProtocolClient(DESKTOP_PROTOCOL);
	log.info('desktop protocol register attempt', {
		mode: 'packaged',
		protocol: DESKTOP_PROTOCOL,
		ok,
		isDefaultClient: app.isDefaultProtocolClient(DESKTOP_PROTOCOL),
	});
}

function extractProtocolUrl(argv: string[]): string | null {
	return argv.find((arg) => typeof arg === 'string' && arg.startsWith(`${DESKTOP_PROTOCOL}://`)) ?? null;
}

function mainWindowNeedsRecovery(win: BrowserWindow): boolean {
	if (win.isDestroyed()) return true;
	return shouldRecreateMainWindow({
		destroyed: false,
		crashed: win.webContents.isCrashed(),
		loadingMainFrame: win.webContents.isLoadingMainFrame(),
		url: win.webContents.getURL(),
	});
}

function markAuthFromMainWindowUrl(rawUrl: string): void {
	try {
		const u = new URL(rawUrl);
		const appHost = new URL(rendererBase()).hostname;
		if (/\/login(?:[/?#]|$)/.test(u.pathname + u.search)) {
			floating?.setAuthenticated(false);
			return;
		}
		floating?.setAuthenticated(Boolean(appHost) && u.hostname === appHost);
	} catch {
		/* about:/data:/invalid URL means no authenticated application page. */
		floating?.setAuthenticated(false);
	}
}

function clearMainWindowTimers(): void {
	if (mainWindowRecoveryTimer) clearTimeout(mainWindowRecoveryTimer);
	if (mainWindowUnresponsiveTimer) clearTimeout(mainWindowUnresponsiveTimer);
	mainWindowRecoveryTimer = null;
	mainWindowUnresponsiveTimer = null;
}

function createManagedMainWindow(): BrowserWindow {
	let win: BrowserWindow;
	win = createMainWindow({
		onLoadFailure: (details) => scheduleMainWindowRecovery('did-fail-load', win, 500, details, true),
		onRendererGone: (details) => scheduleMainWindowRecovery('render-process-gone', win, 250, details),
		onUnresponsive: () => {
			if (mainWindowUnresponsiveTimer) return;
			mainWindowUnresponsiveTimer = setTimeout(() => {
				mainWindowUnresponsiveTimer = null;
				scheduleMainWindowRecovery('unresponsive-timeout', win, 0, undefined, true);
			}, 5_000);
		},
		onResponsive: () => {
			if (mainWindowUnresponsiveTimer) clearTimeout(mainWindowUnresponsiveTimer);
			mainWindowUnresponsiveTimer = null;
		},
		onFinishedLoad: (url) => {
			// Electron may still report isLoadingMainFrame() during did-finish-load.
			// The event URL is authoritative here; recoverMainWindow re-checks the
			// live state after the delay so a subsequent valid navigation wins.
			if (mainWin === win && isBlankMainWindowUrl(url)) {
				scheduleMainWindowRecovery('blank-document', win, 250, { url });
			}
		},
		onClosed: () => {
			if (mainWin === win) mainWin = null;
		},
	});
	win.webContents.on('did-navigate', (_event, url) => markAuthFromMainWindowUrl(url));
	win.webContents.on('did-navigate-in-page', (_event, url) => markAuthFromMainWindowUrl(url));
	mainWin = win;
	return win;
}

function recoverMainWindow(reason: string, expectedWindow?: BrowserWindow, details?: unknown, force = false): BrowserWindow | null {
	if ((app as unknown as { isQuitting?: boolean }).isQuitting) return mainWin;
	if (expectedWindow && mainWin !== expectedWindow) return mainWin;
	if (mainWin && !force && !mainWindowNeedsRecovery(mainWin)) return mainWin;
	if (!mainWindowRecoveryBudget.tryAcquire()) {
		log.error('main window recovery exhausted', {
			reason,
			attempts: mainWindowRecoveryBudget.count(),
			url: mainWin && !mainWin.isDestroyed() ? mainWin.webContents.getURL() : '',
			details,
		});
		return mainWin;
	}

	const previous = mainWin;
	mainWin = null;
	clearMainWindowTimers();
	log.warn('main window recovery start', {
		reason,
		attempt: mainWindowRecoveryBudget.count(),
		url: previous && !previous.isDestroyed() ? previous.webContents.getURL() : '',
		details,
	});
	if (previous && !previous.isDestroyed()) previous.destroy();
	const next = createManagedMainWindow();
	log.info('main window recovery created', { reason, webContentsId: next.webContents.id });
	return next;
}

function scheduleMainWindowRecovery(
	reason: string,
	expectedWindow: BrowserWindow,
	delayMs: number,
	details?: unknown,
	force = false,
): void {
	if (mainWin !== expectedWindow || mainWindowRecoveryTimer) return;
	mainWindowRecoveryTimer = setTimeout(() => {
		mainWindowRecoveryTimer = null;
		recoverMainWindow(reason, expectedWindow, details, force);
	}, delayMs);
}

function ensureHealthyMainWindow(source: string): BrowserWindow | null {
	if (!app.isReady()) {
		log.info('main window health check deferred until app ready', { source });
		return null;
	}
	if (!mainWin || mainWin.isDestroyed()) {
		log.info('creating missing main window', { source });
		return createManagedMainWindow();
	}
	if (mainWindowNeedsRecovery(mainWin)) {
		return recoverMainWindow(`health-check:${source}`, mainWin, {
			url: mainWin.webContents.getURL(),
			crashed: mainWin.webContents.isCrashed(),
		});
	}
	return mainWin;
}

function focusMainWindow(path?: string): void {
	const win = ensureHealthyMainWindow('focus');
	if (!win) return;
	if (win.isMinimized()) win.restore();
	win.show();
	win.focus();
	if (path) win.webContents.send('main:navigate', path);
}

function handleProtocolUrl(rawUrl: string): void {
	let route: string | undefined;
	try {
		const url = new URL(rawUrl);
		log.info('received desktop protocol url', {
			rawUrl,
			protocol: url.protocol,
			host: url.host,
			pathname: url.pathname,
			search: url.search,
		});
		if (url.protocol !== `${DESKTOP_PROTOCOL}:`) return;
		const requestedPath = url.searchParams.get('path')?.trim();
		if (requestedPath) {
			route = requestedPath.startsWith('/') ? requestedPath : `/${requestedPath}`;
		}
	} catch (error) {
		log.warn('invalid desktop protocol url', rawUrl, error);
		return;
	}
	if (!mainWin || mainWin.isDestroyed()) {
		log.info('main window not ready, queueing protocol url', { rawUrl, route });
		pendingProtocolUrl = rawUrl;
		return;
	}
	pendingProtocolUrl = null;
	log.info('focusing main window for protocol url', { rawUrl, route });
	focusMainWindow(route);
}

function flushPendingProtocolUrl(): void {
	if (!pendingProtocolUrl) return;
	const rawUrl = pendingProtocolUrl;
	pendingProtocolUrl = null;
	handleProtocolUrl(rawUrl);
}

configureAppIdentity();
registerDesktopProtocol();

if (!app.requestSingleInstanceLock()) {
	app.quit();
}

app.on('second-instance', (_event, argv) => {
	log.info('second-instance event', { argv });
	const protocolUrl = extractProtocolUrl(argv);
	if (protocolUrl) {
		handleProtocolUrl(protocolUrl);
		return;
	}
	focusMainWindow();
});

app.on('open-url', (event, url) => {
	event.preventDefault();
	log.info('open-url event', { url, ready: app.isReady() });
	if (!app.isReady()) {
		pendingProtocolUrl = url;
		return;
	}
	handleProtocolUrl(url);
});

app.whenReady().then(async () => {
	// Show splash immediately so preflight work below does not feel like a blank startup.
	createSplashWindow();

	// 必须最先执行：修正 GUI 启动时被剥光的 PATH（homebrew/nvm/~/.local/bin 等），
	// 否则随后 spawn 的 Gateway / 各 CLI 解析裸命令名一律 ENOENT，
	// 表现为「本地可用、打包后未安装」。详见 fix-path.ts。
	await fixPathFromLoginShell();

	// dev 态 macOS Dock 默认显示 Electron 自带 logo；显式换成产品 logo（打包态已由
	// electron-builder 注入，跳过）。
	if (!app.isPackaged && process.platform === 'darwin' && app.dock && existsSync(DEV_ICON_PATH)) {
		app.dock.setIcon(DEV_ICON_PATH);
	}

	// Remove only hooks installed by the retired Bridge; failures remain retryable.
	for (const result of cleanupRetiredBridgeHooks(homedir())) {
		if (result.status === 'error') log.warn('retired Bridge hook cleanup failed', result);
		else log.info('retired Bridge hooks removed', { file: result.file });
	}

	const gatewayP = ensureGateway((phase) => updateSplashService('gateway', 'starting', phase)).then(
		(gw) => {
			updateSplashService('gateway', gw.running ? 'ready' : 'failed', gw.running ? undefined : '安装失败，请重试');
			return gw;
		},
		(err) => {
			log.error('gateway failed to start', err);
			updateSplashService('gateway', 'failed', formatStartupError(err, '安装失败，请重试'));
			return null;
		},
	);
		// Do not re-run `service install --no-service` after the gateway process is live.
		// That command copies the current binary into ~/.local/bin/codriver-gateway, and
		// rewriting the on-disk executable can terminate the process we just started.

	const startupGate = createStartupGate(REQUIRED_STARTUP_SERVICES);
	const resolvedStartupServices = new Set<SplashRetryService>();
	const inFlightStartupTasks = new Map<SplashRetryService, Promise<void>>();

	const markStartupReady = (service: SplashRetryService): void => {
		if (resolvedStartupServices.has(service)) return;
		resolvedStartupServices.add(service);
		startupGate.resolve(service);
	};

	const runStartupTask = (service: SplashRetryService, runner: () => Promise<void>): void => {
		if (resolvedStartupServices.has(service) || inFlightStartupTasks.has(service)) return;
		const task = runner().finally(() => {
			inFlightStartupTasks.delete(service);
		});
		inFlightStartupTasks.set(service, task);
	};

	const startGatewayTask = (retry = false): void => {
		runStartupTask('gateway', async () => {
			try {
				const gateway = await (retry ? retryEnsureGateway : ensureGateway)((phase) =>
					updateSplashService('gateway', 'starting', phase),
				);
				if (!gateway.running) {
					throw new Error('网关未启动');
				}
				updateSplashService('gateway', 'ready');
				markStartupReady('gateway');
			} catch (error) {
				log.error(retry ? 'gateway retry failed' : 'gateway failed to auto-install', error);
				updateSplashService('gateway', 'failed', formatStartupError(error, '安装失败，请重试'));
			}
		});
	};

	const startNexusTask = (retry = false): void => {
		runStartupTask('nexus', async () => {
			try {
				await (retry ? retryEnsureNexusPlugin : ensureNexusPlugin)((phase: string) =>
					updateSplashService('nexus', 'starting', phase),
				);
				updateSplashService('nexus', 'ready');
				markStartupReady('nexus');
			} catch (error) {
				log.error(retry ? 'nexus retry failed' : 'nexus failed to auto-install', error);
				updateSplashService('nexus', 'failed', formatStartupError(error, '安装失败，请重试'));
			}
		});
	};

	setSplashRetryHandler((service) => {
		if (service === 'gateway') {
			startGatewayTask(true);
			return;
		}
		if (service === 'nexus') {
			startNexusTask(true);
			return;
		}
	});

	startNexusTask();

	// 必须在 createMainWindow()（其内部 loadURL 应用域、触发首屏 SSO 跳转）之前 await：
	// 保证 cookie 持久化监听就位，第一次登录下发的会话 cookie 即被改写为持久 cookie，
	// 之后每次启动不再重新走 SSO。
	await installSessionPersistence();
	installTestRequestHeaders();

	// Keep the existing Gateway/Nexus startup requirements.
	const gateway = await gatewayP;
	if (gateway?.running) {
		markStartupReady('gateway');
	}
	await startupGate.waitForAll();

	// Give the user time to see all services reach their final state.
	await new Promise((r) => setTimeout(r, 2000));

	const sanitizedCodexConfig = sanitizeCodexNexusConfigFile({ configPath: CODEX_CONFIG_PATH });
	if (sanitizedCodexConfig.changed) {
		log.info('sanitized duplicate codex nexus config before main window', { path: CODEX_CONFIG_PATH });
	}

	closeSplashWindow();

	installApplicationMenu();
	mainWin = createManagedMainWindow();
	floating = new FloatingManager(() => mainWin, focusMainWindow);
	installIpc(floating);
	flushPendingProtocolUrl();
	scheduleStartupUpdateCheck(() => mainWin);

	app.on('activate', () => {
		focusMainWindow();
	});
	powerMonitor.on('resume', () => {
		setTimeout(() => ensureHealthyMainWindow('power-resume'), 1_000);
	});
});

app.on('before-quit', () => {
	(app as unknown as { isQuitting?: boolean }).isQuitting = true;
	clearMainWindowTimers();
	flushLogs();
});

app.on('window-all-closed', () => {
	// Keep running on macOS so the Dock can reopen the window; quit elsewhere.
	if (process.platform !== 'darwin') app.quit();
});
