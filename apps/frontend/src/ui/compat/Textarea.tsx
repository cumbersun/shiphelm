import {
    forwardRef,
    useState,
    type CSSProperties,
    type ReactNode,
    type TextareaHTMLAttributes,
} from 'react';
import {
    cx,
    extractStyleShorthands,
    FOCUS_RING_CLASS,
    mergeStyles,
    type CompatStyleShorthandProps,
} from './styleProps';

export type TextareaSize = 'xs' | 'sm' | 'md' | 'lg';

export interface TextareaSlotClassNames {
    container?: string;
    wrapper?: string;
    input?: string;
    limitText?: string;
}

export interface TextareaSlotStyles {
    container?: CSSProperties;
    wrapper?: CSSProperties;
    input?: CSSProperties;
    limitText?: CSSProperties;
}

export interface TextareaProps
    extends TextareaHTMLAttributes<HTMLTextAreaElement>,
        CompatStyleShorthandProps {
    size?: TextareaSize;
    autosize?: boolean;
    minRows?: number;
    maxRows?: number;
    resize?: CSSProperties['resize'];
    error?: ReactNode | boolean;
    invalid?: boolean;
    showLimitText?: boolean;
    classNames?: TextareaSlotClassNames;
    styles?: TextareaSlotStyles;
}

const SIZE_CLASSES: Record<TextareaSize, string> = {
    xs: 'text-[12px] px-2 py-1.5',
    sm: 'text-[13px] px-2.5 py-2',
    md: 'text-[13px] px-3 py-2',
    lg: 'text-[14px] px-3 py-2.5',
};

export const Textarea = forwardRef<HTMLTextAreaElement, TextareaProps>(function Textarea(
    {
        size = 'sm',
        autosize = false,
        minRows,
        maxRows,
        rows,
        resize = 'vertical',
        error,
        invalid,
        showLimitText = false,
        maxLength,
        value,
        defaultValue,
        onChange,
        disabled = false,
        readOnly = false,
        className,
        classNames,
        style,
        styles,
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
    const isControlled = value !== undefined;
    const [uncontrolledValue, setUncontrolledValue] = useState<string>(
        defaultValue !== undefined && defaultValue !== null ? String(defaultValue) : '',
    );
    const currentValue = isControlled ? (value === null ? '' : String(value)) : uncontrolledValue;
    const hasError = Boolean(error) || Boolean(invalid);
    const resolvedRows = rows ?? minRows ?? 3;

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

    const autoSizeStyle: CSSProperties | undefined = autosize
        ? {
            minHeight: minRows ? `${minRows * 20 + 16}px` : undefined,
            maxHeight: maxRows ? `${maxRows * 20 + 16}px` : undefined,
        }
        : undefined;

    return (
        <div
            data-error={hasError ? 'true' : undefined}
            data-disabled={disabled ? 'true' : undefined}
            className={cx(
                'relative flex w-full flex-col rounded-[6px] border border-solid bg-[var(--color-cmpt-input,var(--app-surface,#ffffff))] text-[var(--color-text-text-primary,var(--app-text,#070808))] transition-colors',
                hasError
                    ? 'border-[var(--app-danger,#e5484d)]'
                    : 'border-[var(--color-line-divider-strong,var(--app-border,#d9dce0))] focus-within:border-[var(--app-accent,#2563eb)]',
                disabled && 'cursor-not-allowed opacity-60',
                className,
                classNames?.container,
            )}
            style={mergeStyles(shorthandStyle, styles?.container, style)}
        >
            <div className={cx('flex w-full flex-1', classNames?.wrapper)} style={styles?.wrapper}>
                <textarea
                    ref={ref}
                    rows={resolvedRows}
                    maxLength={maxLength}
                    value={currentValue}
                    disabled={disabled}
                    readOnly={readOnly}
                    aria-invalid={hasError || undefined}
                    onChange={(event) => {
                        if (!isControlled) {
                            setUncontrolledValue(event.currentTarget.value);
                        }
                        onChange?.(event);
                    }}
                    className={cx(
                        'w-full flex-1 border-0 bg-transparent text-inherit outline-none placeholder:text-[var(--color-text-text-tertiary,var(--app-text-muted,#84888c))] disabled:cursor-not-allowed',
                        SIZE_CLASSES[size],
                        FOCUS_RING_CLASS,
                        classNames?.input,
                    )}
                    style={mergeStyles({ resize }, autoSizeStyle, styles?.input)}
                    {...rest}
                />
            </div>
            {showLimitText && typeof maxLength === 'number' ? (
                <div
                    className={cx(
                        'px-2.5 pb-1.5 text-right text-[11px] text-[var(--color-text-text-tertiary,var(--app-text-muted,#84888c))]',
                        classNames?.limitText,
                    )}
                    style={styles?.limitText}
                >
                    {currentValue.length}/{maxLength}
                </div>
            ) : null}
        </div>
    );
});

Textarea.displayName = 'CompatTextarea';
