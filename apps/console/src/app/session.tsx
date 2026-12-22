import { createContext, useContext, useEffect } from 'react';
import type { ReactNode } from 'react';
import { useLocation } from 'react-router-dom';
import { api, ApiError } from '@/lib/api';
import type { Me } from '@/lib/types';
import { useResource } from '@/lib/useResource';
import { ErrorState, ForbiddenState, PageSkeleton } from '@/components/states';
import { Button } from '@/components/ui/button';
const Context = createContext<{ me: Me; refresh: () => Promise<void> } | null>(
    null,
);
export function useSession() {
    const value = useContext(Context);
    if (!value) throw new Error('Missing Console session');
    return value;
}
export function SessionProvider({ children }: { children: ReactNode }) {
    const location = useLocation();
    const { data, error, loading, refresh } = useResource(
        async () => {
            if (!(location.pathname === '/harness' || location.pathname.startsWith('/harness/'))) return api.me();
            // A public expert trial does not grant entry to other Console modules.
            const current = await api.me().catch(error => {
                if (error instanceof ApiError && error.status === 403) return undefined;
                throw error;
            });
            // Older backend deployments retain their existing module behavior.
            const identity = await api.harnessIdentity().catch(error => {
                if (current && error instanceof ApiError && error.status === 404) return undefined;
                throw error;
            });
            if (!identity) return current!;
            return {...(current ?? {user:identity.user,role:'member' as const,moduleKeys:[],membershipVersion:0}),
                harnessRole:identity.harness_role,
                moduleKeys:[...new Set([...(current?.moduleKeys ?? []),'harness'])]};
        },
        location.pathname,
        true,
    );
    useEffect(() => {
        const update = () => {
            void refresh();
        };
        window.addEventListener('focus', update);
        window.addEventListener('console:access-invalid', update);
        window.addEventListener('console:module-invalid', update);
        return () => {
            window.removeEventListener('focus', update);
            window.removeEventListener('console:access-invalid', update);
            window.removeEventListener('console:module-invalid', update);
        };
    }, [refresh]);
    if (loading && !data) return <PageSkeleton variant="app" />;
    if (error instanceof ApiError && error.status === 401) {
        const target = `/console${location.pathname === '/' ? '/' : location.pathname}${location.search}${location.hash}`;
        return (
            <div className="mx-auto max-w-lg px-6 py-24">
                <h1 className="mb-3 text-display font-semibold">
                    登录 Codrive Console
                </h1>
                <p className="muted-text mb-6">
                    使用现有 Codrive 账号登录，完成后返回当前后台页面。
                </p>
                <Button asChild>
                    <a href={`/login?redirect=${encodeURIComponent(target)}`}>
                        前往登录
                    </a>
                </Button>
            </div>
        );
    }
    if (error instanceof ApiError && error.status === 403)
        return <ForbiddenState />;
    if (error && !data)
        return (
            <div className="p-8">
                <ErrorState message={error.message} onRetry={refresh} />
            </div>
        );
    return data ? (
        <Context.Provider value={{ me: data, refresh }}>
            <div className="flex h-dvh min-h-0 flex-col overflow-hidden">
                {error && (
                    <div
                        role="alert"
                        className="shrink-0 bg-muted px-6 py-3 text-body"
                    >
                        暂时无法刷新登录状态，当前填写内容已保留。
                        <Button variant="subtle" onClick={refresh}>
                            重试
                        </Button>
                    </div>
                )}
                <div className="min-h-0 flex-1">{children}</div>
            </div>
        </Context.Provider>
    ) : null;
}
