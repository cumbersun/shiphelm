import type { CSSProperties, ReactNode } from 'react';
import { ConcentricRing, type ConcentricRingProps } from '../ConcentricRing';
import { InlineLoading, type InlineLoadingProps } from '../InlineLoading';
import { cx } from './styleProps';

export type { InlineLoadingProps };
export { InlineLoading };

export interface LoadingProps extends Omit<ConcentricRingProps, 'label'> {
    size?: number | string;
    label?: ReactNode;
    className?: string;
    style?: CSSProperties;
}

export function Loading({
    size = 24,
    label,
    className,
    style,
    ...rest
}: LoadingProps) {
    const ariaLabel = typeof label === 'string' && label.trim() !== '' ? label : '加载中';
    return (
        <span
            className={cx('inline-flex items-center justify-center gap-2', className)}
            style={style}
        >
            <ConcentricRing size={size} label={ariaLabel} {...rest} />
            {label ? (
                <span className="text-[13px] text-[var(--color-text-text-secondary,var(--app-text-muted,#84888c))]">
                    {label}
                </span>
            ) : null}
        </span>
    );
}
