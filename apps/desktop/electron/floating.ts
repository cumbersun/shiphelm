import { BrowserWindow, globalShortcut, screen } from 'electron';
import { join } from 'node:path';
import { settings } from './settings';
import { rendererBase } from './window';

const PRELOAD = join(__dirname, 'preload.js');
const BALL = 40;

function isDesktopAssistantFeatureEnabled(): boolean {
	// The Bridge-backed desktop assistant has been retired.
	return false;
}

export class FloatingManager {
	private ball: BrowserWindow | null = null;
	private panel: BrowserWindow | null = null;
	private hotkey: string;
	private getMain: () => BrowserWindow | null;
	private focusMainWindow: (path?: string) => void;
	// 登录闸门：未登录时即便 config.enabled=true 也不创建悬浮球/面板。
	// 否则 ball 窗口在登录前 loadURL(应用域/ball)，没有会话 cookie → 网关 302 跳 SSO，
	// 悬浮球里加载出来的就是 SSO 登录页（而非 icon），且登录后不会自动重载，永远卡住。
	// 登录态由 main.ts 经 setAuthenticated() 驱动（renderer IPC 上报 + 主窗 did-navigate 兜底）。
	// 常驻球另受 floating.enabled 约束（默认 false）；Tray raisePanel 仅受登录闸门，可按需唤起面板。
	private authenticated = false;

	constructor(getMain: () => BrowserWindow | null, focusMainWindow?: (path?: string) => void) {
		this.getMain = getMain;
		this.focusMainWindow = focusMainWindow ?? ((path?: string) => this.focusMainDirectly(path));
		this.hotkey = settings.getFloating().hotkey;
	}

	private url(route: '/ball' | '/launcher'): string {
		return `${rendererBase()}${route}`;
	}

	start(): void {
		if (!isDesktopAssistantFeatureEnabled()) return;
		if (!settings.getFloating().enabled) return;
		if (!this.authenticated) return;
		this.ensureBall();
		this.ensurePanel();
	}

	/**
	 * renderer 登录成功/登出（或 401）时上报登录态：
	 * - true：仅当 config.enabled 时拉起常驻悬浮球（默认关闭，不自动出球）
	 * - false：立即销毁悬浮球，避免 ball/panel 在应用域被 302 跳 SSO
	 * 幂等：同值重复调用直接返回。
	 * 注意：Tray 的 raisePanel 仍可在已登录时按需弹面板，不依赖 enabled。
	 */
	setAuthenticated = (authed: boolean): void => {
		if (this.authenticated === authed) return;
		this.authenticated = authed;
		if (authed) this.start();
		else this.stop();
	};

	stop(): void {
		this.ball?.destroy();
		this.panel?.destroy();
		this.ball = null;
		this.panel = null;
	}

	private ensureBall(): void {
		if (this.ball && !this.ball.isDestroyed()) return;
		const cfg = settings.getFloating();
		const { width: sw, height: sh } = screen.getPrimaryDisplay().workAreaSize;
		const defaultX = sw - BALL - 24;
		const defaultY = Math.round(sh * 0.62);
		let bx = cfg.ballPosition?.x ?? defaultX;
		let by = cfg.ballPosition?.y ?? defaultY;
		if (cfg.ballPosition) {
			const onScreen = screen.getAllDisplays().some((d) => {
				const { x, y, width, height } = d.bounds;
				return bx + BALL > x && bx < x + width && by + BALL > y && by < y + height;
			});
			if (!onScreen) { bx = defaultX; by = defaultY; }
		}
		this.ball = new BrowserWindow({
			width: BALL,
			height: BALL,
			x: bx,
			y: by,
			frame: false,
			transparent: true,
			// Opaque DARK fallback (not transparent-alpha — that paints white on macOS).
			// When window transparency fails, the backing shows this dark color instead
			// of white; OS rounds the window so corners stay clean. The renderer fills
			// the whole window with the squircle, so this only ever shows at the corners.
			backgroundColor: '#0b0f14',
			roundedCorners: true,
			alwaysOnTop: true,
			skipTaskbar: true,
			resizable: false,
			minimizable: false,
			maximizable: false,
			fullscreenable: false,
			hasShadow: false,
			webPreferences: { preload: PRELOAD, contextIsolation: true, sandbox: true, nodeIntegration: false },
		});
		this.ball.setVisibleOnAllWorkspaces(true, { visibleOnFullScreen: false });
		this.ball.loadURL(this.url('/ball'));
	}

	private ensurePanel(): void {
		if (this.panel && !this.panel.isDestroyed()) return;
		const cfg = settings.getFloating();
		this.panel = new BrowserWindow({
			width: cfg.panelSize?.width ?? 560,
			height: cfg.panelSize?.height ?? 460,
			minWidth: 420,
			minHeight: 320,
			maxWidth: 960,
			maxHeight: 800,
			frame: false,
			transparent: true,
			alwaysOnTop: true,
			skipTaskbar: true,
			resizable: true,
			show: false,
			hasShadow: true,
			roundedCorners: true,
			webPreferences: { preload: PRELOAD, contextIsolation: true, sandbox: true, nodeIntegration: false },
		});
		this.panel.loadURL(this.url('/launcher'));
		this.panel.on('resize', () => {
			if (!this.panel) return;
			const b = this.panel.getBounds();
			settings.setFloating({ panelSize: { width: b.width, height: b.height } });
		});
	}

	togglePanel = (): void => {
		if (!isDesktopAssistantFeatureEnabled()) return;
		// 未登录时不创建/弹出面板（同 start 的登录闸门，避免 /launcher 被 302 跳 SSO）。
		// 顶栏/热键与「桌面助手」开关一致：enabled=false 时不弹；Tray 走 raisePanel，不受此约束。
		if (!this.authenticated) return;
		if (!settings.getFloating().enabled) return;
		this.ensurePanel();
		if (!this.panel || this.panel.isDestroyed()) return;
		if (this.panel.isVisible()) this.dockPanel();
		else this.showPanelNearBall();
	};

	private showPanelNearBall(): void {
		this.ensurePanel();
		if (!this.panel) return;
		const ballBounds = this.ball?.getBounds();
		const work = screen.getPrimaryDisplay().workArea;
		const size = this.panel.getBounds();
		let x = work.x + work.width - size.width - 24;
		let y = work.y + Math.round(work.height * 0.2);
		if (ballBounds) {
			// open to the left of the ball if it's on the right half, else to the right.
			if (ballBounds.x > work.x + work.width / 2) x = Math.max(work.x + 8, ballBounds.x - size.width - 8);
			else x = Math.min(work.x + work.width - size.width - 8, ballBounds.x + ballBounds.width + 8);
			y = Math.min(Math.max(work.y + 8, ballBounds.y - 40), work.y + work.height - size.height - 8);
		}
		this.panel.setPosition(Math.round(x), Math.round(y));
		this.panel.show();
		this.panel.focus();
	}

	dockPanel = (): void => {
		this.panel?.hide();
	};

	/** Tray 等按需唤起：仅登录闸门，不绑 floating.enabled（与常驻球开关解耦）。 */
	raisePanel = (): void => {
		if (!isDesktopAssistantFeatureEnabled()) return;
		if (!this.authenticated) return;
		this.showPanelNearBall();
	};

	focusMain = (path?: string): void => {
		this.focusMainWindow(path);
		this.dockPanel();
	};

	private focusMainDirectly(path?: string): void {
		const win = this.getMain();
		if (!win) return;
		if (win.isMinimized()) win.restore();
		win.show();
		win.focus();
		if (path) win.webContents.send('main:navigate', path);
	}

	getBallBounds = (): { x: number; y: number; width: number; height: number } => {
		const b = this.ball?.getBounds() ?? { x: 0, y: 0, width: BALL, height: BALL };
		return b;
	};

	moveBall = (x: number, y: number): void => {
		this.ball?.setPosition(Math.round(x), Math.round(y));
	};

	commitBallPosition = (): void => {
		const b = this.ball?.getBounds();
		if (b) settings.setFloating({ ballPosition: { x: b.x, y: b.y } });
	};

	getConfig = () => {
		const config = settings.getFloating();
		if (isDesktopAssistantFeatureEnabled()) return config;
		return { ...config, enabled: false };
	};

	setEnabled = (enabled: boolean): void => {
		if (!isDesktopAssistantFeatureEnabled()) {
			settings.setFloating({ enabled: false });
			this.stop();
			return;
		}
		settings.setFloating({ enabled });
		if (enabled) this.start();
		else this.stop();
	};

	setHotkey = (accel: string): void => {
		this.registerHotkey(accel);
	};

	registerHotkey(accel: string): void {
		globalShortcut.unregister(this.hotkey);
		if (!isDesktopAssistantFeatureEnabled()) {
			this.hotkey = accel;
			return;
		}
		const ok = globalShortcut.register(accel, this.togglePanel);
		if (ok) {
			this.hotkey = accel;
			settings.setFloating({ hotkey: accel });
		} else {
			// keep previous binding
			globalShortcut.register(this.hotkey, this.togglePanel);
		}
	}
}
