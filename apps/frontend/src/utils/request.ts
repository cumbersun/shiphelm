import axios from 'axios';
import { appMessage } from './appMessage';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { extractApiErrorMessage } from '@/utils/apiErrorMessage';
import { markErrorToastShown } from '@/utils/errorToast';
import {
    isAuthRedirectStatus,
    shouldRefreshAfterAuthRedirect,
} from '@/utils/authRedirect';
import { createRuntimeUuid } from '@/utils/runtimeUuid';

declare module 'axios' {
    export interface AxiosRequestConfig {
        /** 为 true 时不弹出全局 error toast，由调用方自行处理 */
        skipErrorToast?: boolean;
        /** 为 true 时 401/鉴权重定向不触发全局登出与跳转登录，由调用方自行降级展示 */
        skipAuthRedirect?: boolean;
    }
}

/** API 基址由 Vite 环境变量提供，开发/预发/生产保持一致。 */
const baseURL = import.meta.env?.VITE_API_BASE_URL ?? '';

export const request = axios.create({
    baseURL,
    timeout: 30_000,
    headers: {
        'Content-Type': 'application/json',
    },
    // MSW service worker 只能拦截 fetch 请求；使用 fetch 适配器确保 MSW 可正常 mock
    adapter: 'fetch',
    // 阻止浏览器自动跟随 API 的 SSO 302；否则跨域 landing 只会暴露为 CORS/Network Error。
    fetchOptions: {
        redirect: 'manual',
    },
});

request.interceptors.request.use((config) => {
    // Only inject current user's ID if caller hasn't explicitly set a different one
    if (!config.headers['X-User-Id']) {
        const userId = useCurrentUserStore.getState().user?.userId;
        if (userId) {
            config.headers['X-User-Id'] = userId;
        }
    }
    const method = (config.method ?? 'get').toUpperCase();
    if (method === 'POST' || method === 'PUT' || method === 'PATCH' || method === 'DELETE') {
        const headers = config.headers;
        if (!headers['Idempotency-Key'] && !headers['idempotency-key']) {
            headers['Idempotency-Key'] = createRuntimeUuid();
        }
    }
    return config;
});

/** 防止多个并发请求同时鉴权失败时触发多次跳转 */
let redirectingAuthFailure = false;
let refreshingAuthRedirect = false;
const AUTH_REDIRECT_REFRESH_KEY = 'aicp-auth-redirect-refreshed-at';

/**
 * 后端的字符串错误码（如 CREDENTIAL_NAME_DUPLICATED）挂在 error 上，
 * 调用方需要按 code 做字段级提示时才有依据；只读 message 没法区分错误类型。
 */
export type ApiRequestError = Error & {
    apiCode?: string;
    executionCode?: string;
    httpStatus?: number;
    status?: number;
    fieldErrors?: Record<string, string>;
    apiData?: unknown;
};

function createRequestError(messageText: string, toastShown: boolean, apiCode?: unknown, status?: number, details?: unknown, apiData?: unknown, httpStatus?: number) {
    const error: ApiRequestError = new Error(messageText || '请求失败');
    if ((typeof apiCode === 'string' && apiCode) || typeof apiCode === 'number') error.apiCode = String(apiCode);
    if (status !== undefined) error.status = status;
    error.httpStatus = httpStatus ?? status;
    if (details && typeof details === 'object') {
        const detail = details as { error_code?: unknown; fieldErrors?: unknown };
        if (typeof detail.error_code === 'string') error.executionCode = detail.error_code;
        const fields = detail.fieldErrors;
        if (fields && typeof fields === 'object' && !Array.isArray(fields)) {
            error.fieldErrors = Object.fromEntries(Object.entries(fields).filter((entry): entry is [string, string] => typeof entry[1] === 'string'));
        }
    }
    if (apiData !== undefined) error.apiData = apiData;
    return toastShown ? markErrorToastShown(error) : error;
}

/** 取后端返回的字符串错误码；拿不到时返回空串。 */
export function getApiErrorCode(error: unknown): string {
    if (error instanceof Error) {
        const code = (error as ApiRequestError).apiCode;
        if (typeof code === 'string') return code;
    }
    return '';
}

function redirectToLogin() {
    if (redirectingAuthFailure) return;
    if (window.location.pathname === '/login') return;
    redirectingAuthFailure = true;
    const current = window.location.pathname + window.location.search;
    const redirect = current.startsWith('/') && !current.startsWith('//') ? current : '/';
    window.location.replace(`/login?redirect=${encodeURIComponent(redirect)}`);
}

function rejectLocalizedAuthError(messageText: string, skipErrorToast?: boolean): Promise<never> {
    const toastShown = !skipErrorToast;
    if (toastShown) {
        appMessage.error(messageText);
    }
    return Promise.reject(createRequestError(messageText, toastShown));
}

function handleAuthFailure(messageText: string, skipErrorToast?: boolean): Promise<never> {
    useCurrentUserStore.getState().clearAuth();
    redirectToLogin();
    if (window.location.pathname === '/login' && !skipErrorToast) {
        appMessage.error(messageText);
    }
    return Promise.reject(new Error(messageText));
}

function handleAuthRedirect(messageText: string, skipErrorToast?: boolean): Promise<never> {
    if (refreshingAuthRedirect) {
        return Promise.reject(new Error(messageText));
    }

    try {
        const now = Date.now();
        const storedAt = Number.parseInt(sessionStorage.getItem(AUTH_REDIRECT_REFRESH_KEY) ?? '', 10);
        if (shouldRefreshAfterAuthRedirect(Number.isFinite(storedAt) ? storedAt : undefined, now)) {
            refreshingAuthRedirect = true;
            sessionStorage.setItem(AUTH_REDIRECT_REFRESH_KEY, String(now));
            window.location.reload();
            return Promise.reject(new Error(messageText));
        }
    } catch {
        // sessionStorage 不可用时直接走登录恢复，避免无法限流导致刷新死循环。
    }

    return handleAuthFailure(messageText, skipErrorToast);
}

request.interceptors.response.use(
    (res) => {
        if (isAuthRedirectStatus(res.status)) {
            if (res.config.skipAuthRedirect) {
                return rejectLocalizedAuthError('登录已过期，请重新登录', res.config.skipErrorToast);
            }
            return handleAuthRedirect('登录已过期，请重新登录', res.config.skipErrorToast);
        }
        const data = res.data;
        // 自动解包后端的 { code: 0/200/201/202, data: {...}, message: "success" } 结构
        if (data && typeof data === 'object' && 'code' in data) {
            // 0/200 是常规成功，201 是创建成功，202 是异步任务已受理
            if (data.code === 0 || data.code === 200 || data.code === 201 || data.code === 202) {
                res.data = data.data;
            } else {
                if (data.code === 401 || data.code === '401') {
                    if (res.config.skipAuthRedirect) {
                        return rejectLocalizedAuthError(
                            data.message || '登录已过期，请重新登录',
                            res.config.skipErrorToast,
                        );
                    }
                    return handleAuthFailure(data.message || '登录已过期，请重新登录', res.config.skipErrorToast);
                }
                const msg = extractApiErrorMessage(data, '请求失败');
                const toastShown = !res.config.skipErrorToast;
                if (toastShown) {
                    appMessage.error(msg);
                }
                const failure = data as { code?: unknown; errorCode?: unknown };
                return Promise.reject(createRequestError(msg, toastShown, failure.errorCode ?? failure.code,
                    typeof failure.code === 'number' && failure.code >= 400 && failure.code <= 599 ? failure.code : res.status,
                    data.data, data, res.status));
            }
        }
        return res;
    },
    (err: unknown) => {
        // Cancellation ends a query lifecycle; it is not a failed user operation.
        if (axios.isCancel(err)) return Promise.reject(err);
        if (axios.isAxiosError(err)) {
            if (isAuthRedirectStatus(err.response?.status)) {
                const msg = extractApiErrorMessage(err.response?.data, '登录已过期，请重新登录');
                if (err.config?.skipAuthRedirect) {
                    return rejectLocalizedAuthError(msg, err.config.skipErrorToast);
                }
                return handleAuthRedirect(msg, err.config?.skipErrorToast);
            }
            if (err.response?.status === 401) {
                const msg = extractApiErrorMessage(err.response?.data, '登录已过期，请重新登录');
                if (err.config?.skipAuthRedirect) {
                    return rejectLocalizedAuthError(msg, err.config.skipErrorToast);
                }
                return handleAuthFailure(msg, err.config?.skipErrorToast);
            }
            const msg = extractApiErrorMessage(err.response?.data, err.message);
            const toastShown = !err.config?.skipErrorToast;
            if (toastShown) {
                appMessage.error(msg || '请求失败');
            }
            return Promise.reject(createRequestError(
                msg || '请求失败',
                toastShown,
                (err.response?.data as { code?: unknown; errorCode?: unknown } | undefined)?.errorCode
                    ?? (err.response?.data as { code?: unknown } | undefined)?.code,
                err.response?.status,
                (err.response?.data as { data?: unknown } | undefined)?.data,
                err.response?.data,
                err.response?.status,
            ));
        }
        if (err instanceof Error) {
            appMessage.error(err.message || '请求失败');
            return Promise.reject(markErrorToastShown(err));
        }
        appMessage.error('请求失败');
        return Promise.reject(createRequestError('请求失败', true));
    },
);
