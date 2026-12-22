/**
 * 当前用户相关 API
 * GET /api/user/me     — 获取当前登录用户信息（进入系统首个调用）
 * POST /api/auth/login/sso — SSO 登录（在 useCurrentUserStore.login 中调用）
 */

import type { SsoUser } from '@/store/useCurrentUserStore';
import { isAuthRedirectResponse } from '@/utils/authRedirect';

export type { SsoUser };

export interface NexusCLILoginTokenData {
    email: string;
    loginToken: string;
    expiresAt: number;
    ttlSeconds: number;
}

const BASE_URL = (import.meta.env?.VITE_API_BASE_URL as string | undefined) ?? '';
const FETCH_ME_TIMEOUT_MS = 10_000;
const LOGIN_SSO_TIMEOUT_MS = 15_000;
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
    }, LOGIN_SSO_TIMEOUT_MS);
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

export async function loginSSO(): Promise<SsoUser> {
    const res = await fetchWithTimeout(`${BASE_URL}/api/auth/login/sso`, {
        method: 'POST',
        credentials: 'include',
    }, LOGIN_SSO_TIMEOUT_MS);
    if (res.status === 401 || isAuthRedirectResponse(res)) {
        throw unauthorizedError();
    }
    if (!res.ok) {
        throw new Error(`loginSSO failed: ${res.status}`);
    }
    if (res.redirected || !isJsonResponse(res)) {
        throw unauthorizedError();
    }
    const json = await res.json() as { code: number; data?: SsoUser; message?: string };
    if (json.code !== 200 && json.code !== 201) {
        throw new Error(json.message ?? 'SSO 登录失败');
    }
    return json.data!;
}
