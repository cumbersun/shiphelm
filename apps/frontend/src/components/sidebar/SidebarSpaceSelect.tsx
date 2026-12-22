import { trackUsage, usageId } from '@/lib/analytics/usage';
import { useId, useRef, useState, type KeyboardEvent } from 'react';
import { Check, Layers, X } from 'lucide-react';
import type { ManagedSpace } from '@/api/spaceApi';
import { EmptyState } from '@/ui/EmptyState';
import { PopupMenu } from '@/ui/PopupMenu';
import { SearchInput } from '@/ui/SearchInput';
import { MANAGEMENT_LIST_SEARCH_INPUT_STYLES } from '@/components/advanced-entity/managementListStyles';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import { SidebarGlide } from './SidebarGlide';

type SidebarSpaceSelectProps = {
    spaces: ManagedSpace[];
    loading: boolean;
    selectedId: string;
    onSelect: (spaceId: string) => void;
};

export function SidebarSpaceSelect({ spaces, loading, selectedId, onSelect }: SidebarSpaceSelectProps) {
    const [open, setOpen] = useState(false);
    const [query, setQuery] = useState('');
    const [activeId, setActiveId] = useState<string | null>(null);
    const [keyboardNavigation, setKeyboardNavigation] = useState(false);
    const searchRef = useRef<HTMLDivElement>(null);
    const optionRefs = useRef(new Map<string, HTMLButtonElement>());
    const listId = useId();
    const current = spaces.find((space) => space.id === selectedId);
    const label = current?.name ?? (loading ? '加载中' : '选择空间');
    // Keep the current workspace discoverable without changing the remaining order.
    const ordered = current ? [current, ...spaces.filter((space) => space.id !== current.id)] : spaces;
    const search = query.trim().toLocaleLowerCase();
    const filtered = ordered.filter((space) => space.name.toLocaleLowerCase().includes(search));
    const activeIndex = Math.max(0, filtered.findIndex((space) => space.id === activeId));
    const active = filtered[activeIndex];

    const picker = useRef('');
    const lastMatches = useRef<number>();
    if (open && search && !loading) lastMatches.current = filtered.length;
    const finishPicker = (switched: boolean) => {
        if (!picker.current) return;
        const matches = lastMatches.current;
        trackUsage('space_picker_summary', { picker_id: picker.current, switched, searched: matches !== undefined,
            match_bucket: matches === undefined ? undefined : matches === 0 ? '0' : matches === 1 ? '1' : matches <= 5 ? '2-5' : '6+' });
        picker.current = '';
    };
    const changeOpen = (next: boolean) => {
        if (next && !picker.current) {
            lastMatches.current = undefined;
            picker.current = usageId();
            trackUsage('space_picker_open', { picker_id: picker.current });
        } else if (!next) finishPicker(false);
        setOpen(next);
        if (next) {
            setQuery('');
            setActiveId(null);
            setKeyboardNavigation(false);
        }
    };
    const selectSpace = (id: string) => {
        setOpen(false);
        finishPicker(id !== selectedId);
        if (id !== selectedId) onSelect(id);
    };
    const handleKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
        if (event.nativeEvent.isComposing || event.keyCode === 229) return;
        if (event.key === 'Enter') {
            event.preventDefault();
            if (active) selectSpace(active.id);
        } else if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
            event.preventDefault();
            if (!filtered.length) return;
            const nextIndex = (activeIndex + (event.key === 'ArrowDown' ? 1 : -1) + filtered.length) % filtered.length;
            const next = filtered[nextIndex];
            setActiveId(next.id);
            setKeyboardNavigation(true);
            optionRefs.current.get(next.id)?.scrollIntoView?.({ block: 'nearest' });
        }
    };

    return (
        <PopupMenu open={open} onOpenChange={changeOpen}>
            <PopupMenu.Trigger>
                <button
                    type="button"
                    data-node-id="141:53414"
                    aria-label="切换工作空间"
                    aria-expanded={open}
                    disabled={loading && spaces.length === 0}
                    title={label}
                    aria-busy={loading}
                    className="sidebar-space-select flex h-8 w-full min-w-0 cursor-pointer items-center gap-2 rounded-[8px] border-0 px-3 text-[13px] font-semibold leading-[1.3] text-[var(--color-text-text-primary,#070808)] transition-colors disabled:cursor-not-allowed"
                >
                    <span className="min-w-0 flex-1 truncate text-left">{label}</span>
                    <div className="flex size-[14px] shrink-0 items-center justify-center text-current">
                        <svg
                            viewBox="0 0 14 14"
                            fill="none"
                            xmlns="http://www.w3.org/2000/svg"
                            aria-hidden
                            className={`size-[14px] shrink-0 transition-transform ${open ? 'rotate-180' : ''}`}
                        >
                            <g transform="translate(4.0026 5.285)">
                                <path d="M2.78391 3.97794C2.89208 4.11846 3.10399 4.11846 3.21216 3.97794L5.93947 0.435062C6.07626 0.25737 5.94959 0 5.72535 0H0.270723C0.0464795 0 -0.0801924 0.25737 0.0565949 0.435062L2.78391 3.97794Z" fill="currentColor" />
                            </g>
                        </svg>
                    </div>
                </button>
            </PopupMenu.Trigger>
            <PopupMenu.Content
                side="bottom"
                align="start"
                sideOffset={6}
                aria-label="切换工作空间"
                classNames={{ content: 'sidebar-submenu sidebar-space-menu' }}
                styles={{ content: { zIndex: APP_OVERLAY_Z_INDEX.globalNavigation } }}
                onOpenAutoFocus={(event) => {
                    event.preventDefault();
                    searchRef.current?.querySelector('input')?.focus();
                }}
                popupRender={() => (
                    <>
                        <div ref={searchRef} className="sidebar-space-search">
                            <SearchInput
                                styles={MANAGEMENT_LIST_SEARCH_INPUT_STYLES}
                                iconVariant="management-list"
                                size="xs"
                                h={32}
                                role="combobox"
                                aria-label="搜索空间"
                                aria-expanded={open}
                                aria-autocomplete="list"
                                aria-controls={listId}
                                aria-activedescendant={active ? `${listId}-${active.id}` : undefined}
                                placeholder="搜索空间"
                                autoComplete="off"
                                value={query}
                                onChange={(event) => {
                                    setQuery(event.target.value);
                                    setActiveId(null);
                                    setKeyboardNavigation(false);
                                }}
                                onKeyDown={handleKeyDown}
                            />
                            {query && (
                                <button type="button" aria-label="清空搜索" onClick={() => {
                                    setQuery('');
                                    setActiveId(null);
                                    setKeyboardNavigation(false);
                                    searchRef.current?.querySelector('input')?.focus();
                                }}><X size={14} aria-hidden /></button>
                            )}
                        </div>
                        <div className="sidebar-space-options">
                            <SidebarGlide key={search} id={listId} role="listbox" aria-label="可用空间" className="sidebar-submenu-items">
                                {filtered.map((space) => (
                                    <button
                                        key={space.id}
                                        ref={(node) => {
                                            if (node) optionRefs.current.set(space.id, node);
                                            else optionRefs.current.delete(space.id);
                                        }}
                                        id={`${listId}-${space.id}`}
                                        type="button"
                                        role="option"
                                        aria-selected={space.id === selectedId}
                                        tabIndex={-1}
                                        title={space.name}
                                        className="sidebar-submenu-item sidebar-space-option"
                                        data-sidebar-glide-row
                                        data-keyboard-active={keyboardNavigation && active?.id === space.id || undefined}
                                        onPointerMove={() => setKeyboardNavigation(false)}
                                        onMouseDown={(event) => event.preventDefault()}
                                        onClick={() => selectSpace(space.id)}
                                    >
                                        <Layers size={14} className="sidebar-space-icon" aria-hidden />
                                        <span className="sidebar-space-name">{space.name}</span>
                                        {space.id === selectedId && (
                                            <span className="sidebar-space-current">当前<Check size={12} aria-hidden /></span>
                                        )}
                                    </button>
                                ))}
                            </SidebarGlide>
                            {!filtered.length && <EmptyState label={search ? '未找到匹配空间' : '暂无可用空间'} />}
                        </div>
                    </>
                )}
            />
        </PopupMenu>
    );
}
