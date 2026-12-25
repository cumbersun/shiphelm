import {
    createContext,
    forwardRef,
    useContext,
    useEffect,
    useRef,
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
    toRadiusCss,
    type CssLength,
} from './styleProps';

export interface CheckboxSlotClassNames {
    root?: string;
    inner?: string;
    input?: string;
    labelWrapper?: string;
    label?: string;
}

export interface CheckboxSlotStyles {
    root?: CSSProperties;
    inner?: CSSProperties;
    input?: CSSProperties;
    labelWrapper?: CSSProperties;
    label?: CSSProperties;
}

export interface CheckboxProps
    extends Omit<InputHTMLAttributes<HTMLInputElement>, 'size' | 'type' | 'value' | 'onClick'> {
    label?: ReactNode;
    value?: string;
    indeterminate?: boolean;
    size?: CssLength;
    textSize?: CssLength;
    gap?: CssLength;
    radius?: CssLength;
    classNames?: CheckboxSlotClassNames;
    styles?: CheckboxSlotStyles;
    onClick?: (event: MouseEvent<HTMLElement>) => void;
}

export interface CheckboxGroupProps<T extends string = string> {
    value?: T[];
    defaultValue?: T[];
    onChange?: (value: T[]) => void;
    disabled?: boolean;
    readOnly?: boolean;
    children?: ReactNode;
    className?: string;
    style?: CSSProperties;
}

interface CheckboxGroupContextValue {
    values: string[];
    disabled?: boolean;
    readOnly?: boolean;
    toggleValue: (val: string, checked: boolean) => void;
}

const CheckboxGroupContext = createContext<CheckboxGroupContextValue | null>(null);

function CheckboxGroup<T extends string = string>({
    value,
    defaultValue = [],
    onChange,
    disabled = false,
    readOnly = false,
    children,
    className,
    style,
}: CheckboxGroupProps<T>) {
    const isControlled = value !== undefined;
    const [innerValues, setInnerValues] = useState<string[]>(defaultValue);
    const values = isControlled ? value : innerValues;

    const toggleValue = (itemValue: string, checked: boolean) => {
        if (disabled || readOnly) return;
        const exists = values.includes(itemValue);
        let next: string[];
        if (checked && !exists) {
            next = [...values, itemValue];
        } else if (!checked && exists) {
            next = values.filter((v) => v !== itemValue);
        } else {
            next = values;
        }
        if (!isControlled) {
            setInnerValues(next);
        }
        onChange?.(next as T[]);
    };

    return (
        <CheckboxGroupContext.Provider value={{ values, disabled, readOnly, toggleValue }}>
            <div role="group" className={className} style={style}>
                {children}
            </div>
        </CheckboxGroupContext.Provider>
    );
}

const CheckboxBase = forwardRef<HTMLInputElement, CheckboxProps>(function Checkbox(
    {
        label,
        value,
        checked,
        defaultChecked,
        indeterminate = false,
        disabled = false,
        readOnly = false,
        size = 16,
        textSize = 13,
        gap = 8,
        radius = 4,
        onChange,
        onClick,
        className,
        classNames,
        style,
        styles,
        title,
        ...rest
    },
    ref,
) {
    const group = useContext(CheckboxGroupContext);
    const inputRef = useRef<HTMLInputElement | null>(null);
    const isGroupMember = group !== null && value !== undefined;
    const isDisabled = disabled || Boolean(group?.disabled);
    const isReadOnly = readOnly || Boolean(group?.readOnly);

    const resolvedChecked = isGroupMember
        ? group.values.includes(value)
        : checked;

    useEffect(() => {
        if (inputRef.current) {
            inputRef.current.indeterminate = indeterminate;
        }
    }, [indeterminate]);

    const boxSize = toCssSize(size) ?? '16px';

    const handleChange = (event: ChangeEvent<HTMLInputElement>) => {
        if (isDisabled || isReadOnly) {
            event.preventDefault();
            return;
        }
        if (isGroupMember) {
            group.toggleValue(value, event.currentTarget.checked);
        }
        onChange?.(event);
    };

    return (
        <label
            title={title}
            onClick={onClick}
            className={cx(
                'inline-flex select-none items-center text-[var(--color-text-text-primary,var(--app-text,#070808))]',
                isDisabled ? 'cursor-not-allowed opacity-55' : 'cursor-pointer',
                className,
                classNames?.root,
            )}
            style={mergeStyles({ gap: toCssSize(gap) }, styles?.root, style)}
        >
            <span
                className={cx('inline-flex shrink-0 items-center justify-center', classNames?.inner)}
                style={styles?.inner}
            >
                <input
                    ref={(node) => {
                        inputRef.current = node;
                        if (typeof ref === 'function') ref(node);
                        else if (ref) ref.current = node;
                    }}
                    type="checkbox"
                    value={value}
                    checked={resolvedChecked}
                    defaultChecked={resolvedChecked === undefined ? defaultChecked : undefined}
                    disabled={isDisabled}
                    readOnly={isReadOnly}
                    aria-checked={indeterminate ? 'mixed' : resolvedChecked}
                    onChange={handleChange}
                    className={cx(
                        'm-0 cursor-pointer accent-[var(--app-accent,#2563eb)] disabled:cursor-not-allowed',
                        FOCUS_RING_CLASS,
                        classNames?.input,
                    )}
                    style={mergeStyles(
                        {
                            width: boxSize,
                            height: boxSize,
                            borderRadius: toRadiusCss(radius),
                        },
                        styles?.input,
                    )}
                    {...rest}
                />
            </span>
            {label !== undefined && label !== null && label !== false ? (
                <span className={cx('inline-flex items-center', classNames?.labelWrapper)} style={styles?.labelWrapper}>
                    <span
                        className={cx('leading-snug', classNames?.label)}
                        style={mergeStyles({ fontSize: toCssSize(textSize) }, styles?.label)}
                    >
                        {label}
                    </span>
                </span>
            ) : null}
        </label>
    );
});

CheckboxBase.displayName = 'CompatCheckbox';
CheckboxGroup.displayName = 'CompatCheckbox.Group';

export const Checkbox = Object.assign(CheckboxBase, {
    Group: CheckboxGroup,
});
