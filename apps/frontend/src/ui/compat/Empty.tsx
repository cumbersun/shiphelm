import type { CSSProperties, ReactNode } from 'react';
import { cx } from './styleProps';

export type EmptySize = 'sm' | 'md' | 'lg';

export interface EmptySlotStyles {
    root?: CSSProperties;
    img?: CSSProperties;
    title?: CSSProperties;
    label?: CSSProperties;
    bottomSection?: CSSProperties;
}

export interface EmptyProps {
    size?: EmptySize;
    variant?: 'illustrated' | 'compact';
    title?: ReactNode;
    label?: ReactNode;
    description?: ReactNode;
    img?: ReactNode;
    bottomSection?: ReactNode;
    action?: ReactNode;
    className?: string;
    style?: CSSProperties;
    styles?: EmptySlotStyles;
}

const SIZE_PADDING: Record<EmptySize, string> = {
    sm: 'py-6',
    md: 'py-10',
    lg: 'py-14',
};

/**
 * Public empty-state primitive aligned with src/ui/EmptyState.tsx
 * (text-only by default unless img is explicitly passed and not hidden via styles.img).
 */
export function Empty({
    size = 'sm',
    variant = 'illustrated',
    title,
    label = '暂无数据',
    description,
    img,
    bottomSection,
    action,
    className,
    style,
    styles,
}: EmptyProps) {
    const resolvedLabel = label ?? description;
    const resolvedAction = bottomSection ?? action;

    if (variant === 'compact') {
        return (
            <div
                className={cx(
                    'flex min-h-[28px] items-center text-[12px] text-[var(--color-text-text-secondary,var(--app-text-muted,#84888c))]',
                    className,
                )}
                style={{ ...styles?.root, ...style }}
            >
                {resolvedLabel}
            </div>
        );
    }

    const hideImg = styles?.img?.display === 'none';

    return (
        <div
            data-empty-size={size}
            className={cx(
                'flex flex-col items-center justify-center gap-2 text-center text-[var(--color-text-text-secondary,var(--app-text-muted,#84888c))]',
                SIZE_PADDING[size],
                className,
            )}
            style={{ ...styles?.root, ...style }}
        >
            {img && !hideImg ? (
                <div className="mb-1 inline-flex items-center justify-center" style={styles?.img}>
                    {img}
                </div>
            ) : null}
            {title !== undefined && title !== null && title !== false ? (
                <div
                    className={cx(
                        'font-medium text-[var(--color-text-text-primary,var(--app-text,#070808))]',
                        size === 'lg' ? 'text-[16px]' : 'text-[14px]',
                    )}
                    style={styles?.title}
                >
                    {title}
                </div>
            ) : null}
            {resolvedLabel !== undefined && resolvedLabel !== null && resolvedLabel !== false ? (
                <div
                    className={cx(
                        'max-w-[420px] leading-5',
                        size === 'lg' ? 'text-[13px]' : 'text-[12px]',
                    )}
                    style={styles?.label}
                >
                    {resolvedLabel}
                </div>
            ) : null}
            {resolvedAction ? (
                <div className="mt-1 flex items-center justify-center" style={styles?.bottomSection}>
                    {resolvedAction}
                </div>
            ) : null}
        </div>
    );
}
