import { useCurrentUserStore } from '@/store/useCurrentUserStore';

declare global {
    interface Window {
        __codriveWebPro?: { syncUser: (userId?: string | null) => void };
    }
}

/** Head 中的启动脚本仅存在于生产构建；订阅不触发业务请求。 */
export function installWebProAuthSync(): void {
    if (!window.__codriveWebPro) return;
    const sync = (state: ReturnType<typeof useCurrentUserStore.getState>) => {
        if (state.loading) return;
        try { window.__codriveWebPro?.syncUser(state.user?.userId ?? null); }
        catch { /* 监控失败不影响登录与业务流程。 */ }
    };
    sync(useCurrentUserStore.getState());
    const unsubscribe = useCurrentUserStore.subscribe(sync);
    import.meta.hot?.dispose(unsubscribe);
}
