import { app, BrowserWindow, screen } from 'electron';
import { existsSync } from 'node:fs';
import { join } from 'node:path';
import { BUILD } from './build-info';
import { createLogger } from './logger';
import { settings } from './settings';

const PRELOAD = join(__dirname, 'preload.js');
// dev 态 Win/Linux 任务栏/窗口图标：喂产品 logo PNG（macOS Dock 由 main.ts dock.setIcon
// 接管，打包态由 electron-builder 注入）。__dirname = desktop/dist/electron。
const DEV_ICON_PATH = join(__dirname, '..', '..', 'icons', 'icon.iconset', 'icon_512x512@2x.png');
const log = createLogger('main-window');

export interface MainWindowLifecycleHooks {
	onLoadFailure?: (details: { errorCode: number; errorDescription: string; validatedURL: string }) => void;
	onRendererGone?: (details: Electron.RenderProcessGoneDetails) => void;
	onUnresponsive?: () => void;
	onResponsive?: () => void;
	onFinishedLoad?: (url: string) => void;
	onClosed?: () => void;
}

/** Origin the renderer is served from (dev: Vite; packaged: remote gateway URL). */
export function rendererBase(): string {
	if (!app.isPackaged) {
		// Vite dev server on loopback. Vite allows localhost/127.0.0.1 hosts by default
		// (allowedHosts only gates custom domains), so loopback needs no /etc/hosts entry.
		return process.env.AICP_DEV_URL ?? 'http://127.0.0.1:5173';
	}
	return process.env.AICP_WEB_URL || BUILD.webUrl || 'http://localhost:5173';
}

/**
 * Returns true when at least a portion of the rect is within a connected display.
 * Prevents the window from being restored at coordinates that no longer belong
 * to any screen (e.g. after disconnecting an external monitor).
 */
function ensureVisible(bounds: { x: number; y: number; width: number; height: number }): boolean {
	const displays = screen.getAllDisplays();
	for (const d of displays) {
		const { x, y, width, height } = d.bounds;
		const overlapX = bounds.x < x + width && bounds.x + bounds.width > x;
		const overlapY = bounds.y < y + height && bounds.y + bounds.height > y;
		if (overlapX && overlapY) return true;
	}
	return false;
}

export function createMainWindow(hooks: MainWindowLifecycleHooks = {}): BrowserWindow {
	const saved = settings.getWindow();
	const visible = saved?.x != null && saved?.y != null && ensureVisible(saved as { x: number; y: number; width: number; height: number });
	const win = new BrowserWindow({
		show: false,
		width: saved?.width ?? 1280,
		height: saved?.height ?? 800,
		...(visible ? { x: saved!.x, y: saved!.y } : {}),
		minWidth: 1024,
		minHeight: 680,
		title: 'Codriver',
		backgroundColor: '#ffffff',
		icon: !app.isPackaged && existsSync(DEV_ICON_PATH) ? DEV_ICON_PATH : undefined,
		// 隐藏原生标题栏；由渲染层的 WindowTopBar 接管整条 chrome（对齐 Orbit）。
		// macOS：保留红绿灯，trafficLightPosition 压入自定义顶栏内垂直居中（顶栏高 36px → y≈12）。
		// Win/Linux：用 titleBarOverlay 让 OS 自绘 caption 按钮。
		titleBarStyle: 'hidden',
		...(process.platform === 'darwin'
			? { trafficLightPosition: { x: 12, y: 12 } }
			: { titleBarOverlay: { color: '#ffffff', symbolColor: '#333333', height: 36 } }),
		webPreferences: {
			preload: PRELOAD,
			contextIsolation: true,
			sandbox: true,
			nodeIntegration: false,
			...(app.isPackaged ? {} : { webSecurity: false }),
		},
	});

	win.once('ready-to-show', () => win.show());
	void win.loadURL(rendererBase()).catch((error) => {
		log.warn('initial loadURL rejected', {
			url: rendererBase(),
			error: error instanceof Error ? error.message : String(error),
		});
	});
	if (!app.isPackaged) {
		win.webContents.once('did-finish-load', () => {
			win.webContents.openDevTools({ mode: 'right' });
		});
	}

	const persist = () => {
		const b = win.getBounds();
		settings.setWindow({ width: b.width, height: b.height, x: b.x, y: b.y });
	};
	win.on('resize', persist);
	win.on('move', persist);

	win.webContents.on('did-fail-load', (_event, errorCode, errorDescription, validatedURL, isMainFrame) => {
		if (!isMainFrame || errorCode === -3) return; // ERR_ABORTED: superseded navigation.
		log.warn('did-fail-load', { errorCode, errorDescription, validatedURL });
		hooks.onLoadFailure?.({ errorCode, errorDescription, validatedURL });
	});
	win.webContents.on('render-process-gone', (_event, details) => {
		log.error('render-process-gone', details);
		hooks.onRendererGone?.(details);
	});
	win.webContents.on('unresponsive', () => {
		log.warn('unresponsive', { url: win.webContents.getURL() });
		hooks.onUnresponsive?.();
	});
	win.webContents.on('responsive', () => {
		log.info('responsive', { url: win.webContents.getURL() });
		hooks.onResponsive?.();
	});
	win.webContents.on('did-finish-load', () => {
		const url = win.webContents.getURL();
		log.info('did-finish-load', { url });
		hooks.onFinishedLoad?.(url);
	});

	// macOS: hide instead of destroy so re-show is instant and login state is kept.
	win.on('close', (e) => {
		if (process.platform === 'darwin' && !(app as unknown as { isQuitting?: boolean }).isQuitting) {
			e.preventDefault();
			win.hide();
		}
	});
	win.on('closed', () => hooks.onClosed?.());

	return win;
}
