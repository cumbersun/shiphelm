import { app } from 'electron';
import { existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { isRequestHeaderProfile, type RequestHeaderProfile } from './request-header-profiles';

export interface FloatingConfig {
	enabled: boolean;
	hotkey: string;
	hideOnFullscreen: boolean;
	ballPosition: { x: number; y: number } | null;
	panelSize: { width: number; height: number } | null;
}

interface SettingsMigrations {
	/** 一次：默认关闭常驻悬浮球；之后用户手动开关不再被覆盖。 */
	floatingDefaultOff_v1?: boolean;
}

interface Settings {
	window: { width: number; height: number; x?: number; y?: number } | null;
	floating: FloatingConfig;
	migrations: SettingsMigrations;
	requestHeaderProfile: RequestHeaderProfile;
	rememberedSsoUsername: string | null;
}

const DEFAULTS: Settings = {
	window: null,
	floating: {
		// 登录后不再默认常驻悬浮球；用户可在侧栏「桌面助手」打开。
		enabled: false,
		hotkey: 'CommandOrControl+Shift+K',
		hideOnFullscreen: true,
		ballPosition: null,
		panelSize: null,
	},
	migrations: {},
	requestHeaderProfile: 'default',
	rememberedSsoUsername: null,
};

function file(): string {
	return join(app.getPath('userData'), 'settings.json');
}

let cache: Settings | null = null;

function applyMigrations(s: Settings): Settings {
	if (s.migrations.floatingDefaultOff_v1) return s;
	return {
		...s,
		floating: { ...s.floating, enabled: false },
		migrations: { ...s.migrations, floatingDefaultOff_v1: true },
	};
}

function read(): Settings {
	if (cache) return cache;
	let next: Settings;
	try {
		const raw = JSON.parse(readFileSync(file(), 'utf-8')) as Partial<Settings>;
		next = {
			...DEFAULTS,
			...raw,
			floating: { ...DEFAULTS.floating, ...(raw.floating ?? {}) },
			migrations: { ...DEFAULTS.migrations, ...(raw.migrations ?? {}) },
			requestHeaderProfile: isRequestHeaderProfile(raw.requestHeaderProfile)
				? raw.requestHeaderProfile
				: DEFAULTS.requestHeaderProfile,
		};
	} catch {
		next = {
			...DEFAULTS,
			floating: { ...DEFAULTS.floating },
			migrations: { ...DEFAULTS.migrations },
		};
	}
	const migrated = applyMigrations(next);
	// 首次读入或需迁移时写回，保证 migration 标记落盘，避免反复强制 enabled=false。
	if (!next.migrations.floatingDefaultOff_v1) {
		write(migrated);
	} else {
		cache = migrated;
	}
	return cache!;
}

function write(s: Settings): void {
	cache = s;
	try {
		const p = file();
		if (!existsSync(dirname(p))) mkdirSync(dirname(p), { recursive: true });
		writeFileSync(p, JSON.stringify(s, null, 2), 'utf-8');
	} catch {
		/* best-effort */
	}
}

export const settings = {
	getWindow: () => read().window,
	setWindow: (w: Settings['window']) => write({ ...read(), window: w }),
	getFloating: () => read().floating,
	setFloating: (patch: Partial<FloatingConfig>) =>
		write({ ...read(), floating: { ...read().floating, ...patch } }),
	getRequestHeaderProfile: () => read().requestHeaderProfile,
	setRequestHeaderProfile: (requestHeaderProfile: RequestHeaderProfile) =>
		write({ ...read(), requestHeaderProfile }),
	getRememberedSsoUsername: () => read().rememberedSsoUsername,
	setRememberedSsoUsername: (rememberedSsoUsername: string) =>
		write({ ...read(), rememberedSsoUsername }),
};
