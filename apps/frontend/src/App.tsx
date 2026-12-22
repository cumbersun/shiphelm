import { trackThemeChange } from '@/lib/analytics/themeUsage';
import { AnalyticsRuntime } from '@/lib/analytics/AnalyticsRuntime';
import { RequirementEntry, REQUIREMENT_ENTRY_PATH } from './views/requirement-workflow/RequirementEntry';
import { configureStaticLoading, loadingConfig } from '@/ui/loadingConfig';
/**
 * @file src/App.tsx
 * @module app
 * @description 前端应用路由、全局 Provider 与页面懒加载入口。
 * @owner Jory, Jory-AI-Codrive, Steve-Tools-FE, hankin, miquel-fe, rock, wick-fe
 */
import { lazy, Suspense, useEffect, useLayoutEffect, useMemo, useState } from 'react';
import type { ComponentType, CSSProperties, ReactNode } from 'react';
import { BrowserRouter, Routes, Route, Navigate, useNavigate, useLocation, useSearchParams } from 'react-router-dom';
import LocalConversationPage from './views/local-conversation/LocalConversationPage';
import { App as AntdApp, ConfigProvider, theme as antdTheme, type ThemeConfig } from 'antd';
import { Button, ThemeProvider, NotificationsProvider, Notifications } from '@gate/gate-ui';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import { EmptyState } from '@/ui/EmptyState';
import { useTranslation } from 'react-i18next';
import zhCN from 'antd/locale/zh_CN';
import AicpLayout from './views/Layout';
import { ErrorBoundary } from './components/ErrorBoundary';
import { ScrollbarManager } from './components/ScrollbarManager';
import { GlobalPreviewModal } from './components/GlobalPreviewModal';
import { AppContentSkeleton, AppShellSkeleton } from './components/AppShellSkeleton';
import { getPageTitle } from './views/navigation';
import { setDocumentTitle } from './utils/documentTitle';
import { useCurrentUserStore } from './store/useCurrentUserStore';
import { canAccessResourcePool } from './views/admin/resourcePoolAccess';
import { LoginPage } from './views/LoginPage';
import { CosignalAuthorizePage } from './views/CosignalAuthorizePage';
import { useAbeeIconWeekdayAttribute } from './views/codrive-agent/useAbeeIconWeekdayAttribute';
import { useSpacesQuery } from './api/spaceApi';
import {
    lazyWithPreload,
    preloadLazyRoutes,
    type PreloadableLazyComponent,
} from './utils/lazyWithPreload';

const Board = lazyWithPreload(() => import('./views/BoardV5'));
const WorkbenchBoardPage = lazyWithPreload(() => import('./views/workbench/WorkbenchBoardPage').then((module) => ({ default: module.WorkbenchBoardPage })));
const OpenCosignalPage = lazy(() => import('./views/requirement-workflow/OpenCosignalPage'));
const RequirementCreateEntry = lazy(() => import('./views/requirement-create/RequirementCreateEntry').then((module) => ({ default: module.RequirementCreateEntry })));
const CreateRequirementPage = lazy(() =>
    import('./views/requirement-create/CreateRequirementPage').then((module) => ({ default: module.CreateRequirementPage })),
);
const CreativeTopicsPage = lazy(() => import('./views/CreativeTopicsPage').then((module) => ({ default: module.CreativeTopicsPage })));
const CreativeTopicsStatisticsPage = lazy(() => import('./views/CreativeTopicsStatisticsPage').then((module) => ({ default: module.CreativeTopicsStatisticsPage })));
const ActivityPreviewPage = lazy(() =>
    import('./views/activity-preview/ActivityPreviewPage').then((module) => ({ default: module.ActivityPreviewPage })),
);
const SpacesPage = lazy(() => import('./views/admin/SpacesPage').then((module) => ({ default: module.SpacesPage })));
const RoleManagementPage = lazy(() =>
    import('./views/admin/RoleManagementPage').then((module) => ({ default: module.RoleManagementPage })),
);
const ResourcePoolPage = lazy(() =>
    import('./views/admin/ResourcePoolPage').then((module) => ({ default: module.ResourcePoolPage })),
);
const AgentManagementPage = lazy(() =>
    import('./views/admin/AgentManagementPage').then((module) => ({ default: module.AgentManagementPage })),
);
const WorkflowHubPage = lazy(() =>
    import('./views/workflow/WorkflowHubPage').then((module) => ({ default: module.WorkflowHubPage })),
);
const WorkflowEditorPage = lazy(() =>
    import('./views/workflow/WorkflowEditorPage').then((module) => ({ default: module.WorkflowEditorPage })),
);
const AdminLayout = lazy(() => import('./views/admin/AdminLayout').then((module) => ({ default: module.AdminLayout })));
const ProjectSpaceLayout = lazyWithPreload(() =>
    import('./views/project-space/ProjectSpaceLayout').then((module) => ({ default: module.ProjectSpaceLayout })),
);
const ProjectSpaceProjectsPage = lazyWithPreload(() =>
    import('./views/project-space/project-manage/table/ProjectSpaceProjectsPage').then((module) => ({ default: module.ProjectSpaceProjectsPage })),
);
const TaskManagementPage = lazyWithPreload(() => import('./views/project-space/task-management/TaskManagementPage').then(module => ({ default: module.TaskManagementPage })));
const RequirementManagementPage = lazyWithPreload(() =>
    import('./views/project-space/RequirementManagementPageV5').then((module) => ({ default: module.RequirementManagementPageV5 })),
);
const FeedbackCenterPage = lazyWithPreload(() => import('./views/project-space/feedback/FeedbackCenterPage').then((module) => ({ default: module.FeedbackCenterPage })));
const ViewManagementPage = lazyWithPreload(() =>
    import('./views/project-space/ViewManagementPage').then((module) => ({ default: module.ViewManagementPage })),
);
const ProjectSpaceBugsPage = lazyWithPreload(() =>
    import('./views/project-space/bugs/ProjectSpaceBugsPage').then((module) => ({ default: module.ProjectSpaceBugsPage })),
);
const ProjectSpaceResourceCalendarPage = lazyWithPreload(() =>
    import('./views/project-space/resource-calendar').then((module) => ({ default: module.ProjectSpaceResourceCalendarPage })),
);
const ProjectSpaceSprintsPage = lazyWithPreload(() =>
    import('./views/project-space/ProjectSpaceSprintsPage').then((module) => ({ default: module.ProjectSpaceSprintsPage })),
);
const ProjectSpaceBugDetailPage = lazyWithPreload(() =>
    import('./views/project-space/bugs/ProjectSpaceBugDetailPage').then((module) => ({ default: module.ProjectSpaceBugDetailPage })),
);
const WorkItemExecutionPageV5 = lazyWithPreload(() =>
    import('./views/requirement-lifecycle/work-item-execution-v5').then((module) => ({ default: module.WorkItemExecutionPageV5 })),
);
const ProjectSpaceManagementPage = lazyWithPreload(() =>
    import('./views/project-space/ProjectSpaceManagementPage').then((module) => ({ default: module.ProjectSpaceManagementPage })),
);
const ProjectSpaceKnowledgeBasesPage = lazyWithPreload(() =>
    import('./views/project-space/ProjectSpaceKnowledgeBasesPage').then((module) => ({ default: module.ProjectSpaceKnowledgeBasesPage })),
);
const ProjectSpaceSkillsPage = lazyWithPreload(() =>
    import('./views/project-space/ProjectSpaceSkillsPage').then((module) => ({ default: module.ProjectSpaceSkillsPage })),
);
const MetricsPage = lazy(() => import('./views/metrics/MetricsPage').then((module) => ({ default: module.MetricsPage })));
const TaskDeliveryPage = lazy(() => import('./views/metrics/TaskDeliveryPage').then((module) => ({ default: module.TaskDeliveryPage })));
const ReleaseDashboardPage = lazy(() => import('./views/release-dashboard/ReleaseDashboardPage').then((module) => ({ default: module.ReleaseDashboardPage })));
// 个人 Webhook（REQ-3732）：入口在头像菜单里，不进主导航（D3）。
const WebhooksPage = lazy(() =>
    import('./views/webhooks/WebhooksPage').then((module) => ({ default: module.WebhooksPage })),
);
const CodriveMcpPage = lazy(() =>
    import('./views/agent-mcp/CodriveMcpPage').then((module) => ({ default: module.CodriveMcpPage })),
);
const QueryViewDetailPage = lazyWithPreload(() =>
    import('./views/project-space/QueryViewDetailPage').then((module) => ({ default: module.QueryViewDetailPage })),
);
// 用例管理平台（批次一）：列表页 + 只读脑图工作区
const TestCasePage = lazy(() =>
    import('./views/test-case/TestCasePage').then((module) => ({ default: module.TestCasePage })),
);
const TestCaseMindmapPage = lazy(() =>
    import('./views/test-case/TestCaseMindmapPage').then((module) => ({ default: module.TestCaseMindmapPage })),
);

type PreloadableRouteComponent = PreloadableLazyComponent<ComponentType<any>>;

const projectSpaceRoutePreloaders: PreloadableRouteComponent[] = [
    ProjectSpaceLayout,
    ProjectSpaceProjectsPage,
    RequirementManagementPage,
    ViewManagementPage,
    ProjectSpaceBugsPage,
    ProjectSpaceResourceCalendarPage,
    ProjectSpaceSprintsPage,
    ProjectSpaceBugDetailPage,
    WorkItemExecutionPageV5,
    ProjectSpaceManagementPage,
    QueryViewDetailPage,
];

const workbenchRoutePreloaders: PreloadableRouteComponent[] = [WorkbenchBoardPage, Board, WorkItemExecutionPageV5];

console.info('[frontend][preload] app module bootstrap preload');
preloadLazyRoutes(workbenchRoutePreloaders, 'workbench');
preloadLazyRoutes(projectSpaceRoutePreloaders, 'project-space');

type ThemeMode = 'light' | 'dark';
const THEME_KEY = 'aicp-theme-mode';

const THEME_CONFIG: Record<ThemeMode, ThemeConfig> = {
    light: {
        token: {
            colorPrimary: '#0068FF',
            colorInfo: '#0068FF',
            colorSuccess: '#12B76A',
            colorWarning: '#F79009',
            colorError: '#F04438',
            colorBgBase: '#F7F8FA',
            colorBgLayout: '#F7F8FA',
            colorBgContainer: '#FFFFFF',
            colorBgElevated: '#FFFFFF',
            colorBgSpotlight: '#FFFFFF',
            colorText: '#101828',
            colorTextSecondary: '#667085',
            colorTextLightSolid: '#FFFFFF',
            colorBorder: '#E4E7EC',
            colorSplit: '#E4E7EC',
            borderRadius: 10,
            borderRadiusLG: 14,
            fontSize: 13,
            fontFamily:
                'Inter, -apple-system, BlinkMacSystemFont, "Segoe UI", "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", sans-serif',
            controlHeight: 36,
            controlHeightLG: 40,
            controlHeightSM: 32,
            boxShadowSecondary: '0 10px 30px rgba(16, 24, 40, 0.08)',
        },
        components: {
            Table: {
                headerSortActiveBg: 'transparent',
                headerSortHoverBg: 'transparent',
                bodySortBg: 'transparent',
                fixedHeaderSortActiveBg: 'transparent',
            },
        },
        algorithm: antdTheme.defaultAlgorithm,
    },
    dark: {
        token: {
            colorPrimary: '#247CFF',
            colorInfo: '#247CFF',
            colorSuccess: '#36D399',
            colorWarning: '#F7B267',
            colorError: '#FF7080',
            colorBgBase: '#0F1217',
            colorBgLayout: '#0F1217',
            colorBgContainer: '#121722',
            colorBgElevated: '#171b24',
            colorBgSpotlight: '#171b24',
            colorText: '#F8FAFC',
            colorTextSecondary: '#A7B0C0',
            colorTextLightSolid: '#FFFFFF',
            colorBorder: '#2A2F3C',
            colorSplit: '#2A2F3C',
            borderRadius: 10,
            borderRadiusLG: 14,
            fontSize: 13,
            fontFamily:
                'Inter, -apple-system, BlinkMacSystemFont, "Segoe UI", "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", sans-serif',
            controlHeight: 36,
            controlHeightLG: 40,
            controlHeightSM: 32,
            boxShadowSecondary: '0 10px 30px rgba(0, 0, 0, 0.44)',
        },
        components: {
            Table: {
                headerSortActiveBg: 'transparent',
                headerSortHoverBg: 'transparent',
                bodySortBg: 'transparent',
                fixedHeaderSortActiveBg: 'transparent',
            },
        },
        algorithm: antdTheme.darkAlgorithm,
    },
};

const TOOLTIP_CONFIG: Record<ThemeMode, { styles: { root: CSSProperties; container: CSSProperties } }> = {
    light: {
        styles: {
            root: {
                '--ant-tooltip-arrow-background-color': '#FFFFFF',
                '--ant-tooltip-overlay-color': '#667085',
            } as CSSProperties,
            container: {
                minHeight: 22,
                padding: '3px 6px',
                border: '1px solid #E4E7EC',
                borderRadius: 6,
                backgroundColor: '#FFFFFF',
                color: '#667085',
                fontSize: 10,
                lineHeight: 1.35,
                boxShadow: '0 8px 22px rgba(16, 24, 40, 0.08)',
            },
        },
    },
    dark: {
        styles: {
            root: {
                '--ant-tooltip-arrow-background-color': '#171b24',
                '--ant-tooltip-overlay-color': '#A7B0C0',
            } as CSSProperties,
            container: {
                minHeight: 22,
                padding: '3px 6px',
                border: '1px solid #2A2F3C',
                borderRadius: 6,
                backgroundColor: '#171b24',
                color: '#A7B0C0',
                fontSize: 10,
                lineHeight: 1.35,
                boxShadow: '0 8px 22px rgba(0, 0, 0, 0.44)',
            },
        },
    },
};

// 路由懒加载 fallback：渲染在 Layout 的 Outlet 位置，顶栏与侧栏已在，只补内容区骨架
function RouteLoading() {
    return <AppContentSkeleton />;
}

function withRouteSuspense(node: ReactNode) {
    return <Suspense fallback={<RouteLoading />}>{node}</Suspense>;
}

function getStoredThemeMode(): ThemeMode {
    try {
        const saved = localStorage.getItem(THEME_KEY);
        return saved === 'light' || saved === 'dark' ? saved : 'light';
    } catch {
        return 'light';
    }
}

/**
 * Auth guard — 包裹所有受保护路由。
 * /api/user/me 响应返回前不渲染任何子内容，避免子组件并发发出其他请求导致多次 401。
 */
function AuthGuard({ children }: { children: ReactNode }) {
    const init = useCurrentUserStore((s) => s.init);
    const loading = useCurrentUserStore((s) => s.loading);
    const isUnauthorized = useCurrentUserStore((s) => s.isUnauthorized);
    const error = useCurrentUserStore((s) => s.error);
    const navigate = useNavigate();
    const location = useLocation();

    useEffect(() => {
        init();
    }, [init]);

    useEffect(() => {
        if (!loading) return;
        const timer = window.setTimeout(() => {
            void init(true);
        }, 12_000);
        return () => window.clearTimeout(timer);
    }, [init, loading]);

    if (loading) {
        return <AppShellSkeleton />;
    }

    if (isUnauthorized) {
        const current = location.pathname + location.search;
        const redirect = current.startsWith('/') && !current.startsWith('//') ? current : '/';
        return <Navigate to={`/login?redirect=${encodeURIComponent(redirect)}`} replace />;
    }

    if (error) {
        const current = location.pathname + location.search;
        const redirect = current.startsWith('/') && !current.startsWith('//') ? current : '/';
        return (
            <div className="flex min-h-screen items-center justify-center bg-[var(--app-bg)] px-6">
                <div className="w-full max-w-sm rounded-2xl border border-solid border-[var(--app-border)] bg-[var(--app-surface)] p-6 text-center shadow-lg">
                    <div className="text-base font-semibold text-[var(--app-text)]">加载用户信息失败</div>
                    <div className="mt-2 break-words text-sm text-[var(--app-text-muted)]">{error}</div>
                    <div className="mt-5 flex justify-center gap-2">
                        <Button type="secondary" onClick={() => void init(true)}>重试</Button>
                        <Button
                            type="primary"
                            onClick={() => navigate(`/login?redirect=${encodeURIComponent(redirect)}`, { replace: true })}
                        >
                            重新登录
                        </Button>
                    </div>
                </div>
            </div>
        );
    }

    return <>{children}</>;
}

/**
 * 桥接悬浮面板的「focusMain(path)」到主窗路由：主进程通过 main:navigate 下发目标路径，
 * 这里订阅并交给 react-router 的 navigate 真正完成跳转。缺了它，搜索结果点击只会把主窗
 * 提到前台却不换页（即「点击不能跳转」）。须挂在 BrowserRouter 内才能拿到 navigate。
 */
function DesktopNavBridge() {
    const navigate = useNavigate();
    useEffect(() => {
        const cleanup = window.aicpDesktop?.onMainNavigate?.((path) => {
            if (path) navigate(path);
        });
        return () => cleanup?.();
    }, [navigate]);
    return null;
}

function DocumentTitle() {
    const location = useLocation();
    useEffect(() => {
        setDocumentTitle(getPageTitle(location.pathname));
    }, [location.pathname]);
    return null;
}

function MetricsPageRoute() {
    const isSuperAdmin = useCurrentUserStore((s) => s.user?.is_super_admin === true);
    if (!isSuperAdmin) {
        return <Navigate to="/" replace />;
    }
    return <MetricsPage />;
}

function TaskDeliveryPageRoute() {
    const isSuperAdmin = useCurrentUserStore((s) => s.user?.is_super_admin === true);
    if (!isSuperAdmin) {
        return <Navigate to="/" replace />;
    }
    return <TaskDeliveryPage />;
}

function ReleaseDashboardRoute() {
    const currentUser = useCurrentUserStore((state) => state.user);
    const allowed = currentUser?.is_super_admin === true || (currentUser?.admin_space_ids?.length ?? 0) > 0;
    if (!allowed) {
        return <div className="flex min-h-full items-center justify-center"><EmptyState label="暂无权限访问发布看板" /></div>;
    }
    return <ReleaseDashboardPage />;
}

function SpacesPageRoute() {
    const isSuperAdmin = useCurrentUserStore((s) => s.user?.is_super_admin === true);
    if (!isSuperAdmin) {
        return <Navigate to="/" replace />;
    }
    return <SpacesPage />;
}

function RoleManagementPageRoute() {
    const isSuperAdmin = useCurrentUserStore((s) => s.user?.is_super_admin === true);
    const [searchParams] = useSearchParams();
    const { data: spacesData, isFetching } = useSpacesQuery({ page: 1, pageSize: 100 });
    const selectedSpaceId = searchParams.get('spaceId');
    const selectedSpace = (spacesData?.list ?? []).find((space) => space.id === selectedSpaceId)
        ?? spacesData?.list?.[0];

    if (isFetching && !spacesData) return <RouteLoading />;
    if (!isSuperAdmin && selectedSpace?.is_space_admin !== true) {
        return <Navigate to="/" replace />;
    }
    return <RoleManagementPage />;
}
function ResourcePoolPageRoute() {
    const canAccess = useCurrentUserStore((s) => canAccessResourcePool(s.user?.is_super_admin, s.user?.is_hr_or_pmo));
    if (!canAccess) return <div className="flex min-h-full items-center justify-center"><EmptyState label="无权限访问该页面" /></div>;
    return <ResourcePoolPage />;
}

export default function App() {
    useAbeeIconWeekdayAttribute();
    const [themeMode, setThemeMode] = useState<ThemeMode>(() => getStoredThemeMode());
    const { i18n } = useTranslation();
    // Gate UI ThemeProvider.other.lang：影响 RTL；中文/英文均为 LTR
    const gateUiLang = (i18n.language || 'zh').toLowerCase().startsWith('zh') ? 'zh' : 'en';

    useLayoutEffect(() => {
        document.documentElement.dataset.theme = themeMode;
        document.documentElement.style.colorScheme = themeMode;
        // core-lib 的暗色选择器是 `:root .classic-dark`，因此 class 必须挂在 html 的后代节点。
        document.body.classList.toggle('classic-dark', themeMode === 'dark');
        try {
            localStorage.setItem(THEME_KEY, themeMode);
        } catch {
            // Storage may be blocked; the selected theme still applies to this window.
        }
    }, [themeMode]);

    // 悬浮窗是独立 BrowserWindow（同源、共享 localStorage）。主窗切换主题时只更新了
    // 主窗自己的 themeMode；通过 storage 事件让其它窗口（悬浮球 / 唤起面板）实时跟随，
    // 一并刷新 CSS 变量（--app-accent 等）与 antd ConfigProvider。
    useEffect(() => {
        const onStorage = (e: StorageEvent) => {
            if (e.key !== THEME_KEY || !e.newValue) return;
            if (e.newValue === 'light' || e.newValue === 'dark') {
                setThemeMode((prev) => (prev === e.newValue ? prev : (e.newValue as ThemeMode)));
            }
        };
        window.addEventListener('storage', onStorage);
        return () => window.removeEventListener('storage', onStorage);
    }, []);

    const handleThemeModeChange = (mode: ThemeMode) => {
        trackThemeChange(useCurrentUserStore.getState().user?.userId ?? '', themeMode, mode);
        setThemeMode(mode);
    };



    const activeTheme = useMemo(() => THEME_CONFIG[themeMode], [themeMode]);
    const activeTooltip = useMemo(() => TOOLTIP_CONFIG[themeMode], [themeMode]);
    useEffect(() => { configureStaticLoading(activeTheme); }, [activeTheme]);
    const gateUiTheme = useMemo(
        () => ({
            other: {
                lang: gateUiLang,
            },
        }),
        [gateUiLang],
    );

    return (
        <NotificationsProvider>
            <ThemeProvider theme={gateUiTheme}>
                <ConfigProvider
                    {...loadingConfig}
                    locale={zhCN}
                    theme={activeTheme}
                    tooltip={activeTooltip}
                >
                    <AntdApp>
                        <ScrollbarManager />
                        {/* ThemeProvider 内：fallback 可用 gate-ui；包住路由树防渲染白屏 */}
                        <ErrorBoundary>
                            <BrowserRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }}>
                                <AnalyticsRuntime theme={themeMode} />
                                <DesktopNavBridge />
                                <DocumentTitle />
                                <Routes>
                                {/* 登录页：不受 AuthGuard 保护 */}
                                <Route path="/login" element={<LoginPage />} />
                                <Route path="/open/cosignal" element={<AuthGuard>{withRouteSuspense(<OpenCosignalPage />)}</AuthGuard>} />
                                <Route path={REQUIREMENT_ENTRY_PATH} element={<RequirementEntry />} />
                                <Route path="/oauth/authorize" element={<AuthGuard><CosignalAuthorizePage /></AuthGuard>} />
                                <Route path="/local-conversation" element={<AuthGuard><LocalConversationPage /></AuthGuard>} />
                                {import.meta.env.DEV ? <Route path="/__dev/activity-preview" element={withRouteSuspense(<ActivityPreviewPage />)} /> : null}

                                {/* 已下线的桌面助手旧地址统一回到首页 */}
                                <Route path="/ball" element={<Navigate to="/" replace />} />
                                <Route path="/launcher" element={<Navigate to="/" replace />} />

                                {/* 受保护路由：AuthGuard 阻塞到 /api/user/me 响应后再渲染 */}
                                <Route
                                    path="/"
                                    element={
                                        <AuthGuard>
                                            <AicpLayout
                                                themeMode={themeMode}
                                                onThemeModeChange={handleThemeModeChange}
                                            />
                                        </AuthGuard>
                                    }
                                >
                                    <Route index element={withRouteSuspense(<WorkbenchBoardPage />)} />
                                    <Route path="notifications" element={null} />
                                    <Route
                                        path="board/:id/work-items/:workItemId"
                                        element={withRouteSuspense(<WorkItemExecutionPageV5 />)}
                                    />
                                    <Route path="board/:id" element={withRouteSuspense(<Board />)} />
                                    <Route path="create" element={withRouteSuspense(<CreateRequirementPage />)} />
                                    <Route path="requirements/create" element={withRouteSuspense(<RequirementCreateEntry />)} />
                                    <Route path="webhooks" element={withRouteSuspense(<WebhooksPage />)} />
                                    <Route path="agent-mcp" element={withRouteSuspense(<CodriveMcpPage />)} />
                                    {/* 旧地址自动进入新页面，不留两个并行入口 */}
                                    <Route path="agent-mcp/credentials" element={<Navigate to="/agent-mcp?tab=config" replace />} />
                                    <Route path="topics" element={<Navigate to="/" replace />} />
                                    <Route path="creative/topics" element={withRouteSuspense(<CreativeTopicsPage title="议题列表" />)} />
                                    <Route path="creative/topics-statistics" element={withRouteSuspense(<CreativeTopicsStatisticsPage title="议题统计" />)} />
                                    <Route path="topics/:topicId" element={<Navigate to="/" replace />} />
                                    <Route path="groups" element={<Navigate to="/project-space/space-management?tab=groups" replace />} />
                                    <Route path="business-lines" element={<Navigate to="/project-space/space-management?tab=business-lines" replace />} />
                                        <Route path="resource-pool" element={withRouteSuspense(<ResourcePoolPageRoute />)} />
                                    {/* 旧的管理类一级路径：重定向到「管理中心」二级，兼容深链 */}
                                    <Route path="spaces" element={<Navigate to="/admin/spaces" replace />} />
                                    <Route path="role-management" element={<Navigate to="/admin/role-management" replace />} />
                                    <Route path="admin" element={withRouteSuspense(<AdminLayout />)}>
                                        <Route path="resource-pool" element={withRouteSuspense(<ResourcePoolPageRoute />)} />
                                        <Route index element={<Navigate to="spaces" replace />} />
                                        <Route path="spaces" element={withRouteSuspense(<SpacesPageRoute />)} />
                                        <Route path="role-management" element={withRouteSuspense(<RoleManagementPageRoute />)} />
                                    </Route>
                                    <Route path="agent-management" element={withRouteSuspense(<AgentManagementPage />)} />
                                    <Route path="workflows" element={withRouteSuspense(<WorkflowHubPage />)} />
                                    <Route path="workflows/:workflowId" element={withRouteSuspense(<WorkflowEditorPage />)} />
                                    <Route path="metrics" element={withRouteSuspense(<MetricsPageRoute />)} />
                                    <Route path="metrics/tasks" element={withRouteSuspense(<TaskDeliveryPageRoute />)} />
                                    <Route path="release-dashboard" element={withRouteSuspense(<ReleaseDashboardRoute />)} />
                                    <Route path="skills" element={withRouteSuspense(<ProjectSpaceSkillsPage />)} />
                                    <Route path="test-cases" element={withRouteSuspense(<TestCasePage />)} />
                                    <Route path="test-cases/sets/:id" element={withRouteSuspense(<TestCaseMindmapPage />)} />
                                    <Route path="knowledge-bases" element={withRouteSuspense(<ProjectSpaceKnowledgeBasesPage />)} />
                                    <Route path="project-space" element={withRouteSuspense(<ProjectSpaceLayout />)}>
                                        <Route index element={<Navigate to="projects" replace />} />
                                        <Route path="projects" element={withRouteSuspense(<ProjectSpaceProjectsPage />)} />
                                        <Route path="projects/:id" element={withRouteSuspense(<ProjectSpaceProjectsPage />)} />
                                        <Route path="tasks" element={withRouteSuspense(<TaskManagementPage />)} />
                                        <Route path="requirements" element={withRouteSuspense(<RequirementManagementPage />)} />
                                        <Route path="feedbacks" element={withRouteSuspense(<FeedbackCenterPage />)} />
                                        <Route path="feedbacks/:id" element={withRouteSuspense(<FeedbackCenterPage />)} />
                                        <Route path="requirements-v2" element={withRouteSuspense(<RequirementManagementPage />)} />
                                        <Route path="view-management" element={withRouteSuspense(<ViewManagementPage />)}>
                                            <Route path="new" element={null} />
                                        </Route>
                                        <Route path="view-management/:viewId" element={withRouteSuspense(<QueryViewDetailPage />)} />
                                        <Route
                                            path="requirements/:id/work-items/:workItemId"
                                            element={withRouteSuspense(<WorkItemExecutionPageV5 />)}
                                        />
                                        <Route path="requirements/:id/:no?" element={withRouteSuspense(<Board />)} />
                                        <Route path="bugs" element={withRouteSuspense(<ProjectSpaceBugsPage />)} />
                                        <Route path="resource-calendar" element={withRouteSuspense(<ProjectSpaceResourceCalendarPage />)} />
                                        <Route path="resource-calendar/:viewId" element={withRouteSuspense(<ProjectSpaceResourceCalendarPage />)} />
                                        <Route path="sprints" element={withRouteSuspense(<ProjectSpaceSprintsPage />)} />
                                        <Route path="bugs/:id" element={withRouteSuspense(<ProjectSpaceBugsPage />)} />
                                        <Route path="bugs/:id/detail" element={withRouteSuspense(<ProjectSpaceBugDetailPage />)} />
                                        {/* 上下文引擎已提升为全局一级入口；旧深链重定向 */}
                                        <Route path="knowledge-bases" element={<Navigate to="/knowledge-bases" replace />} />
                                        {/* SkillHub 已提升为全局一级入口；旧深链重定向 */}
                                        <Route path="skills" element={<Navigate to="/skills" replace />} />
                                        <Route path="space-management" element={withRouteSuspense(<ProjectSpaceManagementPage />)} />
                                        {/* 模板管理已并入「空间配置」Tab；旧深链重定向 */}
                                        <Route path="templates" element={<Navigate to="/project-space/space-management?tab=templates" replace />} />
                                    </Route>
                                </Route>
                                </Routes>
                            </BrowserRouter>
                        </ErrorBoundary>
                        <Notifications zIndex={APP_OVERLAY_Z_INDEX.notification} />
                        <GlobalPreviewModal />
                        </AntdApp>
                    </ConfigProvider>
                </ThemeProvider>
            </NotificationsProvider>
    );
}
