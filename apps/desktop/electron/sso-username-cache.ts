export const SSO_REMEMBERED_USERNAME_COOKIE = 'sso_remembered_username';
export const SSO_REMEMBERED_USERNAME_URL = 'https://sso.gatexsecurity.com/';
export const SSO_REMEMBERED_USERNAME_STORAGE_KEY = 'sso_remembered_username';
export const SSO_LOGIN_ORIGIN = 'https://sso.gatexsecurity.com';

const REMEMBERED_USERNAME_TTL_SECONDS = 30 * 24 * 60 * 60;

export interface RememberedSsoUsernameCookie {
	url: string;
	name: string;
	value: string;
	path: string;
	secure: boolean;
	httpOnly: boolean;
	sameSite: 'lax';
	expirationDate: number;
}

interface SsoUsernameStorage {
	getItem(key: string): string | null;
	setItem(key: string, value: string): void;
	removeItem(key: string): void;
}

export function normalizeSsoUsername(username: string): string | null {
	const normalized = username.trim();
	if (
		!normalized
		|| normalized === 'local-demo'
		|| normalized.length > 256
		|| /[\u0000-\u001f\u007f]/.test(normalized)
	) {
		return null;
	}
	return normalized;
}

export function isCompanySsoLoginPage(rawUrl: string): boolean {
	try {
		const url = new URL(rawUrl);
		// The company SSO currently serves the login route as `/user/login/`, while
		// older redirects used `/user/login`. Accept both canonical forms.
		return url.origin === SSO_LOGIN_ORIGIN && /^\/user\/login\/?$/.test(url.pathname);
	} catch {
		return false;
	}
}

export function readRememberedSsoUsernameCookie(cookieHeader: string): string | null {
	for (const part of cookieHeader.split(';')) {
		const separator = part.indexOf('=');
		if (separator < 0 || part.slice(0, separator).trim() !== SSO_REMEMBERED_USERNAME_COOKIE) continue;
		try {
			return normalizeSsoUsername(decodeURIComponent(part.slice(separator + 1)));
		} catch {
			return null;
		}
	}
	return null;
}

/**
 * SSO 自己优先读 localStorage、其次才读 Cookie。桌面历史 profile 里可能残留
 * local-demo，因此必须在 SSO bundle 执行前用桌面持久值覆盖；没有持久值时清掉旧值。
 */
export function syncRememberedSsoUsernameStorage(
	storage: SsoUsernameStorage,
	rememberedUsername: string | null | undefined,
	cookieHeader: string,
): string | null {
	const username = normalizeSsoUsername(rememberedUsername ?? '')
		?? readRememberedSsoUsernameCookie(cookieHeader);
	if (username) {
		storage.setItem(SSO_REMEMBERED_USERNAME_STORAGE_KEY, username);
		return username;
	}
	storage.removeItem(SSO_REMEMBERED_USERNAME_STORAGE_KEY);
	return null;
}

/**
 * Build the same persistent username cookie used by the company SSO login page.
 * Only the username is cached; passwords and authentication tokens are never stored here.
 */
export function buildRememberedSsoUsernameCookie(
	username: string,
	nowSeconds = Math.floor(Date.now() / 1000),
): RememberedSsoUsernameCookie | null {
	const normalized = normalizeSsoUsername(username);
	if (!normalized) return null;

	return {
		url: SSO_REMEMBERED_USERNAME_URL,
		name: SSO_REMEMBERED_USERNAME_COOKIE,
		// The SSO page writes encodeURIComponent(username) and decodes it when restoring.
		value: encodeURIComponent(normalized),
		path: '/',
		secure: true,
		httpOnly: false,
		sameSite: 'lax',
		expirationDate: nowSeconds + REMEMBERED_USERNAME_TTL_SECONDS,
	};
}
