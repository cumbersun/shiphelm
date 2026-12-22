import { X } from 'lucide-react';
import { Tag } from '@/ui';
import type { CommandPaletteItem } from './commandPaletteModel';
import { CommandPaletteItemIcon } from './CommandPaletteResults';

interface CommandPaletteFavoritesProps {
    items: CommandPaletteItem[];
    activeIndex: number;
    pendingFavoriteKey: string | null;
    onActivate: (item: CommandPaletteItem) => void;
    onRemove: (item: CommandPaletteItem) => void;
    onPoint: (index: number) => void;
}

export function CommandPaletteFavorites({
    items, activeIndex, pendingFavoriteKey, onActivate, onRemove, onPoint,
}: CommandPaletteFavoritesProps) {
    if (items.length === 0) return null;
    return (
        <section aria-label="收藏" className="shrink-0 px-4 py-3">
            <div className="flex flex-wrap gap-1.5">
                {items.map((item, optionIndex) => (
                    <Tag key={item.key} variant="statusAction" tone="muted" className="!h-7 !gap-0 overflow-hidden !border-0 !px-0 !py-0">
                        <span data-command-favorite-tag className="group/favorite inline-flex h-full max-w-[220px] items-center leading-none">
                            <button
                                id={`command-home-favorite-option-${optionIndex}`}
                                data-command-favorite-content
                                type="button"
                                role="option"
                                aria-selected={activeIndex === optionIndex}
                                onMouseEnter={() => onPoint(optionIndex)}
                                onClick={() => onActivate(item)}
                                className={`inline-flex h-full min-w-0 cursor-pointer items-center gap-1.5 border-0 py-0 pl-2 pr-1 text-[11px] leading-none text-inherit focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-[-2px] ${activeIndex === optionIndex ? 'bg-[var(--color-bg-tertiary,var(--app-surface-alt))]' : 'bg-transparent'}`}
                            >
                                <span className="inline-flex size-4 shrink-0 items-center justify-center [&_svg]:size-[14px]"><CommandPaletteItemIcon item={item} /></span>
                                <span className="inline-flex min-w-0 items-center truncate leading-none">{item.title}</span>
                            </button>
                            <button
                                data-command-favorite-remove
                                type="button"
                                aria-label={`取消收藏 ${item.title}`}
                                disabled={pendingFavoriteKey === item.key}
                                onClick={() => onRemove(item)}
                                className="pointer-events-none flex size-6 shrink-0 cursor-pointer items-center justify-center border-0 bg-transparent p-0 text-[var(--app-text-muted)] opacity-0 transition-[color,opacity] duration-150 group-hover/favorite:pointer-events-auto group-hover/favorite:opacity-100 group-focus-within/favorite:pointer-events-auto group-focus-within/favorite:opacity-100 focus-visible:pointer-events-auto focus-visible:opacity-100 disabled:cursor-default motion-reduce:transition-none"
                            >
                                <X size={11} />
                            </button>
                        </span>
                    </Tag>
                ))}
            </div>
        </section>
    );
}
