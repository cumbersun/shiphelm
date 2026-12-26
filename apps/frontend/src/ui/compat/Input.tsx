import {
    forwardRef,
    useState,
    type CSSProperties,
    type InputHTMLAttributes,
    type ReactNode,
} from 'react';
import {
    cx,
    extractStyleShorthands,
    FOCUS_RING_CLASS,
    mergeStyles,
    type CompatStyleShorthandProps,
} from './styleProps';

export type InputSize = 'xs' | 'sm' | 'md' | 'lg';

export interface InputSlotClassNames {
    container?: string;
    wrapper?: string;
    input?: string;
    section?: string;
}

export interface InputSlotStyles {
    container?: CSSProperties;
    wrapper?: CSSProperties;
    input?: CSSProperties;
    section?: CSSProperties;
}

export interface InputProps
    extends Omit<InputHTMLAttributes<HTMLInputElement>, 'size' | 'type'>,
        CompatStyleShorthandProps {
    type?: string;
    htmlType?: InputHTMLAttributes<HTMLInputElement>['type'];
    size?: InputSize;
    loading?: boolean;
    leftSection?: ReactNode;
    rightSection?: ReactNode;
    error?: ReactNode | boolean;
    invalid?: boolean;
    allowClear?: boolean;
    onClear?: () => void;
    classNames?: InputSlotClassNames;
    styles?: InputSlotStyles;
}

export interface InputWrapperProps {
    label?: ReactNode;
    description?: ReactNode;
    error?: ReactNode;
    required?: boolean;
    withAsterisk?: boolean;
    children?: ReactNode;
    className?: string;
    style?: CSSProperties;
}

const SIZE_CLASSES: Record<InputSize, string> = {
    xs: 'h-7 text-[12px] px-2',
    sm: 'h-8 text-[13px] px-2.5',
    md: 'h-9 text-[13px] px-3',
    lg: 'h-10 text-[14px] px-3',
};

function InputWrapper({
    label,
    description,
    error,
    required,
    withAsterisk,
    children,
    className,
    style,
}: InputWrapperProps) {
    return (
        <div className={cx('flex flex-col gap-1', className)} style={style}>
            {label ? (
                <div className="text-[13px] font-medium text-[var(--color-text-text-primary,var(--app-text,#070808))]">
                    {label}
                    {required || withAsterisk ? (
                        <span className="ml-0.5 text-[var(--app-danger,#e5484d)]" aria-hidden="true">
                            *
                        </span>
                    ) : null}
                </div>
            ) : null}
            {description ? (
                <div className="text-[12px] text-[var(--color-text-text-secondary,var(--app-text-muted,#84888c))]">
                    {description}
                </div>
            ) : null}
            {children}
            {error && typeof error !== 'boolean' ? (
                <div role="alert" className="text-[12px] text-[var(--app-danger,#e5484d)]">
                    {error}
                </div>
            ) : null}
        </div>
    );
}

const InputBase = forwardRef<HTMLInputElement, InputProps>(function Input(
    {
        type,
        htmlType,
        size = 'sm',
        loading: _loading = false,
        leftSection,
        rightSection,
        error,
        invalid,
        allowClear = false,
        onClear,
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

    const currentValue = isControlled
        ? (value === null ? '' : value)
        : uncontrolledValue;

    const hasError = Boolean(error) || Boolean(invalid);
    const resolvedHtmlType = htmlType ?? (type === 'search' ? 'search' : 'text');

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

    const showClear = allowClear && !disabled && !readOnly && String(currentValue ?? '').length > 0;

    return (
        <div
            data-error={hasError ? 'true' : undefined}
            data-disabled={disabled ? 'true' : undefined}
            className={cx(
                'inline-flex w-full items-center gap-1.5 rounded-[6px] border border-solid bg-[var(--color-cmpt-input,var(--app-surface,#ffffff))] text-[var(--color-text-text-primary,var(--app-text,#070808))] transition-colors',
                hasError
                    ? 'border-[var(--app-danger,#e5484d)]'
                    : 'border-[var(--color-line-divider-strong,var(--app-border,#d9dce0))] focus-within:border-[var(--app-accent,#2563eb)]',
                disabled && 'cursor-not-allowed opacity-60',
                SIZE_CLASSES[size],
                className,
                classNames?.container,
                classNames?.wrapper,
            )}
            style={mergeStyles(shorthandStyle, styles?.container, styles?.wrapper, style)}
        >
            {leftSection ? (
                <span
                    className={cx(
                        'inline-flex shrink-0 items-center text-[var(--color-text-text-secondary,var(--app-text-muted,#84888c))]',
                        classNames?.section,
                    )}
                    style={styles?.section}
                >
                    {leftSection}
                </span>
            ) : null}
            <input
                ref={ref}
                type={resolvedHtmlType}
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
                    'min-w-0 flex-1 border-0 bg-transparent p-0 text-inherit outline-none placeholder:text-[var(--color-text-text-tertiary,var(--app-text-muted,#84888c))] disabled:cursor-not-allowed',
                    FOCUS_RING_CLASS,
                    classNames?.input,
                )}
                style={styles?.input}
                {...rest}
            />
            {showClear ? (
                <button
                    type="button"
                    aria-label="清空"
                    onClick={() => {
                        if (!isControlled) setUncontrolledValue('');
                        onClear?.();
                    }}
                    className={cx(
                        'inline-flex h-4 w-4 shrink-0 cursor-pointer items-center justify-center rounded-full border-0 bg-transparent text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted,#84888c))] hover:text-[var(--color-text-text-primary,var(--app-text,#070808))]',
                        FOCUS_RING_CLASS,
                    )}
                >
                    ×
                </button>
            ) : null}
            {rightSection ? (
                <span
                    className={cx(
                        'inline-flex shrink-0 items-center text-[var(--color-text-text-secondary,var(--app-text-muted,#84888c))]',
                        classNames?.section,
                    )}
                    style={styles?.section}
                >
                    {rightSection}
                </span>
            ) : null}
        </div>
    );
});

InputBase.displayName = 'CompatInput';
InputWrapper.displayName = 'CompatInput.Wrapper';

export const Input = Object.assign(InputBase, {
    Wrapper: InputWrapper,
});
