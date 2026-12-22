import type { ReactNode } from 'react';
import { Tooltip } from '@gate/gate-ui';
import { PopupMenu } from './PopupMenu';
import { IconDots } from './icons';
import { PROPERTY_OPTION_CLASS } from './propertyPresentation';

export type ListRowAction = {
    key: string; label: string; icon: ReactNode; disabled?: boolean; danger?: boolean;
    onClick: () => void; slot?: number;
};

/** Row actions never activate the row. Menus keep low-frequency/destructive actions secondary. */
export function ListRowActions({ name, disabled = false, items, variant = 'menu' }: {
    name: string; disabled?: boolean; items: ListRowAction[]; variant?: 'menu' | 'inline';
}) {
    const buttonClass = 'inline-flex size-7 shrink-0 cursor-pointer items-center justify-center rounded-full border-0 bg-transparent p-0 text-[var(--color-text-text-secondary)] hover:bg-[var(--color-cmpt-component-hover)] focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--color-text-text-secondary)] disabled:cursor-not-allowed disabled:opacity-40';
    return <div role="group" aria-label={`${name}的操作`} onClick={event => event.stopPropagation()}
        className={variant === 'inline' ? 'grid grid-cols-[repeat(4,28px)] items-center justify-end gap-1' : 'flex justify-end'}>
        {variant === 'inline' ? items.map(item => <Tooltip key={item.key} label={item.label}>
            <span className={`inline-flex ${({ 1: 'col-start-1', 2: 'col-start-2', 3: 'col-start-3', 4: 'col-start-4' } as Record<number, string>)[item.slot ?? 0] ?? ''}`} tabIndex={disabled || item.disabled ? 0 : undefined}>
                <button type="button" aria-label={`${item.label}：${name}`} disabled={disabled || item.disabled}
                    className={`${buttonClass} ${item.danger ? 'hover:!text-[var(--color-text-text-error)]' : ''}`} onClick={item.onClick}>{item.icon}</button>
            </span>
        </Tooltip>) : <PopupMenu disabled={disabled}>
            <PopupMenu.Trigger><button type="button" aria-label={`更多操作：${name}`} className={buttonClass} disabled={disabled}><IconDots size={16} stroke={1.5} aria-hidden /></button></PopupMenu.Trigger>
            <PopupMenu.Content align="end" size="sm" classNames={{ item: `${PROPERTY_OPTION_CLASS} flex w-full items-center gap-2 rounded-[6px] text-left text-[var(--color-text-text-primary)] hover:bg-[var(--color-cmpt-component-hover)] disabled:cursor-not-allowed disabled:opacity-40` }} menu={items.map(item => ({
                key: item.key, label: <span className={item.danger ? 'text-[var(--color-text-text-error)]' : undefined}>{item.label}</span>,
                icon: item.icon, disabled: disabled || item.disabled, dividerBefore: item.danger, onClick: item.onClick,
            }))} />
        </PopupMenu>}
    </div>;
}
