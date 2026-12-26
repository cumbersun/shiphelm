import {
    cloneElement,
    forwardRef,
    isValidElement,
    type ButtonHTMLAttributes,
    type CSSProperties,
    type MouseEvent,
    type ReactElement,
    type ReactNode,
} from 'react';
import { InlineLoading } from '../InlineLoading';
import {
    cx,
    extractStyleShorthands,
    FOCUS_RING_CLASS,
    mergeStyles,
    type CompatStyleShorthandProps,
} from './styleProps';

export type ButtonVariantType =
    | 'primary'
    | 'secondary'
    | 'tertiary'
    | 'text'
    | 'red'
    | 'danger'
    | 'ghost'
    | 'link'
    | 'white'
    | 'default';

export type ButtonSize = 'xxs' | 'xs' | 'sm' | 'md' | 'lg';

export interface ButtonSlotClassNames {
    root?: string;
    inner?: string;
    label?: string;
    section?: string;
}

export interface ButtonSlotStyles {
    root?: CSSProperties;
    inner?: CSSProperties;
    label?: CSSProperties;
    section?: CSSProperties;
}

export interface ButtonProps
    extends Omit<ButtonHTMLAttributes<HTMLButtonElement>, 'type'>,
        CompatStyleShorthandProps {
    type?: ButtonVariantType;
    variant?: ButtonVariantType;
    htmlType?: ButtonHTMLAttributes<HTMLButtonElement>['type'];
    size?: ButtonSize;
    loading?: boolean;
    fullWidth?: boolean;
    asChild?: boolean;
    leftSection?: ReactNode;
    rightSection?: ReactNode;
    leftIcon?: ReactNode;
    rightIcon?: ReactNode;
    classNames?: ButtonSlotClassNames;
    styles?: ButtonSlotStyles;
}

const SIZE_CLASSES: Record<ButtonSize, string> = {
    xxs: 'h-6 px-2 text-[11px] gap-1 rounded-[4px]',
    xs: 'h-7 px-2.5 text-[12px] gap-1 rounded-[6px]',
    sm: 'h-8 px-3 text-[13px] gap-1.5 rounded-[6px]',
    md: 'h-9 px-4 text-[14px] gap-2 rounded-[6px]',
    lg: 'h-10 px-5 text-[14px] gap-2 rounded-[8px]',
};

const VARIANT_CLASSES: Record<ButtonVariantType, string> = {
    primary:
        'border-transparent bg-[var(--color-cmpt-button-primary,var(--app-accent,#2563eb))] text-[var(--color-text-inverse-primary,#ffffff)] hover:opacity-90',
    secondary:
        'border-[var(--color-line-divider-strong,var(--app-border,#d9dce0))] bg-[var(--color-cmpt-button-soft,var(--app-surface-alt,#f5f6f7))] text-[var(--color-text-text-primary,var(--app-text,#070808))] hover:opacity-90',
    default:
        'border-[var(--color-line-divider-strong,var(--app-border,#d9dce0))] bg-[var(--color-bg-primary,var(--app-surface,#ffffff))] text-[var(--color-text-text-primary,var(--app-text,#070808))] hover:bg-[var(--color-cmpt-button-soft,var(--app-surface-alt,#f5f6f7))]',
    white:
        'border-[var(--color-line-divider-strong,var(--app-border,#d9dce0))] bg-[var(--color-bg-primary,var(--app-surface,#ffffff))] text-[var(--color-text-text-primary,var(--app-text,#070808))] hover:bg-[var(--color-cmpt-button-soft,var(--app-surface-alt,#f5f6f7))]',
    tertiary:
        'border-transparent bg-[var(--color-cmpt-button-soft,var(--app-surface-alt,#f5f6f7))] text-[var(--color-text-text-primary,var(--app-text,#070808))] hover:opacity-85',
    text:
        'border-transparent bg-transparent text-[var(--color-text-text-primary,var(--app-text,#070808))] hover:bg-[var(--color-cmpt-button-soft,var(--app-surface-alt,#f5f6f7))]',
    ghost:
        'border-transparent bg-transparent text-[var(--color-text-text-primary,var(--app-text,#070808))] hover:bg-[var(--color-cmpt-button-soft,var(--app-surface-alt,#f5f6f7))]',
    link:
        'border-transparent bg-transparent text-[var(--app-accent,#2563eb)] hover:underline',
    red:
        'border-transparent bg-[var(--app-danger,#e5484d)] text-white hover:opacity-90',
    danger:
        'border-transparent bg-[var(--app-danger,#e5484d)] text-white hover:opacity-90',
};

export const Button = forwardRef<HTMLButtonElement, ButtonProps>(function Button(
    {
        children,
        type,
        variant,
        htmlType = 'button',
        size = 'sm',
        loading = false,
        disabled = false,
        fullWidth = false,
        asChild = false,
        leftSection,
        rightSection,
        leftIcon,
        rightIcon,
        className,
        classNames,
        style,
        styles,
        onClick,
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
        c,
        ...rest
    },
    ref,
) {
    const resolvedVariant: ButtonVariantType = type ?? variant ?? 'secondary';
    const isDisabled = disabled || loading;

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
        c,
    });

    const rootClassName = cx(
        'inline-flex select-none items-center justify-center border border-solid font-medium transition-colors',
        FOCUS_RING_CLASS,
        SIZE_CLASSES[size],
        VARIANT_CLASSES[resolvedVariant],
        fullWidth && 'w-full',
        isDisabled ? 'cursor-not-allowed opacity-50' : 'cursor-pointer',
        className,
        classNames?.root,
    );

    const rootStyle = mergeStyles(shorthandStyle, styles?.root, style);

    const handleClick = (event: MouseEvent<HTMLButtonElement>) => {
        if (isDisabled) {
            event.preventDefault();
            return;
        }
        onClick?.(event);
    };

    if (asChild && isValidElement(children)) {
        const child = children as ReactElement<Record<string, unknown>>;
        return cloneElement(child, {
            ...rest,
            className: cx(rootClassName, child.props.className as string | undefined),
            style: mergeStyles(rootStyle, child.props.style as CSSProperties | undefined),
            'aria-disabled': isDisabled || undefined,
            'aria-busy': loading || undefined,
        });
    }

    const leading = loading ? <InlineLoading size={size === 'xxs' || size === 'xs' ? 12 : 14} /> : (leftSection ?? leftIcon);
    const trailing = rightSection ?? rightIcon;

    return (
        <button
            ref={ref}
            type={htmlType}
            disabled={isDisabled}
            aria-busy={loading || undefined}
            data-variant={resolvedVariant}
            data-size={size}
            data-loading={loading ? 'true' : undefined}
            className={rootClassName}
            style={rootStyle}
            onClick={handleClick}
            {...rest}
        >
            <span
                className={cx('inline-flex items-center justify-center gap-1.5', classNames?.inner)}
                style={styles?.inner}
            >
                {leading ? (
                    <span
                        className={cx('inline-flex shrink-0 items-center', classNames?.section)}
                        style={styles?.section}
                    >
                        {leading}
                    </span>
                ) : null}
                {children !== undefined && children !== null && children !== false ? (
                    <span className={cx('inline-flex items-center', classNames?.label)} style={styles?.label}>
                        {children}
                    </span>
                ) : null}
                {trailing ? (
                    <span
                        className={cx('inline-flex shrink-0 items-center', classNames?.section)}
                        style={styles?.section}
                    >
                        {trailing}
                    </span>
                ) : null}
            </span>
        </button>
    );
});

Button.displayName = 'CompatButton';
