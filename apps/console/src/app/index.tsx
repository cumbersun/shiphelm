import { Routes, Route, Link } from 'react-router-dom';
import { SessionProvider, useSession } from './session';
import { Layout } from '@/components/layout';
import { ForbiddenState } from '@/components/states';
import { allModules, visibleModules } from '@/modules/registry';
import { PlaceholderPage } from '@/modules/PlaceholderPage';
import { Button } from '@/components/ui/button';
import Home from '@/pages/home';
import Access from '@/pages/access';
import Audit from '@/pages/audit';
import Announcements from '@/pages/announcements';
import Harness from '@/pages/harness';
import { lazy, Suspense } from 'react';
import { PageSkeleton } from '@/components/states';
import Storage from '@/pages/storage';

const McpStatistics = lazy(() => import('@/pages/mcp-statistics'));
function ModuleRoute({ module }: { module: (typeof allModules)[number] }) {
    const { me } = useSession();
    if (!visibleModules(me).some((item) => item.key === module.key))
        return <ForbiddenState />;
    if (module.key === 'mcp-statistics') {
        return <Suspense fallback={<PageSkeleton variant="detail" />}><McpStatistics /></Suspense>;
    }
    return module.key === 'announcements' ? <Announcements /> : module.key === 'harness' ? <Harness key={me.user.id} /> : module.key === 'access' ? (
        <Access />
    ) : module.key === 'storage' ? (
        <Storage />
    ) : module.key === 'audit' ? (
        <Audit />
    ) : (
        <PlaceholderPage module={module} />
    );
}
export function App() {
    return (
        <SessionProvider>
            <Routes>
                <Route element={<Layout />}>
                    <Route index element={<Home />} />
                    {allModules.map((module) => (
                        <Route
                            key={module.key}
                            path={module.key === 'announcements' || module.key === 'harness' ? `${module.path}/*` : module.path}
                            element={<ModuleRoute module={module} />}
                        />
                    ))}
                    <Route
                        path="*"
                        element={
                            <div className="py-20 text-center">
                                <h1 className="text-display font-semibold">
                                    页面不存在
                                </h1>
                                <p className="muted-text my-4 text-body">
                                    请检查地址，或返回后台首页继续。
                                </p>
                                <Button asChild variant="secondary">
                                    <Link to="/">返回后台首页</Link>
                                </Button>
                            </div>
                        }
                    />
                </Route>
            </Routes>
        </SessionProvider>
    );
}
