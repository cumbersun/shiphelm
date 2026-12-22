import type { SidebarNavItem } from '@/views/navigation';
import { SidebarMenuItemIcon } from './SidebarMenuItemIcon';
import { handleSidebarLinkClick } from './sidebarLink';

type SidebarMenuItemProps = {
    item: SidebarNavItem;
    selected: boolean;
    onSelect: (key: string) => void;
    getHref?: (key: string) => string;
};

export function SidebarMenuItem({ item, selected, onSelect, getHref }: SidebarMenuItemProps) {
    return (
        <a
            data-workbench-tour={item.key === '/' ? 'entry' : undefined}
            href={getHref?.(item.key) ?? item.key}
            aria-current={selected ? 'page' : undefined}
            onClick={(event) => handleSidebarLinkClick(event, () => onSelect(item.key))}
            className="block w-full cursor-pointer px-2 py-0.5 no-underline"
        >
            <div data-sidebar-glide-row className={`sidebar-menu-item flex h-8 w-full items-center gap-2 rounded-lg px-2 text-left text-[13px] font-normal leading-[1.3] transition-colors hover:bg-[var(--color-bg-tertiary)] ${
                selected
                    ? 'bg-[var(--color-bg-tertiary)] text-[var(--color-text-text-primary,var(--app-text))]'
                    : 'text-[var(--color-text-text-primary,var(--app-text))]'
            }`}>
                <SidebarMenuItemIcon itemKey={item.key} fallback={item.icon} />
                <span className="min-w-0 flex-1 truncate">{item.label}</span>
            </div>
        </a>
    );
}
