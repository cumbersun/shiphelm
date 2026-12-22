import { IconLayoutSidebarLeftCollapse, IconLayoutSidebarRightCollapse } from '@/ui/icons';
import codriveLogoUrl from '@/assets/logo.png';

type SidebarHeaderProps = {
    collapsed: boolean;
    onCollapsedChange: (collapsed: boolean) => void;
};

export function SidebarHeader({ collapsed, onCollapsedChange }: SidebarHeaderProps) {
    return (
        <div
            className="sidebar-header relative flex h-[52px] shrink-0 items-center overflow-hidden"
            data-collapsed={collapsed}
            data-node-id={collapsed ? '3464:417408' : '3464:417283'}
        >
            <div
                title="Gate Codrive"
                className="sidebar-brand absolute left-[15px] flex items-center gap-1.5 whitespace-nowrap"
                aria-label="Gate Codrive"
            >
                <img src={codriveLogoUrl} alt="" aria-hidden className="h-5 w-5 shrink-0 object-contain" draggable={false} />
                <div aria-hidden={collapsed || undefined} className="sidebar-brand-name text-[14px] font-bold leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">
                    Gate Codrive
                </div>
            </div>
            <button
                type="button"
                title={collapsed ? '展开侧边栏' : '折叠侧边栏'}
                aria-label={collapsed ? '展开侧边栏' : '折叠侧边栏'}
                aria-expanded={!collapsed}
                onClick={() => onCollapsedChange(!collapsed)}
                className="sidebar-collapse-button absolute flex size-6 shrink-0 cursor-pointer items-center justify-center rounded-1 p-1 text-[var(--color-text-text-secondary)]"
                data-node-id={collapsed ? '3760:45372' : '3464:417287'}
            >
                <IconLayoutSidebarLeftCollapse size={16} stroke={1.5} className="sidebar-toggle-glyph" data-active={!collapsed} aria-hidden="true" />
                <IconLayoutSidebarRightCollapse size={16} stroke={1.5} className="sidebar-toggle-glyph" data-active={collapsed} aria-hidden="true" />
            </button>
        </div>
    );
}
