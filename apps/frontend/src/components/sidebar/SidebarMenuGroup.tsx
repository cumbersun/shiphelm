import { useId, useLayoutEffect, useRef, type ReactNode } from 'react';
import type { SidebarNavItem } from '@/views/navigation';
import { SidebarMenuItem } from './SidebarMenuItem';
import { SidebarGlide } from './SidebarGlide';

type SidebarMenuGroupProps = {
    item: SidebarNavItem;
    collapsed: boolean;
    selectedKey?: string;
    spaceSelect?: ReactNode;
    onToggle: (key: string) => void;
    onSelect: (key: string) => void;
    getHref?: (key: string) => string;
};

export function SidebarMenuGroup({ item, collapsed, selectedKey, spaceSelect, onToggle, onSelect, getHref }: SidebarMenuGroupProps) {
    const contentId = useId();
    const contentRef = useRef<HTMLDivElement>(null);
    const triggerRef = useRef<HTMLButtonElement>(null);
    useLayoutEffect(() => {
        if (collapsed && contentRef.current?.contains(document.activeElement)) {
            triggerRef.current?.focus();
        }
    }, [collapsed]);
    if (!item.children) return null;

    return (
        <div className="sidebar-menu-group">
            <div className="w-full px-2 pb-0.5 pt-2">
                <button
                    ref={triggerRef}
                    type="button"
                    aria-label={collapsed ? `展开${item.label}` : `收起${item.label}`}
                    aria-expanded={!collapsed}
                    aria-controls={contentId}
                    onClick={() => onToggle(item.key)}
                    className="sidebar-menu-group-trigger flex h-6 w-full cursor-pointer items-center gap-2 rounded-lg border-0 bg-transparent px-2 text-left transition-colors hover:bg-[var(--color-bg-tertiary)]"
                >
                    <span className="min-w-0 flex-1 truncate text-[12px] font-normal leading-[1.3] text-[var(--color-text-text-secondary,var(--app-text-muted))]">
                        {item.label}
                    </span>
                    <span
                        className="sidebar-group-chevron flex size-3 shrink-0 items-center justify-center border-0 bg-transparent p-0 text-[var(--color-text-text-secondary,var(--app-text-muted))]"
                        data-node-id="3464:417543"
                    >
                        <SidebarChevronDownIcon className={collapsed ? 'rotate-180' : undefined} />
                    </span>
                </button>
            </div>
            <div
                ref={contentRef}
                id={contentId}
                className="sidebar-group-content"
                data-collapsed={collapsed}
                aria-hidden={collapsed || undefined}
                {...{ inert: collapsed ? '' : undefined }}
            >
                <div className="min-h-0 overflow-hidden">
                    {item.key === 'group:space' && spaceSelect ? (
                        <div className="flex w-full items-center px-2 py-1 [&>div]:w-full">{spaceSelect}</div>
                    ) : null}
                    <SidebarGlide disabled={collapsed} className="flex flex-col">
                        {item.children.map((child) => (
                            <SidebarMenuItem
                                key={child.key}
                                item={child}
                                selected={selectedKey === child.key}
                                onSelect={onSelect}
                                getHref={getHref}
                            />
                        ))}
                    </SidebarGlide>
                </div>
            </div>
        </div>
    );
}

export function SidebarChevronDownIcon({ className }: { className?: string }) {
    return (
        <svg
            viewBox="0 0 12 12"
            fill="none"
            aria-hidden
            focusable="false"
            className={`size-3 shrink-0 transition-transform ${className ?? ''}`}
            data-node-id="3464:417543"
        >
            <g transform="translate(2 3.5)">
                <path d="M7.86173 3.74433L7.22506 4.381L3.93086 1.08681L0.636672 4.381L0 3.74433L3.61253 0.131802C3.78826 -0.043934 4.07346 -0.043934 4.2492 0.131802L7.86173 3.74433Z" fill="currentColor" />
            </g>
        </svg>
    );
}
