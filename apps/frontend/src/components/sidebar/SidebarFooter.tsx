import { useState } from 'react';
import { Avatar, Switch } from '@gate/gate-ui';
import { PopupMenu } from '@/ui/PopupMenu';
import { GatewayProxyCollapsedButton } from '@/components/GatewayProxyPanel';
import type { SsoUser } from '@/store/useCurrentUserStore';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import { useNavigate } from 'react-router-dom';
import { Webhook } from 'lucide-react';
import { SidebarAgentIcon, SidebarDownloadIcon, SidebarLogoutIcon, SidebarThemeIcon } from './SidebarFooterIcons';

type ThemeMode = 'light' | 'dark';

type SidebarFooterProps = {
    collapsed: boolean;
    currentUser: SsoUser | null;
    agentVisible: boolean;
    agentEntryEnabled: boolean;
    themeMode: ThemeMode;
    onToggleAgentEntry: (enabled: boolean) => void;
    onThemeModeChange: (mode: ThemeMode) => void;
    onDesktopAction: () => void | Promise<void>;
    onLogout: () => void | Promise<void>;
};

export function SidebarFooter({
    collapsed,
    currentUser,
    agentVisible,
    agentEntryEnabled,
    themeMode,
    onToggleAgentEntry,
    onThemeModeChange,
    onDesktopAction,
    onLogout,
}: SidebarFooterProps) {
    const navigate = useNavigate();
    const [open, setOpen] = useState(false);
    const username = currentUser?.username ?? '加载中…';
    const department = currentUser?.department || 'GT Global';
    const nextTheme = themeMode === 'dark' ? 'light' : 'dark';
    const themeLabel = nextTheme === 'dark' ? '切换为深色' : '切换为浅色';

    return (
        <div
            className={`shrink-0 ${collapsed ? 'box-border flex w-full flex-col items-center gap-4 px-2 py-2' : 'flex w-[200px] items-center justify-center gap-2 p-2'}`}
            data-node-id={collapsed ? '3464:417433' : '3464:417336'}
        >
            {collapsed && <GatewayProxyCollapsedButton />}
            <PopupMenu open={open} onOpenChange={setOpen}>
                <PopupMenu.Trigger>
                    <button
                        type="button"
                        aria-label="个人菜单"
                        title={`个人菜单 · ${username}`}
                        className={`sidebar-profile-trigger ${collapsed ? 'sidebar-profile-trigger-collapsed' : ''}`}
                    >
                        <Avatar size={collapsed ? 22 : 28} src={currentUser?.avatarUrl || undefined} name={currentUser?.username} className="shrink-0" />
                        {!collapsed && (
                            <span className="min-w-0 flex-1 text-left">
                                <span className="block truncate text-[12px] font-medium leading-[1.3]">{username}</span>
                                <span className="block truncate text-[11px] leading-[1.3] text-[var(--color-text-text-secondary)]">{department}</span>
                            </span>
                        )}
                    </button>
                </PopupMenu.Trigger>
                <PopupMenu.Content
                    side="top"
                    align="start"
                    sideOffset={8}
                    aria-label="个人菜单"
                    classNames={{ content: 'sidebar-submenu sidebar-profile-menu' }}
                    styles={{ content: { zIndex: APP_OVERLAY_Z_INDEX.globalNavigation } }}
                    popupRender={() => (
                        <>
                            <div className="sidebar-profile-info" data-node-id="3464:417702">
                                <Avatar size={36} src={currentUser?.avatarUrl || undefined} name={currentUser?.username} className="shrink-0" />
                                <div className="min-w-0 flex-1">
                                    <div title={username} className="sidebar-profile-name">{username}</div>
                                    <div title={department} className="sidebar-profile-department">{department}</div>
                                </div>
                            </div>
                            <div className="sidebar-submenu-items">
                                {agentVisible && (
                                    <div
                                        className="sidebar-submenu-item sidebar-profile-agent"
                                        onClick={() => onToggleAgentEntry(!agentEntryEnabled)}
                                    >
                                        <span className="sidebar-submenu-icon"><SidebarAgentIcon /></span>
                                        <span className="sidebar-submenu-label">显示 Abee 助手</span>
                                        {/* Isolate the native switch's label/input clicks from the row action. */}
                                        <span className="sidebar-profile-switch" onClick={(event) => event.stopPropagation()}>
                                            <Switch
                                                aria-label="显示 Abee 助手"
                                                checked={agentEntryEnabled}
                                                onChange={(event) => onToggleAgentEntry(event.target.checked)}
                                            />
                                        </span>
                                    </div>
                                )}
                                <button type="button" className="sidebar-submenu-item" onClick={() => { setOpen(false); navigate('/webhooks'); }}>
                                    <span className="sidebar-submenu-icon"><Webhook className="size-4" strokeWidth={1.8} aria-hidden /></span>
                                    <span className="sidebar-submenu-label">Webhook</span>
                                </button>
                                <button type="button" className="sidebar-submenu-item" onClick={() => onThemeModeChange(nextTheme)}>
                                    <span className="sidebar-submenu-icon"><SidebarThemeIcon mode={nextTheme} /></span>
                                    <span className="sidebar-submenu-label">{themeLabel}</span>
                                </button>
                                <button type="button" className="sidebar-submenu-item" onClick={() => { setOpen(false); void onDesktopAction(); }}>
                                    <span className="sidebar-submenu-icon"><SidebarDownloadIcon /></span>
                                    <span className="sidebar-submenu-label">下载客户端</span>
                                </button>
                                <button type="button" className="sidebar-submenu-item sidebar-profile-logout" onClick={() => { setOpen(false); void onLogout(); }}>
                                    <span className="sidebar-submenu-icon"><SidebarLogoutIcon /></span>
                                    <span className="sidebar-submenu-label">退出登录</span>
                                </button>
                            </div>
                        </>
                    )}
                />
            </PopupMenu>
            {!collapsed && <GatewayProxyCollapsedButton />}
        </div>
    );
}
