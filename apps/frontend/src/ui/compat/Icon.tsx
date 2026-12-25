import type { CSSProperties, HTMLAttributes, ReactNode } from 'react';
import { cx, mergeStyles, toCssSize, type CssLength } from './styleProps';

export interface IconProps extends HTMLAttributes<HTMLSpanElement> {
    icon?: ReactNode;
    children?: ReactNode;
    size?: CssLength;
    color?: string;
    className?: string;
    style?: CSSProperties;
}

export function Icon({
    icon,
    children,
    size,
    color,
    className,
    style,
    ...rest
}: IconProps) {
    const dim = toCssSize(size);
    return (
        <span
            aria-hidden={rest['aria-label'] ? undefined : true}
            className={cx('inline-flex shrink-0 items-center justify-center leading-none', className)}
            style={mergeStyles(
                {
                    width: dim,
                    height: dim,
                    fontSize: dim,
                    color,
                },
                style,
            )}
            {...rest}
        >
            {icon ?? children}
        </span>
    );
}
