import type { CSSProperties, HTMLAttributes, ReactNode } from 'react';
import { cx, mergeStyles } from './styleProps';

export type BadgeType = 'default' | 'dot' | 'icon-dot' | 'number';

export interface BadgeProps extends Omit<HTMLAttributes<HTMLSpanElement>, 'children'> {
    label?: ReactNode;
    children?: ReactNode;
    count?: number;
    type?: BadgeType;
    dot?: boolean;
    color?: string;
    className?: string;
    style?: CSSProperties & Record<`--${string}`, string | number | undefined>;
}

export function Badge({
    label,
    children,
    count,
    type = 'default',
    dot = false,
    color,
    className,
    style,
    ...rest
}: BadgeProps) {
    const isDot = dot || type === 'dot' || type === 'icon-dot';

    if (isDot) {
        const dotStyle: CSSProperties = {
            width: 'var(--gui-badge-base-dot-h, 8px)',
            height: 'var(--gui-badge-base-dot-h, 8px)',
            borderRadius: 'var(--gui-badge-base-r, 999px)',
            background: color ?? 'var(--gui-badge-icon-dot-bg, var(--app-accent, #2563eb))',
        };
        return (
            <span
                data-badge-type={type}
                className={cx('inline-block shrink-0', className)}
                style={mergeStyles(dotStyle, style)}
                {...rest}
            />
        );
    }

    const content = label ?? (count !== undefined ? count : children);
    return (
        <span
            data-badge-type={type}
            className={cx(
                'inline-flex min-w-[18px] items-center justify-center rounded-full px-1.5 py-0.5 text-[11px] font-medium leading-none text-white',
                className,
            )}
            style={mergeStyles(
                {
                    background: color ?? 'var(--gui-badge-icon-dot-bg, var(--app-accent, #2563eb))',
                    borderRadius: 'var(--gui-badge-base-r, 999px)',
                },
                style,
            )}
            {...rest}
        >
            {content}
        </span>
    );
}
