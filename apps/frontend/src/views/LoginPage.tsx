import { type FormEvent, useCallback, useEffect, useMemo, useState } from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';
import {
    type AuthProviders,
    buildGitHubLoginUrl,
    fetchAuthProviders,
    fetchMe,
    loginLocal,
} from '@/api/user';
import { resolveOAuthCallbackError } from '@/api/authHelpers';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { completeLoginRedirect, normalizeLoginRedirect } from './loginRedirect';

type LoginViewMode = 'checking' | 'login' | 'recovery';

function getErrorMessage(e: unknown, fallback = '登录状态恢复失败，请重试'): string {
    return e instanceof Error && e.message ? e.message : fallback;
}

function isAuthRequiredError(e: unknown): boolean {
    return (e as Error & { status?: number })?.status === 401;
}

export function LoginPage() {
    const navigate = useNavigate();
    const [searchParams] = useSearchParams();
    const setUser = useCurrentUserStore((s) => s.setUser);

    const [mode, setMode] = useState<LoginViewMode>('checking');
    const [providers, setProviders] = useState<AuthProviders | null>(null);
    const [recoveryError, setRecoveryError] = useState<string | null>(null);
    const [retrying, setRetrying] = useState(false);

    const [username, setUsername] = useState('');
    const [password, setPassword] = useState('');
    const [submittingLocal, setSubmittingLocal] = useState(false);
    const [formError, setFormError] = useState<string | null>(null);

    const redirect = useMemo(() => {
        const redirectRaw = searchParams.get('redirect') ?? '';
        // 防止 open redirect：只允许站内路径（以 / 开头且不以 // 开头）
        return normalizeLoginRedirect(redirectRaw, window.location.origin);
    }, [searchParams]);

    const callbackError = useMemo(
        () => resolveOAuthCallbackError(searchParams.get('error')),
        [searchParams],
    );

    const bootstrapLogin = useCallback(async (isCancelled: () => boolean) => {
        setRecoveryError(null);
        try {
            const user = await fetchMe();
            if (isCancelled()) return;
            setUser(user);
            completeLoginRedirect(redirect, navigate);
            return;
        } catch (e: unknown) {
            if (isCancelled()) return;
            if (!isAuthRequiredError(e)) {
                setRecoveryError(getErrorMessage(e));
                setMode('recovery');
                return;
            }
        }

        try {
            const detected = await fetchAuthProviders();
            if (isCancelled()) return;
            setProviders(detected);
            setMode('login');
        } catch (e: unknown) {
            if (isCancelled()) return;
            setRecoveryError(getErrorMessage(e, '无法加载登录方式，请稍后重试'));
            setMode('recovery');
        }
    }, [navigate, redirect, setUser]);

    useEffect(() => {
        let cancelled = false;
        setMode('checking');
        void bootstrapLogin(() => cancelled);
        return () => {
            cancelled = true;
        };
    }, [bootstrapLogin]);

    const handleRetry = async () => {
        setRetrying(true);
        try {
            await bootstrapLogin(() => false);
        } finally {
            setRetrying(false);
        }
    };

    const githubLoginUrl = useMemo(() => {
        if (!providers) return null;
        return buildGitHubLoginUrl(providers, redirect);
    }, [providers, redirect]);

    const handleGitHubLogin = () => {
        if (!githubLoginUrl) return;
        window.location.assign(githubLoginUrl);
    };

    const handleLocalSubmit = async (event: FormEvent<HTMLFormElement>) => {
        event.preventDefault();
        const trimmedUsername = username.trim();
        if (!trimmedUsername || !password) {
            setFormError('请输入用户名和密码');
            return;
        }

        setSubmittingLocal(true);
        setFormError(null);
        try {
            await loginLocal(trimmedUsername, password);
            const user = await fetchMe();
            setUser(user);
            completeLoginRedirect(redirect, navigate);
        } catch (e: unknown) {
            setFormError(getErrorMessage(e, '登录失败，请稍后重试'));
        } finally {
            setSubmittingLocal(false);
        }
    };

    if (mode === 'checking') {
        return (
            <div className="flex min-h-screen items-center justify-center bg-[var(--app-bg)]">
                <span role="status" className="text-sm text-[var(--app-text-muted)]">正在进入…</span>
            </div>
        );
    }

    if (mode === 'recovery') {
        return (
            <div className="flex min-h-screen items-center justify-center bg-[var(--app-bg)]">
                <div className="mx-4 w-full max-w-sm rounded-2xl border border-solid border-[var(--app-border)] bg-[var(--app-surface)] p-8 shadow-lg">
                    <div className="mb-6 text-center">
                        <h1 className="m-0 text-xl font-semibold leading-snug text-[var(--app-text)]">登录状态异常</h1>
                        <p className="mt-1 text-sm text-[var(--app-text-muted)]">未能自动恢复登录状态</p>
                    </div>
                    {recoveryError && (
                        <div role="alert" className="mb-4 rounded-lg bg-red-50 px-3 py-2 text-sm text-red-600 dark:bg-red-900/20 dark:text-red-400">
                            {recoveryError}
                        </div>
                    )}
                    <button
                        type="button"
                        className="w-full rounded-lg border-0 bg-blue-700 px-4 py-2 text-sm font-medium text-white enabled:hover:bg-blue-800 focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--app-accent)] disabled:cursor-not-allowed disabled:opacity-60"
                        aria-busy={retrying}
                        disabled={retrying}
                        onClick={handleRetry}
                    >
                        {retrying ? '正在进入…' : '重试'}
                    </button>
                </div>
            </div>
        );
    }

    const githubEnabled = Boolean(providers?.github.enabled && githubLoginUrl);
    const localEnabled = Boolean(providers?.local.enabled);
    const hasAnyPublicProvider = githubEnabled || localEnabled;
    const activeError = formError ?? callbackError;

    return (
        <div className="flex min-h-screen items-center justify-center bg-[var(--app-bg)] px-4 py-10">
            <div className="w-full max-w-sm rounded-2xl border border-solid border-[var(--app-border)] bg-[var(--app-surface)] p-8 shadow-lg">
                <div className="mb-6 text-center">
                    <h1 className="m-0 text-2xl font-semibold leading-snug text-[var(--app-text)]">ShipHelm</h1>
                    <p className="mt-1 text-sm text-[var(--app-text-muted)]">登录到 ShipHelm 工作台</p>
                </div>

                {activeError && (
                    <div
                        role="alert"
                        className="mb-4 rounded-lg bg-red-50 px-3 py-2 text-sm text-red-600 dark:bg-red-900/20 dark:text-red-400"
                    >
                        {activeError}
                    </div>
                )}

                {githubEnabled && (
                    <button
                        type="button"
                        onClick={handleGitHubLogin}
                        disabled={submittingLocal}
                        className="flex w-full items-center justify-center gap-2 rounded-lg border border-solid border-[var(--app-border)] bg-[#24292f] px-4 py-2.5 text-sm font-medium text-white transition-colors hover:bg-[#1b1f23] focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--app-accent)] disabled:cursor-not-allowed disabled:opacity-60 dark:bg-[#f0f6fc] dark:text-[#1f2328] dark:hover:bg-[#d8dee4]"
                    >
                        <svg aria-hidden="true" className="h-4 w-4 fill-current" viewBox="0 0 16 16">
                            <path d="M8 0C3.58 0 0 3.58 0 8c0 3.54 2.29 6.53 5.47 7.59.4.07.55-.17.55-.38 0-.19-.01-.82-.01-1.49-2.01.37-2.53-.49-2.69-.94-.09-.23-.48-.94-.82-1.13-.28-.15-.68-.52-.01-.53.63-.01 1.08.58 1.23.82.72 1.21 1.87.87 2.33.66.07-.52.28-.87.51-1.07-1.78-.2-3.64-.89-3.64-3.95 0-.87.31-1.59.82-2.15-.08-.2-.36-1.02.08-2.12 0 0 .67-.21 2.2.82.64-.18 1.32-.27 2-.27.68 0 1.36.09 2 .27 1.53-1.04 2.2-.82 2.2-.82.44 1.1.16 1.92.08 2.12.51.56.82 1.27.82 2.15 0 3.07-1.87 3.75-3.65 3.95.29.25.54.73.54 1.48 0 1.07-.01 1.93-.01 2.2 0 .21.15.46.55.38A8.013 8.013 0 0016 8c0-4.42-3.58-8-8-8z" />
                        </svg>
                        <span>Sign in with GitHub</span>
                    </button>
                )}

                {githubEnabled && localEnabled && (
                    <div className="my-5 flex items-center gap-3 text-xs text-[var(--app-text-muted)]">
                        <div className="h-px flex-1 bg-[var(--app-border)]" />
                        <span>或使用本地账号登录</span>
                        <div className="h-px flex-1 bg-[var(--app-border)]" />
                    </div>
                )}

                {localEnabled && (
                    <form onSubmit={handleLocalSubmit} className="space-y-4" noValidate>
                        <div>
                            <label
                                htmlFor="shiphelm-login-username"
                                className="mb-1.5 block text-sm font-medium text-[var(--app-text)]"
                            >
                                用户名
                            </label>
                            <input
                                id="shiphelm-login-username"
                                name="username"
                                type="text"
                                autoComplete="username"
                                required
                                value={username}
                                onChange={(e) => setUsername(e.target.value)}
                                disabled={submittingLocal}
                                placeholder="请输入用户名"
                                className="w-full rounded-lg border border-solid border-[var(--app-border)] bg-[var(--app-bg)] px-3 py-2 text-sm text-[var(--app-text)] outline-none transition-colors focus:border-[var(--app-accent)] disabled:cursor-not-allowed disabled:opacity-60"
                            />
                        </div>
                        <div>
                            <label
                                htmlFor="shiphelm-login-password"
                                className="mb-1.5 block text-sm font-medium text-[var(--app-text)]"
                            >
                                密码
                            </label>
                            <input
                                id="shiphelm-login-password"
                                name="password"
                                type="password"
                                autoComplete="current-password"
                                required
                                value={password}
                                onChange={(e) => setPassword(e.target.value)}
                                disabled={submittingLocal}
                                placeholder="请输入密码"
                                className="w-full rounded-lg border border-solid border-[var(--app-border)] bg-[var(--app-bg)] px-3 py-2 text-sm text-[var(--app-text)] outline-none transition-colors focus:border-[var(--app-accent)] disabled:cursor-not-allowed disabled:opacity-60"
                            />
                        </div>
                        <button
                            type="submit"
                            aria-busy={submittingLocal}
                            disabled={submittingLocal}
                            className="w-full rounded-lg border-0 bg-blue-700 px-4 py-2.5 text-sm font-medium text-white transition-colors enabled:hover:bg-blue-800 focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--app-accent)] disabled:cursor-not-allowed disabled:opacity-60"
                        >
                            {submittingLocal ? '正在登录…' : '登录'}
                        </button>
                    </form>
                )}

                {!hasAnyPublicProvider && (
                    <div className="space-y-4 text-center">
                        <p className="m-0 rounded-lg bg-[var(--app-bg)] px-3 py-3 text-sm text-[var(--app-text-muted)]">
                            当前未启用可用的公开登录方式，请联系管理员配置 GitHub OAuth 或本地登录。
                        </p>
                        <button
                            type="button"
                            onClick={handleRetry}
                            disabled={retrying}
                            aria-busy={retrying}
                            className="w-full rounded-lg border border-solid border-[var(--app-border)] bg-transparent px-4 py-2 text-sm font-medium text-[var(--app-text)] transition-colors hover:bg-[var(--app-bg)] focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--app-accent)] disabled:cursor-not-allowed disabled:opacity-60"
                        >
                            {retrying ? '正在检测…' : '重新检测'}
                        </button>
                    </div>
                )}
            </div>
        </div>
    );
}
