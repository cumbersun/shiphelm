/**
 * 当前用户与公开认证 API
 * GET  /api/user/me         — 获取当前登录用户信息（进入系统首个调用）
 * GET  /api/auth/providers  — 探测公开登录方式（GitHub OAuth / 本地登录）
 * POST /api/auth/login/local — 本地账号密码登录（需后端显式开启）
 * POST /api/auth/logout     — 登出当前会话
 */

import type { SsoUser } from '@/store/useCurrentUserStore';
import { isAuthRedirectResponse } from '@/utils/authRedirect';
import {
    type AuthProviders,
    mapLocalLoginError,
    parseAuthProviders,
    resolveGitHubLoginUrl,
} from './authHelpers';

export type { SsoUser, AuthProviders };

export interface LocalLoginResult {
    userId: string;
    username: string;
}

export interface NexusCLILoginTokenData {
    email: string;
    loginToken: string;
    expiresAt: number;
    ttlSeconds: number;
}

const BASE_URL = ((import.meta.env?.VITE_API_BASE_URL as string | undefined) ?? '').trim().replace(/\/+$/, '');
const FETCH_ME_TIMEOUT_MS = 10_000;
const AUTH_REQUEST_TIMEOUT_MS = 15_000;
const AUTH_REQUIRED_MESSAGE = '登录已过期，请重新登录';

function unauthorizedError(message = AUTH_REQUIRED_MESSAGE): Error & { status: number } {
    const err = new Error(message) as Error & { status: number };
    err.status = 401;
    return err;
}

function isJsonResponse(res: Response): boolean {
    const contentType = res.headers.get('content-type') ?? '';
    return /\bapplication\/json\b|\+json\b/i.test(contentType);
}

async function fetchWithTimeout(input: RequestInfo | URL, init: RequestInit, timeoutMs: number): Promise<Response> {
    const controller = new AbortController();
    const timer = window.setTimeout(() => controller.abort(), timeoutMs);
    try {
        return await fetch(input, { redirect: 'manual', ...init, signal: controller.signal });
    } finally {
        window.clearTimeout(timer);
    }
}

export async function fetchMe(): Promise<SsoUser> {
    const res = await fetchWithTimeout(`${BASE_URL}/api/user/me`, { credentials: 'include' }, FETCH_ME_TIMEOUT_MS);
    if (res.status === 401 || isAuthRedirectResponse(res)) {
        throw unauthorizedError();
    }
    if (!res.ok) {
        throw new Error(`fetchMe failed: ${res.status}`);
    }
    if (res.redirected || !isJsonResponse(res)) {
        throw unauthorizedError();
    }
    const json = await res.json() as { code: number; data?: SsoUser; message?: string };
    if (json.code !== 200 && json.code !== 201) {
        throw new Error(json.message ?? 'fetchMe error');
    }
    return json.data!;
}

/** 桌面端签发 Nexus CLI login token；后端 currentLifecycleUserRef 依赖 X-User-Id。 */
export async function createDesktopNexusCliLoginToken(userId: string): Promise<NexusCLILoginTokenData> {
    const res = await fetchWithTimeout(`${BASE_URL}/api/nexus/cli-login-token`, {
        method: 'POST',
        credentials: 'include',
        headers: {
            'X-User-Id': userId,
        },
    }, AUTH_REQUEST_TIMEOUT_MS);
    if (res.status === 401 || isAuthRedirectResponse(res)) {
        throw unauthorizedError();
    }
    if (!res.ok) {
        throw new Error(`createDesktopNexusCliLoginToken failed: ${res.status}`);
    }
    if (res.redirected || !isJsonResponse(res)) {
        throw unauthorizedError();
    }
    const json = await res.json() as { code: number; data?: NexusCLILoginTokenData; message?: string };
    if (json.code !== 200 && json.code !== 201) {
        throw new Error(json.message ?? 'createDesktopNexusCliLoginToken error');
    }
    if (!json.data?.loginToken) {
        throw new Error('createDesktopNexusCliLoginToken missing loginToken');
    }
    return json.data;
}

export async function logout(): Promise<void> {
    const res = await fetch(`${BASE_URL}/api/auth/logout`, {
        method: 'POST',
        credentials: 'include',
    });
    if (!res.ok) {
        throw new Error(`logout failed: ${res.status}`);
    }
}

export async function fetchAuthProviders(): Promise<AuthProviders> {
    const res = await fetchWithTimeout(`${BASE_URL}/api/auth/providers`, {
        credentials: 'include',
    }, FETCH_ME_TIMEOUT_MS);
    if (!res.ok) {
        const err = new Error(`获取登录配置失败 (${res.status})`) as Error & { status?: number };
        err.status = res.status;
        throw err;
    }
    if (!isJsonResponse(res)) {
        throw new Error('登录配置响应格式异常');
    }
    const json = await res.json() as { code?: number; data?: unknown; message?: string };
    if (json.code !== undefined && json.code !== 200 && json.code !== 201) {
        throw new Error(json.message ?? '获取登录配置失败');
    }
    return parseAuthProviders(json.data ?? json);
}

export function buildGitHubLoginUrl(providers: AuthProviders, redirectPath: string): string | null {
    return resolveGitHubLoginUrl(providers, redirectPath, window.location.origin, BASE_URL);
}

export async function loginLocal(username: string, password: string): Promise<LocalLoginResult> {
    let res: Response;
    try {
        res = await fetchWithTimeout(`${BASE_URL}/api/auth/login/local`, {
            method: 'POST',
            credentials: 'include',
            headers: {
                'Content-Type': 'application/json',
            },
            body: JSON.stringify({ username, password }),
        }, AUTH_REQUEST_TIMEOUT_MS);
    } catch {
        const err = new Error(mapLocalLoginError(0)) as Error & { status?: number };
        err.status = 0;
        throw err;
    }

    let serverMessage: string | undefined;
    let payload: { code?: number; data?: LocalLoginResult; message?: string } | null = null;
    if (isJsonResponse(res)) {
        try {
            payload = await res.json() as { code?: number; data?: LocalLoginResult; message?: string };
            serverMessage = payload?.message;
        } catch {
            payload = null;
        }
    }

    if (!res.ok) {
        const err = new Error(mapLocalLoginError(res.status, serverMessage)) as Error & { status?: number };
        err.status = res.status;
        throw err;
    }

    if (!payload || (payload.code !== undefined && payload.code !== 200 && payload.code !== 201) || !payload.data) {
        throw new Error(mapLocalLoginError(500, payload?.message));
    }

    return payload.data;
}
