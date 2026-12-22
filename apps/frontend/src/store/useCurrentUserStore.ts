import { appMessage } from '@/utils/appMessage';
import { create } from 'zustand';
import { createDesktopNexusCliLoginToken, fetchMe } from '@/api/user';
import { resetCodriveAgentRuntime } from '@/views/codrive-agent/runtime/resetCodriveAgentRuntime';
import { fetchLocalGateway, DEFAULT_GATEWAY_URL, type GatewayStatusData } from '@/api/gatewayApi';

/** /api/user/me 响应的当前用户结构 */
export interface SsoUser {
    userId: string;
    user_key: string;
    username: string;
    avatarUrl?: string;
    department?: string;
    roles: string[];
    is_super_admin: boolean;
    /** 资源池有效角色为 PMO/HR 或命中测试白名单；控制菜单与路由（REQ-5211 §4.1）。 */
    is_hr_or_pmo?: boolean;
    /**
     * 能否创建项目：系统管理员或资源池 PMO（REQ-9603）。由后端用与创建接口相同的判定算出，
     * 前端只读这个标记，不要用 roles / is_hr_or_pmo 自己拼（is_hr_or_pmo 含 HR，口径不同）。
     */
    can_create_project?: boolean;
    admin_space_ids?: string[];
    adminSpaceIds?: string[];
    owner_space_ids?: string[];
    last_used_at?: string;
    features?: {
        ishAdmin?: boolean;
        [key: string]: boolean | undefined;
    };
}

interface CurrentUserState {
    user: SsoUser | null;
    loading: boolean;
    /** true 表示 /api/user/me 返回 401，需要跳转登录 */
    isUnauthorized: boolean;
    error: string | null;
    init: (force?: boolean) => Promise<void>;
    setUser: (user: SsoUser) => void;
    clearAuth: () => void;
}

const INIT_STALE_MS = 15_000;
let initPromise: Promise<void> | null = null;
let initStartedAt = 0;
let nexusMcpSyncPromise: Promise<void> | null = null;
let nexusMcpSyncUserId: string | null = null;

/** 桌面端：上报登录态和已认证用户名（web 端为 no-op）。 */
function reportAuthState(user: SsoUser | null): void {
    try {
        // user_key 是 SSO 登录账号；username 可能已被通讯录同步为展示名。
        window.aicpDesktop?.setAuthState?.(Boolean(user), user?.user_key || user?.username);
    } catch {
        /* 非桌面端 / 旧 preload：忽略 */
    }
}

function syncDesktopNexusMcp(user: SsoUser): void {
    const desktop = window.aicpDesktop;
    const installMCP = desktop?.installMCP;
    const isDesktop = desktop?.isDesktop === true;
    if (!isDesktop || !user.userId || typeof installMCP !== 'function') return;
    if (nexusMcpSyncUserId === user.userId || nexusMcpSyncPromise) return;

    nexusMcpSyncPromise = (async () => {
        console.info('[nexus-mcp-install] syncing mcp config after auth success', {
            userId: user.userId,
            username: user.username,
        });
        let apiFailed = false;
        try {
            const tokenData = await createDesktopNexusCliLoginToken(user.userId);
            const result = await installMCP(tokenData.loginToken);
            console.info('[nexus-mcp-install] desktop login result', result);
            if (!result?.ok) {
                apiFailed = true;
                throw new Error(result?.message || result?.stderr || 'Nexus MCP 配置写入失败');
            }
            nexusMcpSyncUserId = user.userId;
        } catch (error) {
            apiFailed = true;
            console.error('[nexus-mcp-install] failed', error);
        }

        if (apiFailed) {
            try {
                const status = await fetchLocalGateway<GatewayStatusData>(
                    DEFAULT_GATEWAY_URL,
                    '/api/gateway/status',
                );
                const hasInstalledAgent = status.platforms?.some(
                    (p) => p.status === 'installed',
                );
                const nexusNotConfigured = status.nexus_mcp
                    && !status.nexus_mcp.host_configured
                    && !status.nexus_mcp.token_configured;
                if (hasInstalledAgent && nexusNotConfigured) {
                    appMessage.error('nexus MCP工具安装失败，请重启桌面端重试');
                }
            } catch {
                /* gateway status 调用失败，静默忽略 */
            }
        }
    })().finally(() => {
        nexusMcpSyncPromise = null;
    });
}

function getErrorMessage(e: unknown): string {
    return e instanceof Error ? e.message : '获取用户信息失败';
}

function shouldRecoverWithDesktopLogin(e: unknown, message: string): boolean {
    if (window.aicpDesktop?.isDesktop !== true) return false;
    const errorName = e instanceof Error ? e.name : '';
    return errorName === 'TypeError' || /Network Error|Failed to fetch|Load failed|fetch failed/i.test(message);
}

async function refreshDesktopSsoAuth(): Promise<void> {
    const refreshSsoAuth = window.aicpDesktop?.refreshSsoAuth;
    if (window.aicpDesktop?.isDesktop !== true || !refreshSsoAuth) return;
    const res = await refreshSsoAuth();
    if (res.ok) return;
    if (res.status !== 401) return;
    const err = new Error(res.message ?? '登录已过期，请重新登录') as Error & { status?: number };
    err.status = 401;
    throw err;
}

function shouldAttemptDesktopSsoRefresh(e: unknown): boolean {
    const status = (e as Error & { status?: number }).status;
    const message = getErrorMessage(e);
    return status === 401 || shouldRecoverWithDesktopLogin(e, message);
}

async function fetchCurrentUserWithDesktopRefresh(): Promise<SsoUser> {
    if (window.aicpDesktop?.isDesktop === true) {
        try {
            await refreshDesktopSsoAuth();
            return fetchMe();
        } catch {
            /* Fall back to the existing token; if that also fails, the normal recovery path below handles it. */
        }
    }
    try {
        return await fetchMe();
    } catch (e: unknown) {
        if (!shouldAttemptDesktopSsoRefresh(e)) {
            throw e;
        }
        await refreshDesktopSsoAuth();
        return fetchMe();
    }
}

export const useCurrentUserStore = create<CurrentUserState>((set, get) => ({
    user: null,
    loading: true,
    isUnauthorized: false,
    error: null,
    init: async (force = false) => {
        // StrictMode / 多处 AuthGuard 可能重复调用；共享同一个初始化 promise。
        // 如果请求异常卡住，超过 INIT_STALE_MS 后允许强制重试，避免页面永久停在 loading。
        if (!force && get().user) return;
        const now = Date.now();
        if (!force && initPromise && now - initStartedAt < INIT_STALE_MS) {
            return initPromise;
        }

        initStartedAt = now;
        initPromise = (async () => {
            set({ user: null, loading: true, error: null, isUnauthorized: false });
            try {
                const user = await fetchCurrentUserWithDesktopRefresh();
                set({ user, loading: false, error: null, isUnauthorized: false });
                reportAuthState(user);
                syncDesktopNexusMcp(user);
            } catch (e: unknown) {
                const status = (e as Error & { status?: number }).status;
                const message = getErrorMessage(e);
                if (status === 401 || shouldRecoverWithDesktopLogin(e, message)) {
                    set({ user: null, loading: false, isUnauthorized: true, error: null });
                    reportAuthState(null);
                } else {
                    set({ user: null, loading: false, error: message });
                    reportAuthState(null);
                }
            } finally {
                initPromise = null;
                initStartedAt = 0;
            }
        })();
        return initPromise;
    },
    setUser: (user) => {
        const previousUserId = get().user?.userId;
        if (previousUserId && previousUserId !== user.userId) {
            resetCodriveAgentRuntime();
        }
        initPromise = null;
        initStartedAt = 0;
        set({ user, isUnauthorized: false, loading: false, error: null });
        reportAuthState(user);
        syncDesktopNexusMcp(user);
    },
    clearAuth: () => {
        resetCodriveAgentRuntime();
        initPromise = null;
        initStartedAt = 0;
        nexusMcpSyncUserId = null;
        set({ user: null, loading: false, isUnauthorized: true, error: null });
        reportAuthState(null);
    },
}));
