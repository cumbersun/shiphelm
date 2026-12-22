import { useId, type CSSProperties } from 'react';
import type { ManagedSpace } from '@/api/spaceApi';
import type { SsoUser } from '@/store/useCurrentUserStore';
import type { SidebarNavItem } from '@/views/navigation';
import { SidebarFooter } from './SidebarFooter';
import { SidebarHeader } from './SidebarHeader';
import { SidebarNavigation } from './SidebarNavigation';
import { SidebarSpaceSelect } from './SidebarSpaceSelect';
import { CommandPaletteSearchButton } from '@/components/command-palette';
import './sidebar.css';
import { SidebarNotifications } from './SidebarNotifications';
import { SidebarMenuItem } from './SidebarMenuItem';
import { handleSidebarLinkClick } from './sidebarLink';

type ThemeMode = 'light' | 'dark';

type SidebarProps = {
    width: string;
    collapsed: boolean;
    items: SidebarNavItem[];
    selectedKey?: string;
    currentPath: string;
    collapsedGroups: Set<string>;
    spaces: ManagedSpace[];
    spacesLoading: boolean;
    selectedSpaceId: string;
    currentUser: SsoUser | null;
    agentVisible: boolean;
    agentEntryEnabled: boolean;
    themeMode: ThemeMode;
    onCollapsedChange: (collapsed: boolean) => void;
    onToggleGroup: (key: string) => void;
    onSelectMenu: (key: string) => void;
    getMenuHref?: (key: string) => string;
    onSelectSpace: (spaceId: string) => void;
    onToggleAgentEntry: (enabled: boolean) => void;
    onThemeModeChange: (mode: ThemeMode) => void;
    onDesktopAction: () => void | Promise<void>;
    onLogout: () => void | Promise<void>;
    onOpenCommandPalette: () => void;
};

export function Sidebar({
    width,
    collapsed,
    items,
    selectedKey,
    currentPath,
    collapsedGroups,
    spaces,
    spacesLoading,
    selectedSpaceId,
    currentUser,
    agentVisible,
    agentEntryEnabled,
    themeMode,
    onCollapsedChange,
    onToggleGroup,
    onSelectMenu,
    getMenuHref,
    onSelectSpace,
    onToggleAgentEntry,
    onThemeModeChange,
    onDesktopAction,
    onLogout,
    onOpenCommandPalette,
}: SidebarProps) {
    const workbenchItem = items.find((item) => item.key === '/');
    const navigationItems = items.filter((item) => item.key !== '/');
    const iconGradientId = `sidebar-icon-${useId().replace(/:/g, '')}`;
    return (
        <div
            style={{
                width,
                flex: '0 0 auto',
                '--sidebar-selected-icon': `url(#${iconGradientId})`,
            } as CSSProperties}
            className="app-sidebar relative min-h-0 shrink-0 overflow-hidden"
            data-app-sidebar
            data-collapsed={collapsed}
        >
            <svg width="0" height="0" className="absolute" aria-hidden focusable="false">
                <defs>
                    {/* Fixed icon coordinates keep gradients visible on zero-height/width line paths. */}
                    <linearGradient id={iconGradientId} gradientUnits="userSpaceOnUse" x1="0" y1="0" x2="24" y2="24">
                        <stop offset="0%" stopColor="#00C3B3" />
                        <stop offset="75%" stopColor="#00C3B3" />
                        <stop offset="100%" stopColor="#0097E8" />
                    </linearGradient>
                </defs>
            </svg>
            <div className="flex h-full min-h-0 flex-col py-[16px] text-[var(--color-text-text-primary,var(--app-text))]">
                <SidebarHeader collapsed={collapsed} onCollapsedChange={onCollapsedChange} />
                <div className={`sidebar-quick-actions ${collapsed ? 'is-collapsed' : ''}`}>
                    {workbenchItem && !collapsed && (
                        <SidebarMenuItem item={workbenchItem} selected={selectedKey === workbenchItem.key} onSelect={onSelectMenu} getHref={getMenuHref} />
                    )}
                    <CommandPaletteSearchButton collapsed={collapsed} onClick={onOpenCommandPalette} />
                    <SidebarNotifications collapsed={collapsed} selected={currentPath === '/notifications'} />
                    {workbenchItem && collapsed && (
                        <a
                            data-workbench-tour="entry"
                            className="sidebar-workbench-collapsed sidebar-collapsed-trigger no-underline"
                            href={getMenuHref?.(workbenchItem.key) ?? workbenchItem.key}
                            aria-label={workbenchItem.label}
                            title={workbenchItem.label}
                            aria-current={selectedKey === workbenchItem.key ? 'page' : undefined}
                            onClick={(event) => handleSidebarLinkClick(event, () => onSelectMenu(workbenchItem.key))}
                        >
                            <span aria-hidden="true" className="sidebar-collapsed-icon flex size-[18px] items-center justify-center [&>span]:!size-[18px] [&_svg]:!size-[18px]">{workbenchItem.icon}</span>
                            <span className="sidebar-collapsed-label">{workbenchItem.collapsedLabel ?? workbenchItem.label}</span>
                        </a>
                    )}
                </div>
                <SidebarNavigation
                    selectedIconPaint={`url(#${iconGradientId})`}
                    collapsed={collapsed}
                    items={navigationItems}
                    selectedKey={selectedKey}
                    currentPath={currentPath}
                    collapsedGroups={collapsedGroups}
                    currentSpaceLabel={spaces.find((space) => space.id === selectedSpaceId)?.name
                        ?? (spacesLoading ? '加载中…' : '未选择空间')}
                    spaceSelect={(
                        <SidebarSpaceSelect
                            spaces={spaces}
                            loading={spacesLoading}
                            selectedId={selectedSpaceId}
                            onSelect={onSelectSpace}
                        />
                    )}
                    onToggleGroup={onToggleGroup}
                    onSelect={onSelectMenu}
                    getHref={getMenuHref}
                />
                <SidebarFooter
                    collapsed={collapsed}
                    currentUser={currentUser}
                    agentVisible={agentVisible}
                    agentEntryEnabled={agentEntryEnabled}
                    themeMode={themeMode}
                    onToggleAgentEntry={onToggleAgentEntry}
                    onThemeModeChange={onThemeModeChange}
                    onDesktopAction={onDesktopAction}
                    onLogout={onLogout}
                />
            </div>
        </div>
    );
}
