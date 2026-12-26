/**
 * Pure authentication helper functions (no DOM / Vite env coupling) for unit testing and reuse.
 */

export interface AuthProviders {
    github: {
        enabled: boolean;
        loginUrl: string | null;
    };
    local: {
        enabled: boolean;
    };
    sso: {
        enabled: boolean;
    };
}

export const DEFAULT_GITHUB_LOGIN_PATH = '/api/auth/github/login';

function isRecord(value: unknown): value is Record<string, unknown> {
    return typeof value === 'object' && value !== null && !Array.isArray(value);
}

/**
 * Validates that a candidate path is a safe same-origin relative path (starts with `/`,
 * rejects protocol-relative `//`, backslashes, control chars, and cross-origin URLs).
 */
export function isSafeRelativeAuthPath(value: string, origin: string): boolean {
    if (!value || !value.startsWith('/') || value.startsWith('//') || /[\\\u0000-\u0020]/.test(value)) {
        return false;
    }
    try {
        const decoded = decodeURIComponent(value);
        if (decoded.startsWith('//') || /[\\\u0000-\u0020]/.test(decoded)) {
            return false;
        }
        const url = new URL(value, origin);
        return url.origin === origin;
    } catch {
        return false;
    }
}

/**
 * Defensively parses GET /api/auth/providers `data` payload into a normalized AuthProviders object.
 */
export function parseAuthProviders(payload: unknown): AuthProviders {
    const raw = isRecord(payload) ? payload : {};
    const githubRaw = isRecord(raw.github) ? raw.github : {};
    const localRaw = isRecord(raw.local) ? raw.local : {};
    const ssoRaw = isRecord(raw.sso) ? raw.sso : {};

    const githubEnabled = githubRaw.enabled === true;
    const rawLoginUrl = typeof githubRaw.login_url === 'string'
        ? githubRaw.login_url.trim()
        : (typeof githubRaw.loginUrl === 'string' ? githubRaw.loginUrl.trim() : '');

    return {
        github: {
            enabled: githubEnabled,
            loginUrl: githubEnabled && rawLoginUrl ? rawLoginUrl : null,
        },
        local: {
            enabled: localRaw.enabled === true,
        },
        sso: {
            enabled: ssoRaw.enabled === true,
        },
    };
}

/**
 * Builds the full-page navigation URL for GitHub OAuth login.
 * Rejects any unsafe/external login_url from providers and falls back to DEFAULT_GITHUB_LOGIN_PATH.
 */
export function resolveGitHubLoginUrl(
    providers: AuthProviders,
    redirectPath: string,
    origin: string,
    apiBaseUrl = '',
): string | null {
    if (!providers.github.enabled) {
        return null;
    }

    const candidate = providers.github.loginUrl ?? '';
    const safePath = isSafeRelativeAuthPath(candidate, origin)
        ? candidate
        : DEFAULT_GITHUB_LOGIN_PATH;

    const trimmedBase = apiBaseUrl.trim().replace(/\/+$/, '');
    const basePath = trimmedBase ? `${trimmedBase}${safePath}` : safePath;

    const safeRedirect = isSafeRelativeAuthPath(redirectPath, origin) ? redirectPath : '/';
    if (!safeRedirect || safeRedirect === '/') {
        return basePath;
    }

    const separator = basePath.includes('?') ? '&' : '?';
    return `${basePath}${separator}redirect=${encodeURIComponent(safeRedirect)}`;
}

/**
 * Maps HTTP status and optional backend message from POST /api/auth/login/local to safe user-facing text.
 */
export function mapLocalLoginError(status: number, serverMessage?: string): string {
    const normalizedMsg = (serverMessage ?? '').toLowerCase();

    if (status === 400) {
        return '请输入用户名和密码';
    }
    if (status === 401) {
        return '用户名或密码错误';
    }
    if (status === 403) {
        if (normalizedMsg.includes('disabled')) {
            return '当前环境未开启本地账号登录';
        }
        if (normalizedMsg.includes('unavailable') || normalizedMsg.includes('inactive')) {
            return '当前账号不可用，请联系管理员';
        }
        return '无法使用本地账号登录';
    }
    if (status === 429) {
        return '登录失败次数过多，请稍后再试';
    }
    if (status >= 500) {
        return '登录服务暂时不可用，请稍后重试';
    }
    return '网络异常，无法完成登录，请稍后重试';
}

/**
 * Maps OAuth callback `?error=` query parameter to a fixed safe user-facing message
 * without reflecting untrusted query strings into the DOM.
 */
export function resolveOAuthCallbackError(errorParam: string | null | undefined): string | null {
    const code = (errorParam ?? '').trim().toLowerCase();
    if (!code) {
        return null;
    }
    switch (code) {
        case 'access_denied':
            return '已取消 GitHub 授权登录，请重试';
        case 'invalid_state':
        case 'state_expired':
            return 'GitHub 登录状态已失效，请重新发起登录';
        case 'account_unavailable':
            return '当前账号不可用，请联系管理员';
        default:
            return 'GitHub 登录失败，请重试';
    }
}
