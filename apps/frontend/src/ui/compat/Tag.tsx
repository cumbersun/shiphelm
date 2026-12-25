import type { CSSProperties, HTMLAttributes, ReactNode } from 'react';
import {
    cx,
    extractStyleShorthands,
    mergeStyles,
    type CompatStyleShorthandProps,
} from './styleProps';

export interface TagProps
    extends HTMLAttributes<HTMLSpanElement>,
        CompatStyleShorthandProps {
    children?: ReactNode;
    leftSection?: ReactNode;
    rightSection?: ReactNode;
    variant?: string;
    color?: string;
    size?: 'xs' | 'sm' | 'md' | 'lg';
}

const SIZE_CLASSES = {
    xs: 'h-5 px-1.5 text-[11px]',
    sm: 'h-[22px] px-2 text-[12px]',
    md: 'h-6 px-2.5 text-[12px]',
    lg: 'h-7 px-3 text-[13px]',
};

export function Tag({
    children,
    leftSection,
    rightSection,
    variant,
    color,
    size = 'sm',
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
}: TagProps) {
    const shorthandStyle = extractStyleShorthands({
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
        radius,
        bg,
        c: c ?? color,
    });

    return (
        <span
            data-variant={variant}
            className={cx(
                'inline-flex w-fit items-center justify-center gap-1 whitespace-nowrap font-medium leading-none',
                !bg && 'bg-[var(--tag-status-muted-bg,var(--app-surface-alt,#f3f4f6))]',
                !c && !color && 'text-[var(--tag-status-muted-fg,var(--app-text,#070808))]',
                SIZE_CLASSES[size],
                className,
            )}
            style={mergeStyles(shorthandStyle, style) as CSSProperties}
            {...rest}
        >
            {leftSection ? <span className="inline-flex shrink-0 items-center">{leftSection}</span> : null}
            <span>{children}</span>
            {rightSection ? <span className="inline-flex shrink-0 items-center">{rightSection}</span> : null}
        </span>
    );
}
