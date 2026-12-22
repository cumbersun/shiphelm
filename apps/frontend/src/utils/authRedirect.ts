export interface RedirectResponseLike {
    type?: string;
    redirected?: boolean;
    status?: number;
}

export const AUTH_REDIRECT_REFRESH_WINDOW_MS = 30_000;

/**
 * fetch 使用 redirect: 'manual' 时，跨域重定向会变成 status=0 的
 * opaqueredirect；同源或测试环境中的重定向也可能保留 3xx 状态码。
 */
export function isAuthRedirectStatus(status?: number): boolean {
    return status === 0 || (typeof status === 'number' && status >= 300 && status < 400);
}

export function isAuthRedirectResponse(response: RedirectResponseLike): boolean {
    return response.type === 'opaqueredirect'
        || response.redirected === true
        || isAuthRedirectStatus(response.status);
}

export function shouldRefreshAfterAuthRedirect(lastRefreshAt: number | undefined, now: number): boolean {
    return !Number.isFinite(lastRefreshAt)
        || now - (lastRefreshAt as number) >= AUTH_REDIRECT_REFRESH_WINDOW_MS;
}
