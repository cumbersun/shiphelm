import type { KeyboardEvent } from 'react';

/** Shared roving navigation; right-arrow expands without selecting a parent. */
export function handleCascaderNavigation(event: KeyboardEvent<HTMLDivElement>) {
    if (event.nativeEvent.isComposing) return;
    const target = event.target as HTMLElement;
    const panel = event.currentTarget;
    const button = target.closest<HTMLButtonElement>('[data-cascader-option]');
    const inSearch = target instanceof HTMLInputElement && target.type !== 'checkbox';
    if (!button && !inSearch) return;
    if (inSearch && event.key === 'Enter') { event.preventDefault(); event.stopPropagation(); return; }
    const column = button?.closest<HTMLElement>('[data-cascader-column]');
    const rows = Array.from((column ?? panel).querySelectorAll<HTMLButtonElement>('[data-cascader-option]:not(:disabled)'));
    const focus = (row?: HTMLButtonElement) => {
        row?.focus();
        row?.scrollIntoView?.({ block: 'nearest', inline: 'nearest' });
    };
    const index = button ? rows.indexOf(button) : -1;
    if (button && column?.dataset.cascaderRecent === 'true' && event.key.startsWith('Arrow')) {
        event.preventDefault();
        event.stopPropagation();
        if (event.key === 'ArrowDown') focus(panel.querySelector<HTMLButtonElement>('[data-cascader-column]:not([data-cascader-recent="true"]) [data-cascader-option]:not(:disabled)') ?? undefined);
        else if (event.key === 'ArrowUp') panel.querySelector<HTMLInputElement>('input')?.focus();
        else focus(rows[Math.max(0, Math.min(rows.length - 1, index + (event.key === 'ArrowRight' ? 1 : -1)))]);
        return;
    }
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
        event.preventDefault();
        event.stopPropagation();
        const next = inSearch ? (event.key === 'ArrowDown' ? 0 : rows.length - 1)
            : Math.max(0, Math.min(rows.length - 1, index + (event.key === 'ArrowDown' ? 1 : -1)));
        focus(rows[next]);
    } else if (button && (event.key === 'Home' || event.key === 'End')) {
        event.preventDefault();
        focus(rows[event.key === 'Home' ? 0 : rows.length - 1]);
    } else if (button && event.key === 'ArrowRight' && button.dataset.expandable === 'true') {
        event.preventDefault();
        event.stopPropagation();
        // The option's handler owns expansion. Observe after React has rendered the next column.
        requestAnimationFrame(() => {
            const columns = Array.from(panel.querySelectorAll<HTMLElement>('[data-cascader-column]:not([data-cascader-recent="true"])'));
            const next = columns[columns.indexOf(column!) + 1];
            focus(next?.querySelector<HTMLButtonElement>('[data-cascader-option]:not(:disabled)') ?? undefined);
        });
    } else if (button && event.key === 'ArrowLeft') {
        event.preventDefault();
        event.stopPropagation();
        const columns = Array.from(panel.querySelectorAll<HTMLElement>('[data-cascader-column]:not([data-cascader-recent="true"])'));
        const previous = columns[columns.indexOf(column!) - 1];
        if (previous) focus(previous.querySelector<HTMLButtonElement>('[data-active="true"]') ?? undefined);
        else panel.querySelector<HTMLInputElement>('input')?.focus();
    }
}
