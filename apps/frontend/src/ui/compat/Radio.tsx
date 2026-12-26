import {
    createContext,
    forwardRef,
    useContext,
    useState,
    type ChangeEvent,
    type CSSProperties,
    type InputHTMLAttributes,
    type MouseEvent,
    type ReactNode,
} from 'react';
import {
    cx,
    FOCUS_RING_CLASS,
    mergeStyles,
    toCssSize,
    type CssLength,
} from './styleProps';

export interface RadioSlotClassNames {
    root?: string;
    inner?: string;
    radio?: string;
    icon?: string;
    label?: string;
}

export interface RadioSlotStyles {
    root?: CSSProperties;
    inner?: CSSProperties;
    radio?: CSSProperties;
    icon?: CSSProperties;
    label?: CSSProperties;
}

export interface RadioProps
    extends Omit<InputHTMLAttributes<HTMLInputElement>, 'size' | 'type' | 'onClick'> {
    value?: string;
    label?: ReactNode;
    size?: CssLength;
    textSize?: CssLength;
    gap?: CssLength;
    classNames?: RadioSlotClassNames;
    styles?: RadioSlotStyles;
    onClick?: (event: MouseEvent<HTMLElement>) => void;
}

export interface RadioGroupProps {
    value?: string | null;
    defaultValue?: string;
    onChange?: (value: string) => void;
    name?: string;
    disabled?: boolean;
    readOnly?: boolean;
    children?: ReactNode;
    className?: string;
    style?: CSSProperties;
    'aria-label'?: string;
    'aria-labelledby'?: string;
}

interface RadioGroupContextValue {
    value: string | null | undefined;
    name?: string;
    disabled?: boolean;
    readOnly?: boolean;
    selectValue: (next: string) => void;
}

const RadioGroupContext = createContext<RadioGroupContextValue | null>(null);

export function RadioGroup({
    value,
    defaultValue,
    onChange,
    name,
    disabled = false,
    readOnly = false,
    children,
    className,
    style,
    ...rest
}: RadioGroupProps) {
    const isControlled = value !== undefined;
    const [innerValue, setInnerValue] = useState<string | undefined>(defaultValue);
    const activeValue = isControlled ? value : innerValue;

    const selectValue = (next: string) => {
        if (disabled || readOnly) return;
        if (!isControlled) {
            setInnerValue(next);
        }
        onChange?.(next);
    };

    return (
        <RadioGroupContext.Provider value={{ value: activeValue, name, disabled, readOnly, selectValue }}>
            <div role="radiogroup" className={className} style={style} {...rest}>
                {children}
            </div>
        </RadioGroupContext.Provider>
    );
}

const RadioBase = forwardRef<HTMLInputElement, RadioProps>(function Radio(
    {
        value = '',
        label,
        checked,
        defaultChecked,
        disabled = false,
        readOnly = false,
        name,
        size = 16,
        textSize = 13,
        gap = 8,
        onChange,
        onClick,
        className,
        classNames,
        style,
        styles,
        ...rest
    },
    ref,
) {
    const group = useContext(RadioGroupContext);
    const isDisabled = disabled || Boolean(group?.disabled);
    const isReadOnly = readOnly || Boolean(group?.readOnly);

    const resolvedChecked =
        checked !== undefined
            ? checked
            : group
                ? group.value === value
                : undefined;

    const resolvedName = name ?? group?.name;
    const circleSize = toCssSize(size) ?? '16px';

    const handleChange = (event: ChangeEvent<HTMLInputElement>) => {
        if (isDisabled || isReadOnly) {
            event.preventDefault();
            return;
        }
        if (group) {
            group.selectValue(value);
        }
        onChange?.(event);
    };

    return (
        <label
            onClick={onClick}
            className={cx(
                'inline-flex select-none items-center text-[var(--color-text-text-primary,var(--app-text,#070808))]',
                isDisabled ? 'cursor-not-allowed opacity-55' : 'cursor-pointer',
                className,
                classNames?.root,
            )}
            style={mergeStyles({ gap: toCssSize(gap) }, styles?.root, style)}
        >
            <span className={cx('inline-flex shrink-0 items-center justify-center', classNames?.inner)} style={styles?.inner}>
                <input
                    ref={ref}
                    type="radio"
                    name={resolvedName}
                    value={value}
                    checked={resolvedChecked}
                    defaultChecked={resolvedChecked === undefined ? defaultChecked : undefined}
                    disabled={isDisabled}
                    readOnly={isReadOnly}
                    onChange={handleChange}
                    className={cx(
                        'm-0 cursor-pointer accent-[var(--app-accent,#2563eb)] disabled:cursor-not-allowed',
                        FOCUS_RING_CLASS,
                        classNames?.radio,
                    )}
                    style={mergeStyles({ width: circleSize, height: circleSize }, styles?.radio)}
                    {...rest}
                />
            </span>
            {label !== undefined && label !== null && label !== false ? (
                <span
                    className={cx('leading-snug', classNames?.label)}
                    style={mergeStyles({ fontSize: toCssSize(textSize) }, styles?.label)}
                >
                    {label}
                </span>
            ) : null}
        </label>
    );
});

RadioBase.displayName = 'CompatRadio';
RadioGroup.displayName = 'CompatRadioGroup';

export const Radio = Object.assign(RadioBase, {
    Group: RadioGroup,
});
