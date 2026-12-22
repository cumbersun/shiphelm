import { useEffect, useRef, useState, type CSSProperties, type ReactNode } from 'react';
import type { SidebarNavItem } from '@/views/navigation';
import { PopupMenu } from '@/ui/PopupMenu';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import { SidebarMenuGroup } from './SidebarMenuGroup';
import { SidebarMenuItem } from './SidebarMenuItem';
import { SidebarMenuItemIcon } from './SidebarMenuItemIcon';
import { SidebarGlide } from './SidebarGlide';
import { handleSidebarLinkClick } from './sidebarLink';

type SidebarNavigationProps = {
    collapsed: boolean;
    items: SidebarNavItem[];
    selectedKey?: string;
    selectedIconPaint?: string;
    currentPath: string;
    collapsedGroups: Set<string>;
    spaceSelect: ReactNode;
    currentSpaceLabel?: string;
    onToggleGroup: (key: string) => void;
    onSelect: (key: string) => void;
    /** 菜单项链接地址，供 ⌘/Ctrl 点击、中键在新标签页打开；缺省用菜单 key。 */
    getHref?: (key: string) => string;
};

export function SidebarNavigation({
    collapsed,
    items,
    selectedKey,
    selectedIconPaint,
    currentPath,
    collapsedGroups,
    spaceSelect,
    currentSpaceLabel = '未选择空间',
    onToggleGroup,
    onSelect,
    getHref,
}: SidebarNavigationProps) {
    const hrefOf = (key: string) => getHref?.(key) ?? key;
    const [openGroup, setOpenGroup] = useState<string | null>(null);
    const closeTimer = useRef<ReturnType<typeof setTimeout>>();
    const hoverOpenedGroups = useRef(new Set<string>());
    const popupRef = useRef<HTMLElement | null>(null);
    const cancelHoverClose = () => {
        clearTimeout(closeTimer.current);
        closeTimer.current = undefined;
    };
    const scheduleHoverClose = (key: string) => {
        cancelHoverClose();
        if (!hoverOpenedGroups.current.has(key)) return;
        closeTimer.current = setTimeout(() => {
            setOpenGroup((previous) => previous === key ? null : previous);
        }, 200);
    };
    const focusPopup = () => {
        const entry = popupRef.current?.querySelector<HTMLElement>('[aria-current="page"]')
            ?? popupRef.current?.querySelector<HTMLElement>('.sidebar-submenu-item');
        entry?.focus();
    };
    useEffect(() => {
        cancelHoverClose();
        setOpenGroup(null);
        return cancelHoverClose;
    }, [collapsed, currentPath, selectedKey]);
    const isCurrent = (key: string) => selectedKey ? key === selectedKey
        : currentPath === key || (key !== '/' && currentPath.startsWith(`${key}/`));

    if (collapsed) {
        return (
            <SidebarGlide className="sidebar-navigation sidebar-navigation-collapsed mt-2 flex min-h-0 flex-1 flex-col items-center overflow-x-hidden overflow-y-auto" data-node-id="3464:417410">
                {items.map((item) => {
                    const children = item.key === 'group:space'
                        ? item.children
                        : item.children?.filter((child) => child.key !== '/project-space/space-management');
                    const hasPopup = (children?.length ?? 0) > 1;
                    const destination = children?.length === 1 ? children[0] : item;
                    const active = hasPopup ? children!.some((child) => isCurrent(child.key)) : isCurrent(destination.key);
                    const triggerContent = (
                        <>
                            <span aria-hidden="true" className="sidebar-collapsed-icon flex size-[18px] items-center justify-center [&>span]:!size-[18px] [&_svg]:!size-[18px] [&_path]:!opacity-100 [&_g]:!opacity-100">
                                {destination.icon}
                            </span>
                            <span className="sidebar-collapsed-label">{destination.collapsedLabel ?? destination.label}</span>
                        </>
                    );
                    const trigger = hasPopup ? (
                        <button
                            type="button"
                            data-sidebar-glide-row
                            aria-label={destination.label}
                            data-current-group={active ? 'true' : undefined}
                            title={destination.label}
                            className="sidebar-collapsed-trigger"
                            onPointerEnter={(event) => {
                                if (event.pointerType !== 'mouse') return;
                                cancelHoverClose();
                                if (openGroup !== item.key) {
                                    hoverOpenedGroups.current.add(item.key);
                                    setOpenGroup(item.key);
                                }
                            }}
                            onPointerLeave={(event) => {
                                if (event.pointerType === 'mouse') scheduleHoverClose(item.key);
                            }}
                            onClick={(event) => {
                                if (openGroup === item.key && hoverOpenedGroups.current.has(item.key)) {
                                    // A click after hover keeps the menu open and enables keyboard navigation.
                                    event.preventDefault();
                                    hoverOpenedGroups.current.delete(item.key);
                                    cancelHoverClose();
                                    focusPopup();
                                } else {
                                    hoverOpenedGroups.current.delete(item.key);
                                }
                            }}
                            onKeyDown={(event) => {
                                if (!['Enter', ' ', 'ArrowDown'].includes(event.key)) return;
                                hoverOpenedGroups.current.delete(item.key);
                                cancelHoverClose();
                                if (openGroup === item.key) {
                                    event.preventDefault();
                                    focusPopup();
                                } else if (event.key === 'ArrowDown') {
                                    event.preventDefault();
                                    setOpenGroup(item.key);
                                }
                            }}
                        >
                            {triggerContent}
                        </button>
                    ) : (
                        <a
                            href={hrefOf(destination.key)}
                            data-sidebar-glide-row
                            aria-label={destination.label}
                            aria-current={active ? 'page' : undefined}
                            title={destination.label}
                            onClick={(event) => handleSidebarLinkClick(event, () => onSelect(destination.key))}
                            className="sidebar-collapsed-trigger no-underline"
                        >
                            {triggerContent}
                        </a>
                    );
                    return (
                        <div key={item.key} className="box-border flex h-16 w-full shrink-0 items-center justify-center px-1 py-2">
                            {hasPopup ? (
                                <PopupMenu open={openGroup === item.key} onOpenChange={(open) => setOpenGroup((previous) => open ? item.key : previous === item.key ? null : previous)}>
                                    <PopupMenu.Trigger>{trigger}</PopupMenu.Trigger>
                                    <PopupMenu.Content
                                        side="right"
                                        align="start"
                                        sideOffset={8}
                                        classNames={{ content: 'sidebar-submenu' }}
                                        styles={{ content: { zIndex: APP_OVERLAY_Z_INDEX.globalNavigation, '--sidebar-selected-icon': selectedIconPaint } as CSSProperties }}
                                        onPointerEnter={cancelHoverClose}
                                        onPointerLeave={(event) => {
                                            if (event.pointerType === 'mouse') scheduleHoverClose(item.key);
                                        }}
                                        onCloseAutoFocus={(event) => {
                                            if (hoverOpenedGroups.current.has(item.key)) event.preventDefault();
                                        }}
                                        onOpenAutoFocus={(event) => {
                                            popupRef.current = event.target instanceof HTMLElement ? event.target : null;
                                            if (hoverOpenedGroups.current.has(item.key)) {
                                                event.preventDefault();
                                                return;
                                            }
                                            // 菜单项是链接，部分环境不把 a[href] 视作默认可聚焦目标，没有当前项时显式聚焦首项。
                                            const currentEntry = event.target instanceof HTMLElement
                                                ? event.target.querySelector<HTMLElement>('[aria-current="page"]')
                                                    ?? event.target.querySelector<HTMLElement>('.sidebar-submenu-item')
                                                : null;
                                            if (currentEntry) {
                                                event.preventDefault();
                                                currentEntry.focus();
                                            }
                                        }}
                                        popupRender={() => (
                                            <>
                                                {item.key === 'group:space' && (
                                                    <div className="sidebar-current-space">
                                                        <span className="sidebar-current-space-caption">当前空间</span>
                                                        <span className="sidebar-current-space-name" title={currentSpaceLabel}>{currentSpaceLabel}</span>
                                                    </div>
                                                )}
                                                <SidebarGlide as="nav" aria-label={item.label} className="sidebar-submenu-items">
                                                    {children!.map((child) => (
                                                        <a
                                                            key={child.key}
                                                            href={hrefOf(child.key)}
                                                            data-sidebar-glide-row
                                                            aria-current={isCurrent(child.key) ? 'page' : undefined}
                                                            className="sidebar-submenu-item no-underline"
                                                            onClick={(event) => handleSidebarLinkClick(event, () => {
                                                                setOpenGroup(null);
                                                                onSelect(child.key);
                                                            })}
                                                        >
                                                            <span className="sidebar-submenu-icon" aria-hidden="true"><SidebarMenuItemIcon itemKey={child.key} fallback={child.icon} /></span>
                                                            <span className="sidebar-submenu-label">{child.label}</span>
                                                            {isCurrent(child.key) && <span className="sidebar-submenu-current" aria-hidden="true" />}
                                                        </a>
                                                    ))}
                                                </SidebarGlide>
                                            </>
                                        )}
                                    />
                                </PopupMenu>
                            ) : trigger}
                        </div>
                    );
                })}
            </SidebarGlide>
        );
    }

    return (
        <div className="sidebar-navigation sidebar-navigation-expanded min-h-0 flex-1 overflow-x-hidden overflow-y-auto" data-node-id="3464:417289">
            {items.map((item) => item.children ? (
                <SidebarMenuGroup
                    key={item.key}
                    item={item}
                    collapsed={collapsedGroups.has(item.key)}
                    selectedKey={selectedKey}
                    spaceSelect={spaceSelect}
                    onToggle={onToggleGroup}
                    onSelect={onSelect}
                    getHref={getHref}
                />
            ) : (
                <SidebarMenuItem
                    key={item.key}
                    item={item}
                    selected={selectedKey === item.key}
                    onSelect={onSelect}
                    getHref={getHref}
                />
            ))}
        </div>
    );
}
