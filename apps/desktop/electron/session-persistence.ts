import { session } from 'electron';
import { BUILD } from './build-info';
import { createLogger } from './logger';
import { buildRememberedSsoUsernameCookie, normalizeSsoUsername } from './sso-username-cache';
import { settings } from './settings';

const log = createLogger('session-persistence');

// 把「应用网关域」里的 session-only cookie 改写为持久 cookie（默认 16 小时）。
//
// 背景：Chromium 默认把没带 Expires/Max-Age 的 cookie 视作 session-only —— 进程退出即丢。
// 桌面端表现就是「每次启动都要重新走 SSO」。浏览器靠「上次会话恢复」掩盖了这一点，
// Electron 没这个机制，必须手动持久化。
//
// 关键边界（与 pilot 的差异）：aicp 测试环境的应用本身就在 gate-codriver-test.gatexsecurity.com 上，
// SSO/CAS IdP 也在 gatexsecurity.com 之下。因此**绝不能按父域宽匹配持久化所有 cookie**——否则会把
// IdP 的一批故意 session-only 的状态 cookie（JSESSIONID / TGC / SimpleSAML* / _csrf 等）一并持久化，
// 二次登录时 IdP 服务端拿到一份已被消费/过期的 state cookie，表现为：
//   - GET /saml/.../SingleSignOnService → 400 Bad Request
//   - 或 /cas/clientredirect ↔ /saml/.../SingleSignOnService ↔ /cas/login 的 302 无限循环
//
// 所以这里采用**认证/网关会话 cookie 名称 + 应用域归属**双重约束：
//   1) 只处理后端认证 cookie（默认 aicp_token）和 SSO 网关登录态 cookie（GATEXSSO / GATEXSSO-USER）；
//   2) cookie.domain 必须是应用 host 本身，或应用 host 的父域。
// 这样可以支持后端 `CookieDomain: gatexsecurity.com`，也能让 SSO 网关在下次启动时放行应用入口，
// 又不会把 IdP 临时状态 cookie 持久化。
//
// 白名单来源：构建期注入的 BUILD.webUrl / BUILD.apiBase 的 hostname（自动跟随 test/prod 环境），
// 外加可选 env AICP_SSO_PERSIST_HOSTS（逗号分隔）兜底。
//
// 开关 / TTL 由 env 控制：
//   AICP_SSO_PERSIST=off         → 关闭整个机制（恢复每次启动走 SSO）
//   AICP_SSO_PERSIST_SECONDS=N   → 改默认 16 小时
//   AICP_SSO_PERSIST_HOURS=N     → 改默认 16 小时
//   AICP_SSO_PERSIST_DAYS=N      → 兼容旧配置
//   AICP_SSO_PERSIST_HOSTS=a,b   → 追加可持久化 host
//   AICP_SSO_COOKIE_NAMES=a,b    → 认证/网关 cookie 名称，默认 aicp_token / aicp_token_test / GATEXSSO*
//   AICP_SSO_CLEAR_COOKIE_NAMES=a,b → 退出登录时额外清理的公司 SSO cookie 名称
const DEFAULT_TTL_SECONDS = 16 * 60 * 60;
const DEFAULT_AUTH_COOKIE_NAMES = [
	'aicp_token',
	'aicp_token_test',
	'GATEXSSO',
	'GATEXSSO-USER',
];
const DEFAULT_CLEAR_COOKIE_NAMES = [
	...DEFAULT_AUTH_COOKIE_NAMES,
	'TGC',
	'JSESSIONID',
	'SESSION',
	'SimpleSAMLSessionID',
	'SimpleSAMLAuthToken',
];

function appHosts(): string[] {
	const hosts = new Set<string>();
	for (const raw of [BUILD.webUrl, BUILD.apiBase]) {
		if (!raw) continue;
		try {
			const h = new URL(raw).hostname;
			if (h && h !== '127.0.0.1' && h !== 'localhost') hosts.add(h.toLowerCase());
		} catch {
			/* 非法 URL 忽略 */
		}
	}
	for (const extra of (process.env.AICP_SSO_PERSIST_HOSTS ?? '').split(',')) {
		const h = extra.trim().toLowerCase();
		if (h) hosts.add(h.replace(/^\./, ''));
	}
	return [...hosts];
}

function authCookieNames(): string[] {
	const names = new Set<string>(DEFAULT_AUTH_COOKIE_NAMES);
	for (const extra of (process.env.AICP_SSO_COOKIE_NAMES ?? '').split(',')) {
		const name = extra.trim();
		if (name) names.add(name);
	}
	return [...names];
}

function clearCookieNames(): string[] {
	const names = new Set<string>(DEFAULT_CLEAR_COOKIE_NAMES);
	for (const extra of (process.env.AICP_SSO_CLEAR_COOKIE_NAMES ?? '').split(',')) {
		const name = extra.trim();
		if (name) names.add(name);
	}
	for (const name of authCookieNames()) {
		names.add(name);
	}
	return [...names];
}

function normalizeCookieDomain(domain: string): string {
	return domain.replace(/^\./, '').toLowerCase();
}

// 只允许应用 host 本身或其父域。例：应用 host 为 gate-codriver-test.gatexsecurity.com 时，
// gate-codriver-test.gatexsecurity.com 与 gatexsecurity.com 都允许，sso.gatexsecurity.com 不允许。
function isDomainForAppHost(domain: string, hosts: string[]): boolean {
	const cookieHost = normalizeCookieDomain(domain);
	return hosts.some((host) => host === cookieHost || host.endsWith(`.${cookieHost}`));
}

function hostForCookieDomain(domain: string, hosts: string[]): string {
	const cookieHost = normalizeCookieDomain(domain);
	return hosts.find((host) => host === cookieHost || host.endsWith(`.${cookieHost}`)) ?? cookieHost;
}

function urlForCookie(cookie: Pick<Electron.Cookie, 'domain' | 'path' | 'secure'>, hosts: string[]): string {
	const host = hostForCookieDomain(cookie.domain ?? '', hosts);
	const isLocal = host === '127.0.0.1' || host === 'localhost';
	const protocol = isLocal && !cookie.secure ? 'http' : 'https';
	return `${protocol}://${host}${cookie.path || '/'}`;
}

function isPersistableAuthCookie(cookie: Electron.Cookie, hosts: string[], cookieNames: string[]): boolean {
	return cookieNames.includes(cookie.name) && !!cookie.domain && isDomainForAppHost(cookie.domain, hosts);
}

function ttlSeconds(): number {
	const seconds = Number.parseInt(process.env.AICP_SSO_PERSIST_SECONDS ?? '', 10);
	if (Number.isFinite(seconds) && seconds > 0) return seconds;
	const hours = Number.parseInt(process.env.AICP_SSO_PERSIST_HOURS ?? '', 10);
	if (Number.isFinite(hours) && hours > 0) return hours * 3600;
	const days = Number.parseInt(process.env.AICP_SSO_PERSIST_DAYS ?? '', 10);
	if (Number.isFinite(days) && days > 0) return days * 86400;
	return DEFAULT_TTL_SECONDS;
}

/**
 * 用户主动退出登录：清掉当前桌面客户端 cookie jar 里的 app token + 公司 SSO 相关 cookie。
 * Electron userData 已按产品隔离，这里可以清理所有匹配名称的 cookie，避免 GATEXSSO 仍在导致自动登录回来。
 */
export async function clearAppSessionCookies(): Promise<{ removed: number }> {
	const hosts = appHosts();
	const cookieNames = clearCookieNames();
	const jar = session.defaultSession.cookies;
	let all: Electron.Cookie[];
	try {
		all = await jar.get({});
	} catch (err) {
		log.warn('cookies.get failed during clear', err);
		return { removed: 0 };
	}
	const targets = all.filter((c) => cookieNames.includes(c.name));
	for (const c of targets) {
		const url = urlForCookie(c, hosts);
		try {
			await jar.remove(url, c.name);
		} catch (err) {
			log.warn('clear cookie failed', c.name, c.domain, err);
		}
	}
	await jar.flushStore();
	log.info('cleared app session cookies', targets.length);
	return { removed: targets.length };
}

async function persistAuthCookie(cookie: Electron.Cookie, expirationDate: number, hosts: string[]): Promise<void> {
	const url = urlForCookie(cookie, hosts);
	await session.defaultSession.cookies.set({
		url,
		name: cookie.name,
		value: cookie.value,
		domain: cookie.domain,
		path: cookie.path,
		secure: cookie.secure,
		httpOnly: cookie.httpOnly,
		sameSite: cookie.sameSite,
		expirationDate,
	});
	await session.defaultSession.cookies.flushStore();
}

async function persistOrFlushAuthCookie(cookie: Electron.Cookie, ttl: number, hosts: string[]): Promise<'persisted' | 'flushed'> {
	const desiredExpiration = Math.floor(Date.now() / 1000) + ttl;
	const needsRefresh =
		cookie.session === true || !cookie.expirationDate || Math.abs(cookie.expirationDate - desiredExpiration) > 60;
	if (needsRefresh) {
		await persistAuthCookie(cookie, desiredExpiration, hosts);
		return 'persisted';
	}
	await session.defaultSession.cookies.flushStore();
	return 'flushed';
}

export async function persistCurrentAuthCookies(): Promise<{ matched: number; persisted: number; flushed: number }> {
	const hosts = appHosts();
	if (hosts.length === 0) {
		return { matched: 0, persisted: 0, flushed: 0 };
	}
	const ttl = ttlSeconds();
	const jar = session.defaultSession.cookies;
	const cookieNames = authCookieNames();
	const existing = await jar.get({});
	let persisted = 0;
	let flushed = 0;
	const targets = existing.filter((cookie) => isPersistableAuthCookie(cookie, hosts, cookieNames));
	for (const cookie of targets) {
		try {
			const action = await persistOrFlushAuthCookie(cookie, ttl, hosts);
			if (action === 'persisted') persisted += 1;
			else flushed += 1;
		} catch (err) {
			log.warn('persist current auth cookie failed', cookie.name, cookie.domain, err);
		}
	}
	log.info('persisted current auth cookies', { matched: targets.length, persisted, flushed });
	return { matched: targets.length, persisted, flushed };
}

/**
 * 登录成功后把已认证用户名写入企业 SSO 使用的 30 天 Cookie。
 * 退出登录只清认证 Cookie，不清这个偏好 Cookie，因此下次登录仍会自动回填账号。
 */
export async function persistRememberedSsoUsername(username: string): Promise<boolean> {
	const normalized = normalizeSsoUsername(username);
	if (!normalized) return false;
	const cookie = buildRememberedSsoUsernameCookie(normalized);
	if (!cookie) return false;

	// settings 是 preload 在 SSO 页面脚本执行前使用的同步数据源；先同步落盘，
	// 即使用户提交后立即跳转，也不会丢失本次输入。
	settings.setRememberedSsoUsername(normalized);
	await session.defaultSession.cookies.set(cookie);
	await session.defaultSession.cookies.flushStore();
	log.info('persisted remembered SSO username');
	return true;
}

/**
 * 安装 SSO cookie 持久化监听。
 *
 * 必须在主窗 loadURL(应用域) 触发首屏 SSO 跳转**之前**调用并 await：保证监听器在网关开始
 * Set-Cookie 之前就位，第一次登录下发的会话 cookie 就能被立即改写为持久 cookie。
 */
export async function installSessionPersistence(): Promise<void> {
	if ((process.env.AICP_SSO_PERSIST ?? '').toLowerCase() === 'off') {
		log.info('disabled by env');
		return;
	}
	const hosts = appHosts();
	if (hosts.length === 0) {
		// 本地 dev（127.0.0.1 vite，无 SSO）走到这里——没有可持久化的远端应用域，直接跳过。
		log.info('no remote app host (local/dev); skip');
		return;
	}
	const ttl = ttlSeconds();
	const jar = session.defaultSession.cookies;
	const cookieNames = authCookieNames();

	try {
		const existing = await jar.get({});
		for (const cookie of existing) {
			if (!isPersistableAuthCookie(cookie, hosts, cookieNames)) continue;
			void persistOrFlushAuthCookie(cookie, ttl, hosts)
				.then((action) => log.info(`${action} existing auth cookie`, cookie.name, cookie.domain))
				.catch((err) => log.warn('persist existing auth cookie failed', cookie.name, cookie.domain, err));
		}
	} catch (err) {
		log.warn('cookies.get failed during install', err);
	}

	jar.on('changed', (_e, cookie, _cause, removed) => {
		if (removed) return;
		if (!isPersistableAuthCookie(cookie, hosts, cookieNames)) return;

		void persistOrFlushAuthCookie(cookie, ttl, hosts)
			.then((action) => log.info(`${action} auth cookie`, cookie.name, cookie.domain))
			.catch((err) => log.warn('persist failed', cookie.name, cookie.domain, err));
	});

	log.info('installed', { hosts, cookieNames, ttlHours: ttl / 3600 });
}
