import type { CSSProperties, HTMLAttributes, ReactNode } from 'react';
import {
    cx,
    extractStyleShorthands,
    mergeStyles,
    type CompatStyleShorthandProps,
} from './styleProps';

export interface SkeletonProps
    extends HTMLAttributes<HTMLDivElement>,
        CompatStyleShorthandProps {
    circle?: boolean;
    animate?: boolean;
    visible?: boolean;
    children?: ReactNode;
}

export function Skeleton({
    circle = false,
    animate = true,
    visible = true,
    children,
    className,
    style,
    w,
    h,
    miw,
    mih,
    maw,
    mah,
    p,
    px,
    py,
    pt,
    pb,
    pl,
    pr,
    m,
    mx,
    my,
    mt,
    mb,
    ml,
    mr,
    fz,
    fw,
    radius = 6,
    bg,
    c,
    ...rest
}: SkeletonProps) {
    if (!visible) {
        return <>{children}</>;
    }

    const shorthandStyle = extractStyleShorthands({
        w: w ?? (circle ? h : '100%'),
        h: h ?? 16,
        miw,
        mih,
        maw,
        mah,
        p,
        px,
        py,
        pt,
        pb,
        pl,
        pr,
        m,
        mx,
        my,
        mt,
        mb,
        ml,
        mr,
        fz,
        fw,
        radius: circle ? '9999px' : radius,
        bg,
        c,
    });

    return (
        <div
            aria-hidden="true"
            data-skeleton="true"
            className={cx(
                'block bg-[var(--color-cmpt-button-soft,var(--app-surface-alt,#e5e7eb))]',
                animate && 'animate-pulse',
                className,
            )}
            style={mergeStyles(shorthandStyle, style) as CSSProperties}
            {...rest}
        >
            {children ? <span className="invisible">{children}</span> : null}
        </div>
    );
}
