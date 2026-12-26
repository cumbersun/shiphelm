import { markNavigation } from '@/lib/analytics/navigationUsage';
import { WorkbenchOnboardingProvider } from './workbench/onboarding';
import { setAnalyticsSpaceId } from '@/lib/analytics/spaceContext';
import { analytics, PAGE_EVENTS } from '@/lib/analytics';
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { NotificationsProvider, Notifications, Button, Modal as GateModal } from '@/ui/compat';
import { logout } from '@/api/user';
import { fetchLatestDesktopRelease } from '@/api/desktopReleaseApi';
import { AnnouncementBanner } from './notifications/AnnouncementBanner';
import { NotificationWindowProvider, NotificationWindowHost } from './notifications/NotificationWindow';
import { Outlet, useLocation, useNavigate } from 'react-router-dom';
import ReactMarkdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { findSidebarItemByKey, getSidebarSelectedKey, getVisibleSidebarNav } from './navigation';
import { buildSidebarNavigationTarget, buildSpaceSwitchTarget } from './sidebarNavigationTarget';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { getSpaceConfigurationAccess } from '@/utils/spaceOwnerAccess';
import { canAccessResourcePool } from './admin/resourcePoolAccess';
import { useAppStore } from '@/store/useAppStore';
import { saveSidebarCollapsePref } from '@/store/sidebarCollapsePref';
import { readSidebarGroupCollapsePref, saveSidebarGroupCollapsePref } from '@/store/sidebarGroupCollapsePref';
import { readSelectedProjectSpaceId, saveSelectedProjectSpaceId } from '@/store/selectedProjectSpaceId';
import { useSpacesQuery } from '@/api/spaceApi';
import { useNavigationCapabilitiesQuery } from '@/api/globalNavigationApi';
import { WindowTopBar } from '@/components/WindowTopBar';
import { Sidebar } from '@/components/sidebar';
import { useResponsiveSidebar } from '@/components/sidebar/useResponsiveSidebar';
import { SIDEBAR_COLLAPSED_WIDTH, SIDEBAR_EXPANDED_WIDTH } from '@/components/sidebar/sidebarDimensions';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import frameStyles from '@/ui/ManagementPageFrame.module.css';
import type { AicpDesktopUpdateStatus } from '@/types/desktop';
import { buildCodriverOpenUrl, probeCustomProtocolUrl } from './requirement-lifecycle/cursorDeeplink';
import { CodriveAgentFloatingChrome, CodriveAgentPanel, LimenThreadStreamProvider } from './codrive-agent';
import { useAgentEntryPreferenceStore } from './codrive-agent/agentEntryPreference';
import { useCodriveAgentVisibility } from './codrive-agent/hooks/useCodriveAgentVisibility';
import { useAgentOverlayStore } from './codrive-agent/store/agentOverlayStore';
import { CommandPalette, type CommandPageDefinition } from '@/components/command-palette';
import {
    hasBlockingCommandPaletteDialog,
    isCommandPaletteShortcut,
} from '@/components/command-palette/commandPaletteShortcut';

const OPEN_DESKTOP_DOWNLOAD_EVENT = 'codriver:open-desktop-download';

type ThemeMode = 'light' | 'dark';

type AicpLayoutProps = {
    themeMode: ThemeMode;
    onThemeModeChange: (mode: ThemeMode) => void;
};

type SidebarNavigationState = {
    sidebarSelectedKey?: string;
};

export default function AicpLayout({ themeMode, onThemeModeChange }: AicpLayoutProps) {
    const navigate = useNavigate();
    const location = useLocation();
    const currentUser = useCurrentUserStore((s) => s.user);
    const clearAuth = useCurrentUserStore((s) => s.clearAuth);
    const isAdmin = currentUser?.is_super_admin === true;
    const currentPath = location.pathname;
    const sidebarSelectedKeyOverride = (location.state as SidebarNavigationState | null)?.sidebarSelectedKey;
    const { data: sidebarSpacesData, isFetching: sidebarSpacesFetching } = useSpacesQuery({ page: 1, pageSize: 100 });
    const sidebarSpaces = sidebarSpacesData?.list ?? [];
    const [selectedSpaceId, setSelectedSpaceId] = useState(() => new URLSearchParams(location.search).get('spaceId') ?? readSelectedProjectSpaceId());
    const effectiveSelectedSpaceId = sidebarSpaces.some((space) => space.id === selectedSpaceId)
        ? selectedSpaceId
        : sidebarSpaces[0]?.id ?? '';
    const selectedSpace = sidebarSpaces.find((space) => space.id === effectiveSelectedSpaceId);
    useLayoutEffect(() => {
        if (!sidebarSpacesFetching) setAnalyticsSpaceId(effectiveSelectedSpaceId);
    }, [effectiveSelectedSpaceId, sidebarSpacesFetching]);
    useLayoutEffect(() => () => setAnalyticsSpaceId(null), []);
    const spaceConfigurationAccess = getSpaceConfigurationAccess(currentUser, selectedSpace);
    const canViewSelectedSpaceConfig = spaceConfigurationAccess !== 'none';
    const canViewSystemManagement = isAdmin || selectedSpace?.is_space_admin === true;
    const canViewReleaseDashboard = isAdmin || (currentUser?.admin_space_ids?.length ?? 0) > 0;
    const canViewResourcePool = canAccessResourcePool(isAdmin, currentUser?.is_hr_or_pmo);
    // 用例管理能力位：testCaseAccess 与空间无关（§4.0-5），走无参稳定查询——
    // localStorage 种子使入口与静态菜单同帧渲染，后台校准；不依赖任何空间解析。
    const { data: navigationCapabilities } = useNavigationCapabilitiesQuery();
    const canViewTestCaseManagement = navigationCapabilities?.testCaseAccess?.enabled === true;
    const sidebarVisibility = useMemo(
        () => ({
            showProjectSpaceConfig: canViewSelectedSpaceConfig,
            showSystemManagement: canViewSystemManagement,
            showRoleManagement: canViewSystemManagement,
            showResourcePool: canViewResourcePool,
            showReleaseDashboard: canViewReleaseDashboard,
            showTestCaseManagement: canViewTestCaseManagement,
        }),
        [canViewReleaseDashboard, canViewResourcePool, canViewSelectedSpaceConfig, canViewSystemManagement, canViewTestCaseManagement],
    );
    const preferredCollapsed = useAppStore((s) => s.sidebarCollapsed);
    const setCollapsed = useAppStore((s) => s.setSidebarCollapsed);
    const boardMindmapShellFlush = useAppStore((s) => s.boardMindmapShellFlush);
    const [desktopUpdate, setDesktopUpdate] = useState<AicpDesktopUpdateStatus | null>(null);
    const [updatePromptOpen, setUpdatePromptOpen] = useState(false);
    const [desktopDownloadPromptOpen, setDesktopDownloadPromptOpen] = useState(false);
    const [desktopRelease, setDesktopRelease] = useState<AicpDesktopUpdateStatus['latest'] | null>(null);
    const [desktopReleaseLoading, setDesktopReleaseLoading] = useState(false);
    const [desktopReleaseError, setDesktopReleaseError] = useState<string | null>(null);
    const agentVisible = useCodriveAgentVisibility();
    const agentEntryEnabled = useAgentEntryPreferenceStore((s) => s.enabled);
    const bindAgentEntryUser = useAgentEntryPreferenceStore((s) => s.bindUser);
    const setAgentEntryEnabled = useAgentEntryPreferenceStore((s) => s.setEnabled);
    /** 看板页不推导菜单 key，沿用进入看板前一次非看板路由的选中项 */
    const sidebarSelectionOutsideBoardRef = useRef<string | undefined>(undefined);
    const [collapsedSidebarGroups, setCollapsedSidebarGroups] = useState<Set<string>>(readSidebarGroupCollapsePref);
    const [commandPaletteOpen, setCommandPaletteOpen] = useState(false);
    const [commandPaletteOpenSource, setCommandPaletteOpenSource] = useState<'shortcut' | 'sidebar'>('shortcut');

    const toggleSidebarGroup = (key: string) => {
        setCollapsedSidebarGroups((current) => {
            const next = new Set(current);
            if (next.has(key)) {
                next.delete(key);
            } else {
                next.add(key);
            }
            saveSidebarGroupCollapsePref(next);
            return next;
        });
    };

    const handleToggleAgentEntry = (next: boolean) => {
        setAgentEntryEnabled(next);
        if (!next) {
            useAgentOverlayStore.getState().closeOverlay();
        }
    };

    useEffect(() => {
        bindAgentEntryUser(currentUser?.userId ?? null);
    }, [bindAgentEntryUser, currentUser?.userId]);

    const openCommandPalette = (source: 'shortcut' | 'sidebar') => {
        if (hasBlockingCommandPaletteDialog()) return;
        setCommandPaletteOpenSource(source);
        setCommandPaletteOpen(true);
    };

    useEffect(() => {
        const handleCommandShortcut = (event: KeyboardEvent) => {
            if (!isCommandPaletteShortcut(event)) return;
            event.preventDefault();
            if (commandPaletteOpen) {
                setCommandPaletteOpen(false);
                return;
            }
            openCommandPalette('shortcut');
        };
        window.addEventListener('keydown', handleCommandShortcut, { capture: true });
        return () => window.removeEventListener('keydown', handleCommandShortcut, { capture: true });
    }, [commandPaletteOpen]);

    useEffect(() => {
        const urlSpaceId = new URLSearchParams(location.search).get('spaceId') ?? '';
        if (urlSpaceId && urlSpaceId !== selectedSpaceId) {
            setSelectedSpaceId(urlSpaceId);
        }
    }, [location.search, selectedSpaceId]);

    useEffect(() => {
        const desktop = window.aicpDesktop;
        if (!desktop?.isDesktop) return;
        let mounted = true;
        const applyUpdateStatus = (status: AicpDesktopUpdateStatus | null) => {
            if (!mounted || !status) return;
            setDesktopUpdate(status);
            if (status.updateAvailable && status.latest?.url) {
                setUpdatePromptOpen(true);
            }
        };
        void desktop.getUpdateStatus?.().then((status) => {
            applyUpdateStatus(status);
        });
        const unsubscribe = desktop.onUpdateStatus?.((status) => {
            applyUpdateStatus(status);
        });
        return () => {
            mounted = false;
            unsubscribe?.();
        };
    }, []);

    const updateAvailable = Boolean(desktopUpdate?.updateAvailable && desktopUpdate.latest?.url);
    const updateRequired = Boolean(updateAvailable && desktopUpdate?.required);
    const latestVersion = desktopUpdate?.latest?.version;
    const loadDesktopRelease = async () => {
        setDesktopReleaseLoading(true);
        setDesktopReleaseError(null);
        try {
            const release = await fetchLatestDesktopRelease();
            setDesktopRelease(release);
        } catch (err) {
            setDesktopRelease(null);
            setDesktopReleaseError(err instanceof Error ? err.message : '暂时无法获取桌面版下载信息');
        } finally {
            setDesktopReleaseLoading(false);
        }
    };
    const handleWebDesktopDownloadAction = () => {
        setDesktopDownloadPromptOpen(true);
        if (!desktopRelease && !desktopReleaseLoading) {
            void loadDesktopRelease();
        }
    };
    const handleDownloadDesktopApp = () => {
        if (!desktopRelease?.url) return;
        window.open(desktopRelease.url, '_blank', 'noopener,noreferrer');
    };
    const handleDesktopEntryClick = async () => {
        const deeplink = buildCodriverOpenUrl('/');
        const detected = await probeCustomProtocolUrl(deeplink);
        if (detected) {
            return;
        }
        window.dispatchEvent(new Event(OPEN_DESKTOP_DOWNLOAD_EVENT));
    };
    useEffect(() => {
        const openDesktopDownloadPrompt = () => handleWebDesktopDownloadAction();
        window.addEventListener(OPEN_DESKTOP_DOWNLOAD_EVENT, openDesktopDownloadPrompt);
        return () => window.removeEventListener(OPEN_DESKTOP_DOWNLOAD_EVENT, openDesktopDownloadPrompt);
    }, [desktopRelease, desktopReleaseLoading]);
    const handleUpdateAction = async () => {
        const desktop = window.aicpDesktop;
        if (!desktop?.isDesktop) {
            void handleDesktopEntryClick();
            return;
        }
        if (updateAvailable) {
            setUpdatePromptOpen(true);
            return;
        }
        const status = await desktop.checkUpdate?.();
        if (status) {
            setDesktopUpdate(status);
            if (status.updateAvailable && status.latest?.url) {
                setUpdatePromptOpen(true);
            }
        }
    };
    const handleDownloadUpdate = async () => {
        const desktop = window.aicpDesktop;
        if (!desktop?.isDesktop) return;
        await desktop.openUpdateDownload?.();
        if (!updateRequired) {
            setUpdatePromptOpen(false);
        }
    };

    const isProjectSpaceRoute = currentPath.startsWith('/project-space');
    const isAdminRoute = currentPath === '/admin' || currentPath.startsWith('/admin/');
    const isBoardRoute = currentPath.startsWith('/board/');
    const isAgentManagementRoute = currentPath.startsWith('/agent-management');
    const isWorkflowRoute = currentPath.startsWith('/workflows');
    const isTopicRoute = currentPath.startsWith('/topics');
    const isWorkbenchRoute = currentPath === '/';
    const isSkillHubRoute = currentPath.startsWith('/skills');
    const isMetricsRoute = currentPath.startsWith('/metrics');
    const isReleaseDashboardRoute = currentPath.startsWith('/release-dashboard');
    const isKnowledgeBaseRoute = currentPath.startsWith('/knowledge-base');
    const isAgentMcpRoute = currentPath.startsWith('/agent-mcp');
    const isWebhooksRoute = currentPath === '/webhooks';
    const isTestCaseRoute = currentPath.startsWith('/test-cases');
    const shellContentFlush = currentPath === '/notifications' || isWorkbenchRoute || isProjectSpaceRoute || isAdminRoute || isAgentManagementRoute || isWorkflowRoute || isSkillHubRoute || isTopicRoute || isMetricsRoute || isReleaseDashboardRoute || isKnowledgeBaseRoute || isAgentMcpRoute || isWebhooksRoute || isTestCaseRoute || (isBoardRoute && boardMindmapShellFlush);
    const visibleNav = useMemo(
        () => getVisibleSidebarNav(isAdmin, sidebarVisibility),
        [isAdmin, sidebarVisibility],
    );
    const commandPages = useMemo<CommandPageDefinition[]>(() => {
        const aliasesByPage: Record<string, string[]> = {
            '/': ['首页', '工作台'],
            '/project-space/resource-calendar': ['排期', '日历'],
            '/project-space/sprints': ['迭代', 'Sprint'],
            '/project-space/view-management': ['查询视图'],
            '/skills': ['技能', 'Skill'],
            '/knowledge-bases': ['知识库', '上下文'],
            '/agent-management': ['助手', 'Agent'],
            '/workflows': ['工作流', '流程', 'Workflow'],
        };
        return visibleNav
            .flatMap((node) => node.children ?? [node])
            .filter((node) => !node.key.startsWith('group:'))
            .map((node) => ({
                key: node.key,
                title: node.label,
                spaceAware: node.key.startsWith('/project-space') || node.key === '/admin/role-management' || node.key === '/test-cases',
                aliases: aliasesByPage[node.key],
            }));
    }, [visibleNav]);
    const selectedKey = useMemo(() => {
        if (currentPath.startsWith('/board/')) {
            return sidebarSelectionOutsideBoardRef.current;
        }
        const key = getSidebarSelectedKey(currentPath, sidebarSelectedKeyOverride);
        if (key != null) {
            sidebarSelectionOutsideBoardRef.current = key;
        }
        return key;
    }, [currentPath, sidebarSelectedKeyOverride]);

    // 侧栏菜单的目标地址：普通点击站内跳转，⌘/Ctrl 点击、中键由浏览器按同一地址新开标签页。
    const getMenuHref = (key: string) => {
        const item = findSidebarItemByKey(key);
        if (item?.external && item.href) return item.href;
        // 进入空间相关页面时带上当前选中的空间，沿用 URL / 持久化中的 spaceId
        if (key.startsWith('/project-space') || key === '/creative/topics' || key === '/creative/topics-statistics' || key === '/test-cases') {
            const spaceId = effectiveSelectedSpaceId || new URLSearchParams(location.search).get('spaceId') || readSelectedProjectSpaceId();
            return buildSidebarNavigationTarget(key, spaceId);
        }
        if (key === '/admin/role-management' && effectiveSelectedSpaceId) {
            return `${key}?spaceId=${encodeURIComponent(effectiveSelectedSpaceId)}`;
        }
        return key;
    };

    const handleMenuClick = ({ key }: { key: string }) => {
        const item = findSidebarItemByKey(String(key));
        if (item?.external && item.href) {
            window.open(item.href, '_blank', 'noopener,noreferrer');
            return;
        }
        const path = getMenuHref(String(key));
        markNavigation(path, 'sidebar');
        navigate(path);
    };

    const handleSidebarCollapsedChange = (nextCollapsed: boolean) => {
        setCollapsed(nextCollapsed);
        saveSidebarCollapsePref(nextCollapsed);
    };

    const { collapsed, onCollapsedChange } = useResponsiveSidebar(preferredCollapsed, handleSidebarCollapsedChange, location.pathname);
    const sidebarWidth = collapsed ? SIDEBAR_COLLAPSED_WIDTH : SIDEBAR_EXPANDED_WIDTH;

    const handleSelectSpace = (spaceId: string, source = 'sidebar') => {
        analytics.track(PAGE_EVENTS.SPACE_SWITCH, { space_id: spaceId, source });
        setSelectedSpaceId(spaceId);
        saveSelectedProjectSpaceId(spaceId);
        const target = buildSpaceSwitchTarget(currentPath, getSidebarSelectedKey(currentPath), spaceId);
        if (target) {
            navigate(target);
        }
    };

    const handleLogout = async () => {
        try {
            await logout();
        } catch {
            /* Ignore logout request failure and still clear local auth state */
        } finally {
            try {
                await window.aicpDesktop?.clearAuthSession?.();
            } catch {
                /* Desktop-only cleanup */
            }
            clearAuth();
            navigate('/login', { replace: true });
        }
    };

    return (
        <WorkbenchOnboardingProvider key={currentUser?.userId ?? 'guest'} userId={currentUser?.userId} enabled={visibleNav.some(item => item.key === '/')}>
        <NotificationWindowProvider key={currentUser?.userId ?? 'guest'}><NotificationsProvider>
            <Notifications zIndex={APP_OVERLAY_Z_INDEX.notification} />
            {/* floating（浮窗）/ docked（半屏）两个 LimenAgentOverlay 实例共用同一份
                SDK 消息状态——见 LimenThreadStreamContext 顶部注释，根治"半屏展开
                短暂空白，过一会儿才刷出来"（两个实例各自独立连接、各自重新拉历史）。 */}
            <LimenThreadStreamProvider>
            <div className="app-layout-shell flex h-screen flex-col">
                <WindowTopBar />
                <div className="flex min-h-0 flex-1 overflow-hidden bg-[var(--app-bg)]">
                <Sidebar
                    width={sidebarWidth}
                    collapsed={collapsed}
                    items={visibleNav}
                    selectedKey={selectedKey}
                    currentPath={currentPath}
                    collapsedGroups={collapsedSidebarGroups}
                    spaces={sidebarSpaces}
                    spacesLoading={sidebarSpacesFetching}
                    selectedSpaceId={effectiveSelectedSpaceId}
                    currentUser={currentUser}
                    agentVisible={agentVisible}
                    agentEntryEnabled={agentEntryEnabled}
                    themeMode={themeMode}
                    onCollapsedChange={onCollapsedChange}
                    onToggleGroup={toggleSidebarGroup}
                    onSelectMenu={(key) => handleMenuClick({ key })}
                    getMenuHref={getMenuHref}
                    onSelectSpace={handleSelectSpace}
                    onToggleAgentEntry={handleToggleAgentEntry}
                    onThemeModeChange={onThemeModeChange}
                    onDesktopAction={handleUpdateAction}
                    onLogout={handleLogout}
                    onOpenCommandPalette={() => openCommandPalette('sidebar')}
                />

                {/* 主内容区：正文与 Agent 面板并排；悬浮 chrome 固定定位不占 flex */}
                <div className="flex min-h-0 min-w-0 flex-1">
                    <div className="relative flex min-h-0 min-w-0 flex-1 flex-col">
                        <div className={`${frameStyles.announcementFrame} absolute inset-0 mx-auto flex min-h-0 w-full flex-col`}>
                            <div className={`announcement-workspace flex min-h-0 flex-1 flex-col overflow-y-auto ${shellContentFlush ? 'gap-0' : 'gap-4'}`}>
                                <AnnouncementBanner />
                                <div className="announcement-workspace-content relative flex min-h-0 flex-1 flex-col">
                                    <Outlet />
                                    <NotificationWindowHost />
                                </div>
                            </div>
                        </div>
                    </div>
                    <CodriveAgentPanel />
                </div>

                <DesktopUpdatePrompt
                    open={updatePromptOpen && updateAvailable}
                    required={updateRequired}
                    currentVersion={desktopUpdate?.currentVersion}
                    latestVersion={latestVersion}
                    releaseNotes={desktopUpdate?.latest?.releaseNotes}
                    onClose={() => setUpdatePromptOpen(false)}
                    onDownload={handleDownloadUpdate}
                />
                <DesktopDownloadPrompt
                    open={desktopDownloadPromptOpen}
                    release={desktopRelease}
                    loading={desktopReleaseLoading}
                    error={desktopReleaseError}
                    onRetry={() => void loadDesktopRelease()}
                    onClose={() => setDesktopDownloadPromptOpen(false)}
                    onDownload={handleDownloadDesktopApp}
                />
                <CommandPalette
                    open={commandPaletteOpen}
                    onOpenChange={setCommandPaletteOpen}
                    currentSpaceId={effectiveSelectedSpaceId}
                    currentSpaceName={selectedSpace?.name}
                    userId={currentUser?.userId}
                    pages={commandPages}
                    spaces={sidebarSpaces}
                    onSelectSpace={setSelectedSpaceId}
                    onSwitchSpace={id => handleSelectSpace(id, 'cmdk')}
                    openSource={commandPaletteOpenSource}
                />
                {/* 悬浮球 / 上新引导（fixed，不占主栏 flex） */}
                <CodriveAgentFloatingChrome />
            </div>
        </div>
        </LimenThreadStreamProvider>
        </NotificationsProvider></NotificationWindowProvider>
        </WorkbenchOnboardingProvider>
    );
}

function DesktopUpdatePrompt({
    open,
    required,
    currentVersion,
    latestVersion,
    releaseNotes,
    onClose,
    onDownload,
}: {
    open: boolean;
    required: boolean;
    currentVersion?: string;
    latestVersion?: string;
    releaseNotes?: string;
    onClose: () => void;
    onDownload: () => void | Promise<void>;
}) {
    const normalizedCurrent = formatDisplayVersion(currentVersion);
    const normalizedLatest = formatDisplayVersion(latestVersion);

    return (
        <GateModal
            opened={open}
            onClose={required ? () => undefined : onClose}
            title="发现新版本"
            type="md"
            withCloseButton={!required}
            closeOnClickOutside={!required}
            closeOnEscape={!required}
            styles={{ content: { width: 560, maxWidth: 'calc(100vw - 48px)' } }}
        >
            <div className="space-y-3 text-[13px] text-[var(--app-text)]">
                <div className="grid grid-cols-[72px_1fr] gap-x-3 gap-y-1 rounded-md border border-solid border-[var(--app-border)] bg-[var(--app-surface-alt)] px-3 py-2">
                    <div className="text-[var(--app-text-muted)]">当前版本</div>
                    <div className="font-medium">{normalizedCurrent}</div>
                    <div className="text-[var(--app-text-muted)]">最新版本</div>
                    <div className="font-medium">{normalizedLatest}</div>
                </div>
                <div className={`rounded-md px-3 py-2 ${required ? 'bg-red-500/10 text-red-500' : 'bg-[var(--app-accent-soft)] text-[var(--app-accent)]'}`}>
                    {required ? '当前版本不可使用，请下载并安装最新版本后继续使用。' : '本次更新不影响当前版本继续使用，可稍后更新。'}
                </div>
                {releaseNotes && (
                    <div className="
                        max-h-[320px] overflow-y-auto rounded-md border border-solid border-[var(--app-border)] bg-[var(--app-surface)] px-4 py-3 text-[var(--app-text)]
                        text-[13px] leading-6
                        [&_h1]:mb-2 [&_h1]:text-[17px] [&_h1]:font-semibold
                        [&_h2]:mb-1.5 [&_h2]:mt-3 [&_h2]:text-[14px] [&_h2]:font-semibold
                        [&_h3]:mb-1 [&_h3]:mt-2 [&_h3]:text-[13px] [&_h3]:font-semibold
                        [&_p]:mb-2 [&_p:last-child]:mb-0
                        [&_ul]:mb-2 [&_ul]:list-disc [&_ul]:pl-5
                        [&_ol]:mb-2 [&_ol]:list-decimal [&_ol]:pl-5
                        [&_li]:mb-1
                        [&_strong]:font-semibold
                        [&_code]:rounded [&_code]:bg-black/10 [&_code]:px-1
                    ">
                        <ReactMarkdown
                            remarkPlugins={[remarkGfm]}
                            components={{
                                a({ children, href }) {
                                    return <a href={href} target="_blank" rel="noreferrer noopener" className="text-[var(--app-accent)]">{children}</a>;
                                },
                            }}
                        >
                            {releaseNotes}
                        </ReactMarkdown>
                    </div>
                )}
            </div>
            <GateModal.Footer className="flex w-full justify-end gap-2">
                {!required && (
                    <Button type="secondary" h={32} radius={6} onClick={onClose}>稍后</Button>
                )}
                <Button type={required ? 'red' : 'primary'} h={32} radius={6} onClick={() => void onDownload()}>下载更新</Button>
            </GateModal.Footer>
        </GateModal>
    );
}

function formatDisplayVersion(version: string | undefined): string {
    if (!version) return '-';
    return version.startsWith('v') ? version : `v${version}`;
}

function DesktopDownloadPrompt({
    open,
    release,
    loading,
    error,
    onRetry,
    onClose,
    onDownload,
}: {
    open: boolean;
    release: AicpDesktopUpdateStatus['latest'] | null;
    loading: boolean;
    error: string | null;
    onRetry: () => void | Promise<void>;
    onClose: () => void;
    onDownload: () => void;
}) {
    return (
        <GateModal
            opened={open}
            onClose={onClose}
            type="md"
            withHeader={false}
            withCloseButton
            closeOnClickOutside
            closeOnEscape
            data-node-id="978:83159"
            styles={{
                content: { width: 588, maxWidth: 'calc(100vw - 48px)', flex: '0 0 588px', borderRadius: 12, boxShadow: '0 4px 14px rgba(0, 0, 0, 0.08)' },
                body: { padding: 0 },
                overlay: { background: 'var(--color-bg-mask, rgba(0, 0, 0, 0.5))' },
            }}
        >
            <GateModal.Header className="flex w-full items-start gap-4 px-8 pb-4 pt-8">
                <h2 className="m-0 min-w-0 flex-1 text-[20px] font-semibold leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">下载桌面版</h2>
            </GateModal.Header>
            <div className="flex h-[226px] flex-col gap-4 overflow-hidden px-8 pb-4 pt-2">
                <div className="rounded-xl bg-[var(--color-cmpt-input,var(--app-surface-alt))] p-4 text-[14px] font-medium leading-[1.5] text-[var(--color-text-text-primary,var(--app-text))]">
                    Codriver 桌面版包含本地网关和 Bridge，安装后可以使用工作台、本地项目协作和桌面更新能力。
                </div>
                {release && (
                    <div className="flex flex-col gap-3 rounded-lg border border-solid border-[var(--color-line-border-subtle,var(--app-border))] p-4 text-[14px] leading-[1.3]">
                        <div className="flex items-center justify-between gap-4">
                            <span className="text-[var(--color-text-text-secondary,var(--app-text-muted))]">最新版本</span>
                            <span className="font-medium text-[var(--color-text-text-primary,var(--app-text))]">{formatDisplayVersion(release.version)}</span>
                        </div>
                        <div className="flex items-center justify-between gap-4">
                            <span className="text-[var(--color-text-text-secondary,var(--app-text-muted))]">安装包</span>
                            <span className="min-w-0 truncate text-right font-medium text-[var(--color-text-text-primary,var(--app-text))]">{release.fileName ?? 'Codriver.dmg'}</span>
                        </div>
                    </div>
                )}
                {error && <div className="text-[12px] leading-[1.3] text-[var(--color-text-text-error,var(--app-danger))]">{error}</div>}
                {!error && <div className="text-[12px] leading-[1.3] text-[var(--color-text-text-secondary,var(--app-text-muted))]">当前提供 macOS Apple Silicon 版本。</div>}
            </div>
            <GateModal.Footer className="flex w-full justify-end gap-3 px-8 pb-8 pt-4">
                <Button type="secondary" radius="999px" onClick={onClose} styles={{ root: { height: 40, paddingInline: 20 }, label: { fontSize: 14, fontWeight: 500, lineHeight: 1.3 } }}>取消</Button>
                {error ? (
                    <Button type="primary" radius="999px" onClick={() => void onRetry()} styles={{ root: { height: 40, paddingInline: 20 }, label: { fontSize: 14, fontWeight: 500, lineHeight: 1.3 } }}>重试</Button>
                ) : (
                    <Button type="primary" radius="999px" disabled={loading || !release?.url} onClick={onDownload} styles={{ root: { height: 40, paddingInline: 20 }, label: { fontSize: 14, fontWeight: 500, lineHeight: 1.3 } }}>
                        {loading ? '获取中…' : '下载macOS版'}
                    </Button>
                )}
            </GateModal.Footer>
        </GateModal>
    );
}
