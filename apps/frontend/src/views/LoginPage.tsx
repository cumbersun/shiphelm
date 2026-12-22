import { useEffect, useMemo, useState } from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { loginSSO, fetchMe } from '@/api/user';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { completeLoginRedirect, normalizeLoginRedirect } from './loginRedirect';

const DESKTOP_SSO_REDIRECT_KEY = 'aicp-desktop-sso-redirect-attempted-at';
const DESKTOP_SSO_REDIRECT_WINDOW_MS = 30_000;
const SSO_LANDING_URL =
    (import.meta.env.VITE_SSO_LANDING_URL as string | undefined) ?? 'https://sso.gatexsecurity.com/landing/';

async function resolveCurrentUser() {
    try {
        return await fetchMe();
    } catch (e: unknown) {
        if (!isSsoFetchError(e)) {
            throw e;
        }
        const refreshSsoAuth = window.aicpDesktop?.refreshSsoAuth;
        if (window.aicpDesktop?.isDesktop === true && refreshSsoAuth) {
            const res = await refreshSsoAuth();
            if (res.ok) {
                return fetchMe();
            }
            const err = new Error(res.message ?? getErrorMessage(e)) as Error & { status?: number };
            err.status = res.status ?? 401;
            throw err;
        }
        if (window.aicpDesktop?.isDesktop === true) {
            const err = new Error('当前桌面客户端版本过旧，请安装最新版后重试') as Error & { status?: number };
            err.status = 426;
            throw err;
        }
        await loginSSO();
        return fetchMe();
    }
}

function getErrorMessage(e: unknown): string {
    return e instanceof Error ? e.message : '登录状态恢复失败，请重试';
}

function isAuthRequiredError(e: unknown): boolean {
    return (e as Error & { status?: number })?.status === 401;
}

function isSsoFetchError(e: unknown): boolean {
    const message = getErrorMessage(e);
    return isAuthRequiredError(e) || (e instanceof TypeError) || /Network Error|Failed to fetch|Load failed|fetch failed/i.test(message);
}

function markDesktopSsoRedirectAttempt(): boolean {
    if (window.aicpDesktop?.isDesktop !== true) return false;
    const now = Date.now();
    const last = Number.parseInt(sessionStorage.getItem(DESKTOP_SSO_REDIRECT_KEY) ?? '', 10);
    if (Number.isFinite(last) && now - last < DESKTOP_SSO_REDIRECT_WINDOW_MS) {
        return false;
    }
    sessionStorage.setItem(DESKTOP_SSO_REDIRECT_KEY, String(now));
    return true;
}

function shouldEnterSsoByNavigation(): boolean {
    if (window.aicpDesktop?.isDesktop === true) {
        return markDesktopSsoRedirectAttempt();
    }
    return true;
}

function clearDesktopSsoRedirectAttempt(): void {
    sessionStorage.removeItem(DESKTOP_SSO_REDIRECT_KEY);
}

function enterSsoByNavigation(redirect: string): void {
    const target = normalizeLoginRedirect(redirect, window.location.origin);
    const targetUrl = new URL(target, window.location.origin).toString();
    const ssoUserLoginUrl = 'https://sso.gatexsecurity.com/user/login';
    const landingUrl = `${SSO_LANDING_URL}?originalUrl=${targetUrl}`;
    const finalUrl = `${ssoUserLoginUrl}?redirect=${encodeURIComponent(landingUrl)}`;
    window.location.replace(finalUrl);
}

export function LoginPage() {
    const navigate = useNavigate();
    const [searchParams] = useSearchParams();
    const setUser = useCurrentUserStore((s) => s.setUser);
    const [loading, setLoading] = useState(false);
    const [checkingSession, setCheckingSession] = useState(true);
    const [error, setError] = useState<string | null>(null);
    const redirect = useMemo(() => {
        const redirectRaw = searchParams.get('redirect') ?? '';
        // 防止 open redirect：只允许站内路径（以 / 开头且不以 // 开头）
        return normalizeLoginRedirect(redirectRaw, window.location.origin);
    }, [searchParams]);

    useEffect(() => {
        let cancelled = false;
        setCheckingSession(true);
        setError(null);
        resolveCurrentUser()
            .then((user) => {
                if (cancelled) return;
                clearDesktopSsoRedirectAttempt();
                setUser(user);
                completeLoginRedirect(redirect, navigate);
            })
            .catch((e: unknown) => {
                if (cancelled) return;
                if (isSsoFetchError(e) && shouldEnterSsoByNavigation()) {
                    enterSsoByNavigation(redirect);
                    return;
                }
                setError(getErrorMessage(e));
                setCheckingSession(false);
            });
        return () => {
            cancelled = true;
        };
    }, [navigate, redirect, setUser]);

    const handleLogin = async () => {
        setLoading(true);
        setError(null);
        try {
            const user = await resolveCurrentUser();
            clearDesktopSsoRedirectAttempt();
            setUser(user);
            completeLoginRedirect(redirect, navigate);
        } catch (e: unknown) {
            if (isSsoFetchError(e)) {
                sessionStorage.removeItem(DESKTOP_SSO_REDIRECT_KEY);
                if (shouldEnterSsoByNavigation()) {
                    enterSsoByNavigation(redirect);
                    return;
                }
            }
            setError(getErrorMessage(e));
        } finally {
            setLoading(false);
        }
    };

    if (checkingSession && !error) {
        return (
            <div className="flex min-h-screen items-center justify-center bg-[var(--app-bg)]">
                <span role="status" className="text-sm text-[var(--app-text-muted)]">正在进入…</span>
            </div>
        );
    }

    return (
        <div className="flex min-h-screen items-center justify-center bg-[var(--app-bg)]">
            <div className="mx-4 w-full max-w-sm rounded-2xl border border-solid border-[var(--app-border)] bg-[var(--app-surface)] p-8 shadow-lg">
                <div className="mb-6 text-center">
                    <h1 className="m-0 text-xl font-semibold leading-snug text-[var(--app-text)]">登录状态异常</h1>
                    <p className="mt-1 text-sm text-[var(--app-text-muted)]">未能自动恢复登录状态</p>
                </div>
                {error && (
                    <div role="alert" className="mb-4 rounded-lg bg-red-50 px-3 py-2 text-sm text-red-600 dark:bg-red-900/20 dark:text-red-400">
                        {error}
                    </div>
                )}
                <button
                    type="button"
                    className="w-full rounded-lg border-0 bg-blue-700 px-4 py-2 text-sm font-medium text-white enabled:hover:bg-blue-800 focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--app-accent)] disabled:cursor-not-allowed disabled:opacity-60"
                    aria-busy={checkingSession || loading}
                    disabled={checkingSession || loading}
                    onClick={handleLogin}
                >
                    {checkingSession || loading ? '正在进入…' : '重试'}
                </button>
            </div>
        </div>
    );
}
