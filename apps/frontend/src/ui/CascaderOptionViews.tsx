import { useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import { useContentOverflow } from './useContentOverflow';
import { Tooltip } from '@gate/gate-ui';
import type { CascaderOption } from './CascaderSelect';
import { EmptyState } from './EmptyState';
import { IconCheck } from './icons';

export type CascaderEntry = { option: CascaderOption; path: CascaderOption[] };

export function CascaderSearchLabel({ label, keyword }: { label: ReactNode; keyword: string }) {
    if (!keyword.trim() || (typeof label !== 'string' && typeof label !== 'number')) return <>{label}</>;
    const text = String(label);
    const words = keyword.trim().split(/\s+/).map(word => word.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')).sort((a, b) => b.length - a.length);
    const matcher = new RegExp(`(${words.join('|')})`, 'gi');
    return <>{text.split(matcher).map((part, index) => index % 2
        ? <mark key={index} className="rounded-sm bg-[var(--color-cmpt-component-hover)] font-semibold text-[var(--color-text-text-primary)]">{part}</mark>
        : part)}</>;
}
export function collectCascaderEntries(options: CascaderOption[], includeParents = false, parents: CascaderOption[] = []): CascaderEntry[] {
    return options.flatMap(option => {
        const path = [...parents, option];
        const entry = !option.nonSelectable && (includeParents || !option.children?.length)
            ? [{ option: { ...option, disabled: option.disabled || parents.some(parent => parent.disabled) }, path }] : [];
        return [...entry, ...collectCascaderEntries(option.children ?? [], includeParents, path)];
    });
}
export function searchCascaderEntries(entries: CascaderEntry[], keyword: string) {
    const words = keyword.trim().toLocaleLowerCase().split(/\s+/).filter(Boolean);
    return entries.filter(({ path }) => {
        const text = path.map(item => typeof item.label === 'string' || typeof item.label === 'number' ? String(item.label) : '').join(' / ').toLocaleLowerCase();
        return words.every(word => text.includes(word));
    });
}

/** Full names are available on hover AND when the containing option receives keyboard focus. */
export function CascaderOptionLabel({ children, text, className = '', alwaysShow = false, disabled = false, zIndex = 1500, lines = 1 }: { children: ReactNode; text: string; className?: string; alwaysShow?: boolean; disabled?: boolean; zIndex?: number; lines?: 1 | 2 }) {
    const ref = useRef<HTMLSpanElement>(null);
    const overflow = useContentOverflow(ref, children);
    const [focused, setFocused] = useState(false);
    const [hovered, setHovered] = useState(false);
    useLayoutEffect(() => {
        const node = ref.current;
        if (!node) return;
        const button = node.closest('button, [role="option"]');
        const onFocus = () => setFocused(true);
        const onBlur = () => setFocused(false);
        // Mantine keeps DOM focus in search while moving the active option with arrow keys.
        const activeObserver = button && typeof MutationObserver !== 'undefined' ? new MutationObserver(() => {
            setFocused(button.hasAttribute('data-combobox-selected') || document.activeElement === button);
        }) : undefined;
        if (button) activeObserver?.observe(button, { attributes: true, attributeFilter: ['data-combobox-selected'] });
        button?.addEventListener('focus', onFocus);
        button?.addEventListener('blur', onBlur);
        return () => { activeObserver?.disconnect(); button?.removeEventListener('focus', onFocus); button?.removeEventListener('blur', onBlur); };
    }, [text, lines]);
    return <Tooltip label={text} opened={!disabled && (overflow || alwaysShow) && (hovered || focused)} withinPortal zIndex={zIndex}>
        <span ref={ref} className={`min-w-0 flex-1 ${lines === 2 ? 'property-option-label-wrap' : 'block truncate'} ${className}`} onMouseEnter={() => setHovered(true)} onMouseLeave={() => setHovered(false)}>{children}</span>
    </Tooltip>;
}

export function CascaderFlatList({ entries, selected, onSelect, maxHeight, recent = false, emptyText = '未找到匹配业务线' }: {
    entries: CascaderEntry[]; selected: string[]; onSelect: (entry: CascaderEntry) => void; maxHeight: number; recent?: boolean; emptyText?: string;
}) {
    return <div data-cascader-column data-cascader-recent={recent || undefined} className={recent ? 'flex min-w-0 items-center gap-1 px-2 pb-2' : 'min-w-0 overflow-y-auto p-2'} style={recent ? undefined : { maxHeight, width: 300, maxWidth: 'calc(100vw - 40px)' }}>
        {recent ? <span className="shrink-0 text-[11px] font-normal leading-4 text-[var(--color-text-text-secondary)]">最近：</span> : null}
        {!entries.length ? <EmptyState variant="compact" label={emptyText} /> : entries.map(entry => {
            const label = String(entry.option.label ?? '');
            const pathLabel = entry.path.slice(0, -1).map(item => String(item.label)).join(' / ');
            const checked = selected.includes(entry.option.value);
            return <button key={entry.option.value} type="button" data-cascader-option="" data-selected={checked || undefined}
                aria-label={pathLabel ? `${label}，${pathLabel}` : label} aria-pressed={checked} disabled={entry.option.disabled}
                className={`${recent ? 'h-6 max-w-[96px] flex-1 px-1.5 text-[11px] bg-[var(--color-cmpt-input,var(--app-surface-alt))]' : 'h-8 w-full bg-transparent px-2 text-[13px]'} flex min-w-0 items-center gap-1 rounded-[6px] text-left font-normal text-[var(--color-text-text-primary)] hover:bg-[var(--color-cmpt-component-hover)] focus-visible:outline focus-visible:outline-1 focus-visible:-outline-offset-1 focus-visible:outline-[var(--color-text-text-secondary)] disabled:cursor-not-allowed disabled:opacity-50`}
                onClick={event => {
                    const row = event.currentTarget;
                    const list = row.parentElement;
                    const siblings = Array.from(list?.querySelectorAll<HTMLButtonElement>('[data-cascader-option]') ?? []);
                    const index = siblings.indexOf(row);
                    onSelect(entry);
                    requestAnimationFrame(() => {
                        if (row.isConnected || !list?.isConnected || document.activeElement !== document.body) return;
                        const remaining = list.querySelectorAll<HTMLButtonElement>('[data-cascader-option]:not(:disabled)');
                        (remaining[Math.min(index, remaining.length - 1)] ?? list.closest('[data-cascader-panel]')?.querySelector<HTMLButtonElement>('button[aria-pressed="true"]'))?.focus();
                    });
                }}>
                <span className="min-w-0 flex-1">
                    <CascaderOptionLabel text={pathLabel ? `${label} · ${pathLabel}` : label} alwaysShow={recent} className={`${recent ? 'text-[11px]' : 'text-[13px]'} leading-4`}>{label}</CascaderOptionLabel>
                    {!recent && pathLabel ? <CascaderOptionLabel text={pathLabel} className="text-[11px] leading-3 text-[var(--color-text-text-secondary)]">{pathLabel}</CascaderOptionLabel> : null}
                </span>
                {checked ? <IconCheck size={recent ? 12 : 14} stroke={1.5} className="shrink-0" aria-hidden /> : null}
            </button>;
        })}
    </div>;
}
