import type { CSSProperties } from 'react';
import { Check } from 'lucide-react';
import { cx } from './styleProps';

export interface SelectItemCheckIconProps {
    checked?: boolean;
    size?: number;
    color?: string;
    stroke?: number;
    className?: string;
    style?: CSSProperties;
}

/**
 * Public check indicator for Select / MultiSelect / SearchSelect options.
 * Compatible with the legacy UI SelectItemCheckIcon API.
 */
export function SelectItemCheckIcon({
    checked = true,
    size = 14,
    color,
    stroke = 2,
    className,
    style,
}: SelectItemCheckIconProps) {
    if (!checked) return null;

    return (
        <Check
            size={size}
            strokeWidth={stroke}
            color={color}
            aria-hidden="true"
            className={cx(
                'shrink-0 text-[var(--color-brand-primary,var(--app-accent,#0068ff))]',
                className,
            )}
            style={style}
        />
    );
}
