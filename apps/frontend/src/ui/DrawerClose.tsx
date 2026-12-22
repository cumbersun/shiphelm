import { IconX } from '@/ui/icons';
import type { ButtonHTMLAttributes } from 'react';

export interface DrawerCloseProps extends Omit<ButtonHTMLAttributes<HTMLButtonElement>, 'type'> {
    ariaLabel?: string;
}

export function DrawerClose({
    ariaLabel = '关闭',
    className,
    ...props
}: DrawerCloseProps) {
    return (
        <button
            type="button"
            aria-label={ariaLabel}
            className={[
                'ml-auto flex h-8 w-8 cursor-pointer items-center justify-center rounded-2 border-0 bg-transparent p-0 text-[var(--color-text-text-secondary,var(--app-text-muted))] transition-colors hover:bg-[var(--color-cmpt-input-fill-default,var(--app-surface-alt))] hover:text-[var(--color-text-text-primary,var(--app-text))]',
                className,
            ].filter(Boolean).join(' ')}
            {...props}
        >
            <IconX size={16} stroke={1.5} aria-hidden />
        </button>
    );
}
