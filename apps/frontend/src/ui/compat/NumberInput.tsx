import {
    forwardRef,
    useState,
    type InputHTMLAttributes,
    type KeyboardEvent,
    type ReactNode,
} from 'react';
import {
    clampNumber,
    parseNumberInputValue,
    resolveDecimalScale,
    roundToScale,
    stepNumberValue,
    type NumberConstraintOptions,
} from './numberLogic';
import {
    cx,
    extractStyleShorthands,
    FOCUS_RING_CLASS,
    mergeStyles,
    type CompatStyleShorthandProps,
} from './styleProps';
import type { InputSize, InputSlotClassNames, InputSlotStyles } from './Input';

export interface NumberInputProps
    extends Omit<
            InputHTMLAttributes<HTMLInputElement>,
            'size' | 'type' | 'value' | 'defaultValue' | 'onChange' | 'min' | 'max' | 'step'
        >,
        CompatStyleShorthandProps,
        NumberConstraintOptions {
    value?: number | string;
    defaultValue?: number | string;
    onChange?: (value: number | string) => void;
    size?: InputSize;
    hideControls?: boolean;
    clampBehavior?: 'blur' | 'strict' | 'none';
    error?: ReactNode | boolean;
    invalid?: boolean;
    leftSection?: ReactNode;
    rightSection?: ReactNode;
    prefix?: string;
    suffix?: string;
    classNames?: InputSlotClassNames;
    styles?: InputSlotStyles;
}

export type NumberInputV2Props = NumberInputProps;

const SIZE_CLASSES: Record<InputSize, string> = {
    xs: 'h-7 text-[12px] px-2',
    sm: 'h-8 text-[13px] px-2.5',
    md: 'h-9 text-[13px] px-3',
    lg: 'h-10 text-[14px] px-3',
};

export const NumberInput = forwardRef<HTMLInputElement, NumberInputProps>(function NumberInput(
    {
        value,
        defaultValue,
        onChange,
        onBlur,
        onKeyDown,
        min,
        max,
        step = 1,
        precision,
        decimalScale,
        allowDecimal = true,
        allowNegative = true,
        hideControls = false,
        clampBehavior = 'blur',
        size = 'sm',
        error,
        invalid,
        leftSection,
        rightSection,
        prefix,
        suffix,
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
    const [innerValue, setInnerValue] = useState<number | string>(defaultValue ?? '');
    const activeValue = isControlled ? value : innerValue;
    const hasError = Boolean(error) || Boolean(invalid);

    const constraints: NumberConstraintOptions = {
        min,
        max,
        step,
        precision,
        decimalScale,
        allowDecimal,
        allowNegative,
    };

    const emitValue = (next: number | string) => {
        if (!isControlled) {
            setInnerValue(next);
        }
        onChange?.(next);
    };

    const handleStep = (direction: 1 | -1) => {
        if (disabled || readOnly) return;
        const next = stepNumberValue(activeValue, direction, constraints);
        emitValue(next);
    };

    const handleKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
        if (event.key === 'ArrowUp') {
            event.preventDefault();
            handleStep(1);
        } else if (event.key === 'ArrowDown') {
            event.preventDefault();
            handleStep(-1);
        }
        onKeyDown?.(event);
    };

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

    return (
        <div
            data-error={hasError ? 'true' : undefined}
            data-disabled={disabled ? 'true' : undefined}
            className={cx(
                'inline-flex w-full items-center gap-1 rounded-[6px] border border-solid bg-[var(--color-cmpt-input,var(--app-surface,#ffffff))] text-[var(--color-text-text-primary,var(--app-text,#070808))] transition-colors',
                hasError
                    ? 'border-[var(--app-danger,#e5484d)]'
                    : 'border-[var(--color-line-divider-strong,var(--app-border,#d9dce0))] focus-within:border-[var(--app-accent,#2563eb)]',
                disabled && 'cursor-not-allowed opacity-60',
                SIZE_CLASSES[size],
                className,
                classNames?.wrapper,
            )}
            style={mergeStyles(shorthandStyle, styles?.wrapper, style)}
        >
            {leftSection ? (
                <span className={cx('inline-flex shrink-0 items-center', classNames?.section)} style={styles?.section}>
                    {leftSection}
                </span>
            ) : null}
            {prefix ? (
                <span className="shrink-0 select-none text-[var(--color-text-text-secondary,var(--app-text-muted,#84888c))]">
                    {prefix}
                </span>
            ) : null}
            <input
                ref={ref}
                type="text"
                inputMode={allowDecimal === false || resolveDecimalScale(constraints) === 0 ? 'numeric' : 'decimal'}
                role="spinbutton"
                aria-valuemin={min}
                aria-valuemax={max}
                aria-valuenow={typeof activeValue === 'number' ? activeValue : undefined}
                aria-invalid={hasError || undefined}
                value={activeValue === undefined || activeValue === null ? '' : String(activeValue)}
                disabled={disabled}
                readOnly={readOnly}
                onKeyDown={handleKeyDown}
                onChange={(event) => {
                    const parsed = parseNumberInputValue(event.currentTarget.value, constraints);
                    if (typeof parsed === 'number' && clampBehavior === 'strict') {
                        emitValue(clampNumber(parsed, min, max));
                    } else {
                        emitValue(parsed);
                    }
                }}
                onBlur={(event) => {
                    if (clampBehavior !== 'none' && typeof activeValue === 'number' && Number.isFinite(activeValue)) {
                        const scale = resolveDecimalScale(constraints);
                        const clamped = clampNumber(
                            scale !== undefined ? roundToScale(activeValue, scale) : activeValue,
                            min,
                            max,
                        );
                        if (clamped !== activeValue) {
                            emitValue(clamped);
                        }
                    }
                    onBlur?.(event);
                }}
                className={cx(
                    'min-w-0 flex-1 border-0 bg-transparent p-0 text-inherit outline-none placeholder:text-[var(--color-text-text-tertiary,var(--app-text-muted,#84888c))] disabled:cursor-not-allowed',
                    FOCUS_RING_CLASS,
                    classNames?.input,
                )}
                style={styles?.input}
                {...rest}
            />
            {suffix ? (
                <span className="shrink-0 select-none text-[var(--color-text-text-secondary,var(--app-text-muted,#84888c))]">
                    {suffix}
                </span>
            ) : null}
            {rightSection ? (
                <span className={cx('inline-flex shrink-0 items-center', classNames?.section)} style={styles?.section}>
                    {rightSection}
                </span>
            ) : null}
            {!hideControls ? (
                <span className="inline-flex shrink-0 flex-col">
                    <button
                        type="button"
                        tabIndex={-1}
                        aria-label="增加"
                        disabled={disabled || readOnly}
                        onClick={() => handleStep(1)}
                        className="flex h-3 w-4 cursor-pointer items-center justify-center border-0 bg-transparent p-0 text-[9px] leading-none text-[var(--color-text-text-secondary,var(--app-text-muted,#84888c))] hover:text-[var(--color-text-text-primary,var(--app-text,#070808))] disabled:cursor-not-allowed"
                    >
                        ▲
                    </button>
                    <button
                        type="button"
                        tabIndex={-1}
                        aria-label="减少"
                        disabled={disabled || readOnly}
                        onClick={() => handleStep(-1)}
                        className="flex h-3 w-4 cursor-pointer items-center justify-center border-0 bg-transparent p-0 text-[9px] leading-none text-[var(--color-text-text-secondary,var(--app-text-muted,#84888c))] hover:text-[var(--color-text-text-primary,var(--app-text,#070808))] disabled:cursor-not-allowed"
                    >
                        ▼
                    </button>
                </span>
            ) : null}
        </div>
    );
});

NumberInput.displayName = 'CompatNumberInput';

export const NumberInputV2 = forwardRef<HTMLInputElement, NumberInputV2Props>(function NumberInputV2(props, ref) {
    return <NumberInput ref={ref} {...props} />;
});

NumberInputV2.displayName = 'CompatNumberInputV2';
