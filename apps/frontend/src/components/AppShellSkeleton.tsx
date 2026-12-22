import { Skeleton } from '@gate/gate-ui';
import { useLocation } from 'react-router-dom';
import { WindowTopBar } from '@/components/WindowTopBar';
import { readSidebarCollapsePref } from '@/store/sidebarCollapsePref';
import { ManagementListCardSkeleton } from '@/ui/ManagementSkeleton';
import { SIDEBAR_COLLAPSED_WIDTH, SIDEBAR_EXPANDED_WIDTH } from '@/components/sidebar/sidebarDimensions';
import { PageHeader } from '@/ui/PageHeader';
import { QueryViewHeaderSkeleton } from '@/components/QueryViewHeaderSkeleton';
import projectFrameStyles from '@/views/project-space/ProjectSpaceManagementRenewal.module.css';
import projectStyles from '@/views/project-space/ProjectManagementPage.module.css';
import queryViewStyles from '@/views/project-space/QueryViewDetailPage.module.css';
import requirementStyles from '@/views/project-space/RequirementManagementPage.module.css';
import { WorkbenchPageSkeleton } from '@/views/workbench/board/WorkbenchSkeleton';
import { NotificationPageSkeleton } from '@/views/notifications/NotificationSkeleton';
import '@/components/sidebar/sidebar.css';

// Only routes that use the management page frame belong here; standalone details
// and editors keep their own layout. Match exact paths to avoid catching them.
const MANAGEMENT_PAGE_TITLES: Record<string, string> = {
    '/project-space/requirements': '需求管理',
    '/project-space/requirements-v2': '需求管理',
    '/project-space/tasks': '任务管理',
    '/project-space/bugs': 'BUG管理',
    '/project-space/resource-calendar': '资源日历',
    '/project-space/sprints': '迭代管理',
    '/project-space/view-management': '视图管理',
    '/project-space/view-management/new': '视图管理',
    '/project-space/space-management': '空间配置',
    '/admin/spaces': '空间管理',
    '/admin/role-management': '角色管理',
    '/agent-management': 'AgentHub',
    '/agent-mcp': 'MCP',
    '/webhooks': 'Webhook',
    '/metrics': '数据与度量',
    '/metrics/tasks': '任务度量',
    '/release-dashboard': '发布看板',
    '/test-cases': '用例管理',
    '/knowledge-bases': 'Nexus上下文引擎',
    '/skills': 'SkillHub',
};

/**
 * 内容区骨架：工作台和管理页沿用实页外框，其他路由保留原有占位。
 *
 * 两处复用：鉴权期间的整壳骨架，以及路由懒加载的 Suspense fallback——
 * 后者渲染在 Layout 的 Outlet 位置，顶栏与侧栏已经在了，只缺内容区。
 * 几何参数取自 PageHeader 的 management 变体与管理页列表容器，
 * 真实页面渲染出来时不跳布局。
 */
export function AppContentSkeleton() {
    const { pathname } = useLocation();
    if (pathname === '/notifications') return <NotificationPageSkeleton />;
    if (pathname === '/') {
        return <WorkbenchPageSkeleton />;
    }

    const isProjectPage = pathname === '/project-space/projects' || pathname.startsWith('/project-space/projects/');
    const isQueryViewDetail = /^\/project-space\/view-management\/(?!new(?:\/|$))[^/]+$/.test(pathname);
    // 任务页、空间配置页直接复用需求页的外框样式。
    const isRequirementList = pathname === '/project-space/requirements' || pathname === '/project-space/requirements-v2' || pathname === '/project-space/tasks' || pathname === '/project-space/space-management';
    const isBugListDetail = /^\/project-space\/bugs\/[^/]+$/.test(pathname);
    const isCalendarDetail = /^\/project-space\/resource-calendar\/[^/]+$/.test(pathname);
    const title = MANAGEMENT_PAGE_TITLES[pathname]
        ?? (isProjectPage ? '项目管理' : isQueryViewDetail ? '视图详情' : isBugListDetail ? 'BUG管理' : isCalendarDetail ? '资源日历' : undefined);
    if (title) {
        // Requirement pages own their theme tokens and responsive body spacing.
        // Reuse both frames directly so loading cannot drift when either changes.
        const frame = isRequirementList ? requirementStyles : projectFrameStyles;
        const bodyStyles = isRequirementList ? '' : isQueryViewDetail ? queryViewStyles.body : projectStyles.body;
        return (
            <div className={`flex min-h-0 min-w-0 flex-1 flex-col ${frame.page} project-space-renewal-page`}>
                <div className={frame.surface}>
                    {isQueryViewDetail ? <QueryViewHeaderSkeleton className={frame.header} /> : <PageHeader title={title} showIcon={false} variant="management" className={frame.header} />}
                    <div className={`flex min-h-0 flex-1 flex-col overflow-hidden ${frame.body} ${bodyStyles}`}>
                        <ManagementListCardSkeleton />
                    </div>
                </div>
            </div>
        );
    }

    return (
        <div className="flex min-h-0 min-w-0 flex-1 flex-col bg-[var(--color-bg-secondary,var(--app-surface-alt))]">
            <div className="flex h-[50px] shrink-0 items-center bg-[var(--color-bg-primary,var(--app-surface))] px-4">
                <Skeleton w={96} h={16} />
            </div>
            <div className="flex min-h-0 min-w-0 flex-1 p-4">
                <ManagementListCardSkeleton />
            </div>
        </div>
    );
}

/**
 * 鉴权期间的应用外框骨架。
 *
 * AuthGuard 在 /api/user/me 返回前不渲染任何子内容（避免并发请求触发多次 401），
 * 这段时间若整屏空白，用户信息到位后会出现「空白 → 完整框架」的跳变。
 * 骨架按与 Layout + 管理页一致的几何结构占位：顶栏 + 左侧栏 + （标题栏 + 列表卡片）。
 * 侧栏宽度取用户持久化的折叠偏好，避免框架出现时宽度再跳一次。
 */
export function AppShellSkeleton() {
    const sidebarWidth = readSidebarCollapsePref() ? SIDEBAR_COLLAPSED_WIDTH : SIDEBAR_EXPANDED_WIDTH;

    return (
        <div className="app-layout-shell flex h-screen flex-col">
            <WindowTopBar />
            <div className="flex min-h-0 flex-1 overflow-hidden bg-[var(--app-bg)]">
                <div
                    aria-hidden
                    style={{
                        width: sidebarWidth,
                        flex: `0 0 ${sidebarWidth}`,
                    }}
                    className="app-sidebar min-h-0 shrink-0"
                />

                <AppContentSkeleton />
            </div>
        </div>
    );
}
