import {
    forwardRef,
    useState,
    type ChangeEvent,
    type CSSProperties,
    type InputHTMLAttributes,
    type ReactNode,
} from 'react';
import {
    cx,
    FOCUS_RING_CLASS,
    mergeStyles,
    toCssSize,
    type CssLength,
} from './styleProps';

export interface SwitchSlotClassNames {
    root?: string;
    body?: string;
    track?: string;
    thumb?: string;
    label?: string;
    labelWrapper?: string;
}

export interface SwitchSlotStyles {
    root?: CSSProperties;
    body?: CSSProperties;
    track?: CSSProperties;
    thumb?: CSSProperties;
    label?: CSSProperties;
    labelWrapper?: CSSProperties;
}

export interface SwitchProps
    extends Omit<InputHTMLAttributes<HTMLInputElement>, 'size' | 'type'> {
    label?: ReactNode;
    loading?: boolean;
    size?: CssLength;
    w?: CssLength;
    classNames?: SwitchSlotClassNames;
    styles?: SwitchSlotStyles;
}

export const Switch = forwardRef<HTMLInputElement, SwitchProps>(function Switch(
    {
        label,
        checked,
        defaultChecked = false,
        disabled = false,
        loading = false,
        size = 16,
        w,
        onChange,
        className,
        classNames,
        style,
        styles,
        role = 'switch',
        ...rest
    },
    ref,
) {
    const isControlled = checked !== undefined;
    const [uncontrolledChecked, setUncontrolledChecked] = useState<boolean>(Boolean(defaultChecked));
    const isChecked = isControlled ? Boolean(checked) : uncontrolledChecked;
    const isDisabled = disabled || loading;

    const numericHeight = typeof size === 'number' && Number.isFinite(size) ? size : 16;
    const trackWidth = w !== undefined ? toCssSize(w) : `${Math.round(numericHeight * 1.75)}px`;
    const trackHeight = toCssSize(size) ?? '16px';
    const thumbSize = Math.max(10, numericHeight - 4);

    const handleChange = (event: ChangeEvent<HTMLInputElement>) => {
        if (isDisabled) {
            event.preventDefault();
            return;
        }
        if (!isControlled) {
            setUncontrolledChecked(event.currentTarget.checked);
        }
        onChange?.(event);
    };

    return (
        <label
            data-checked={isChecked ? 'true' : 'false'}
            data-disabled={isDisabled ? 'true' : undefined}
            data-loading={loading ? 'true' : undefined}
            className={cx(
                'inline-flex select-none items-center gap-2 text-[var(--color-text-text-primary,var(--app-text,#070808))]',
                isDisabled ? 'cursor-not-allowed opacity-55' : 'cursor-pointer',
                className,
                classNames?.root,
            )}
            style={mergeStyles(styles?.root, style)}
        >
            <span className={cx('inline-flex items-center gap-2', classNames?.body)} style={styles?.body}>
                <span className="relative inline-flex items-center">
                    <input
                        ref={ref}
                        type="checkbox"
                        role={role}
                        checked={isChecked}
                        disabled={isDisabled}
                        aria-checked={isChecked}
                        aria-busy={loading || undefined}
                        onChange={handleChange}
                        className={cx(
                            'peer sr-only',
                            FOCUS_RING_CLASS,
                        )}
                        {...rest}
                    />
                    <span
                        aria-hidden="true"
                        className={cx(
                            'relative inline-flex shrink-0 items-center rounded-full p-[2px] transition-colors peer-focus-visible:outline-none peer-focus-visible:ring-2 peer-focus-visible:ring-[var(--app-accent,#2563eb)] peer-focus-visible:ring-offset-1',
                            isChecked
                                ? 'bg-[var(--app-accent,#2563eb)]'
                                : 'bg-[var(--color-line-divider-strong,var(--app-border,#cbd5e1))]',
                            classNames?.track,
                        )}
                        style={mergeStyles(
                            {
                                width: trackWidth,
                                minWidth: trackWidth,
                                height: trackHeight,
                            },
                            styles?.track,
                        )}
                    >
                        <span
                            className={cx(
                                'inline-block rounded-full bg-white shadow-sm transition-transform',
                                isChecked ? 'translate-x-full' : 'translate-x-0',
                                classNames?.thumb,
                            )}
                            style={mergeStyles(
                                {
                                    width: `${thumbSize}px`,
                                    height: `${thumbSize}px`,
                                },
                                styles?.thumb,
                            )}
                        />
                    </span>
                </span>
                {label !== undefined && label !== null && label !== false ? (
                    <span className={cx('text-[13px] leading-snug', classNames?.label)} style={styles?.label}>
                        {label}
                    </span>
                ) : null}
            </span>
        </label>
    );
});

Switch.displayName = 'CompatSwitch';
