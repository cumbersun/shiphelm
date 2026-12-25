import {
    createContext,
    useCallback,
    useContext,
    useState,
    type ButtonHTMLAttributes,
    type CSSProperties,
    type HTMLAttributes,
    type ReactNode,
} from 'react';
import {
    cx,
    extractStyleShorthands,
    FOCUS_RING_CLASS,
    mergeStyles,
    type CompatStyleShorthandProps,
} from './styleProps';

export type SelectorSize = 'xs' | 'sm' | 'md' | 'lg';

export interface SelectorGroupProps
    extends Omit<HTMLAttributes<HTMLDivElement>, 'onChange' | 'defaultValue'> {
    value?: string | null;
    defaultValue?: string | null;
    onChange?: (value: string) => void;
    size?: SelectorSize;
    allowDeselect?: boolean;
    disabled?: boolean;
    activeColor?: string;
    borderColor?: string;
    children?: ReactNode;
}

export interface SelectorItemProps
    extends Omit<ButtonHTMLAttributes<HTMLButtonElement>, 'value'>,
        CompatStyleShorthandProps {
    value: string;
    activeColor?: string;
    borderColor?: string;
    children?: ReactNode;
}

interface SelectorContextValue {
    value: string | null;
    size: SelectorSize;
    disabled: boolean;
    activeColor?: string;
    borderColor?: string;
    select: (next: string) => void;
}

const SelectorContext = createContext<SelectorContextValue | null>(null);

const SIZE_CLASSES: Record<SelectorSize, string> = {
    xs: 'h-6 px-2 text-[12px]',
    sm: 'h-7 px-2.5 text-[12px]',
    md: 'h-8 px-3 text-[13px]',
    lg: 'h-9 px-3.5 text-[14px]',
};

function SelectorGroup({
    value,
    defaultValue = null,
    onChange,
    size = 'md',
    allowDeselect = false,
    disabled = false,
    activeColor,
    borderColor,
    className,
    style,
    children,
    ...rest
}: SelectorGroupProps) {
    const [uncontrolled, setUncontrolled] = useState<string | null>(defaultValue);
    const isControlled = value !== undefined;
    const currentValue = isControlled ? value : uncontrolled;

    const select = useCallback(
        (next: string) => {
            if (disabled) return;
            if (currentValue === next) {
                if (!allowDeselect) return;
                if (!isControlled) setUncontrolled(null);
                onChange?.('');
                return;
            }
            if (!isControlled) setUncontrolled(next);
            onChange?.(next);
        },
        [allowDeselect, currentValue, disabled, isControlled, onChange],
    );

    return (
        <SelectorContext.Provider
            value={{
                value: currentValue,
                size,
                disabled,
                activeColor,
                borderColor,
                select,
            }}
        >
            <div
                role="radiogroup"
                {...rest}
                className={cx('inline-flex flex-wrap items-center gap-2', className)}
                style={style}
            >
                {children}
            </div>
        </SelectorContext.Provider>
    );
}

function SelectorItem({
    value,
    disabled: itemDisabled,
    activeColor,
    borderColor,
    className,
    style,
    onClick,
    children,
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
}: SelectorItemProps) {
    const ctx = useContext(SelectorContext);
    const isSelected = ctx?.value === value;
    const isDisabled = Boolean(ctx?.disabled || itemDisabled);
    const resolvedSize = ctx?.size ?? 'md';
    const resolvedActiveColor = activeColor ?? ctx?.activeColor;
    const resolvedBorderColor = borderColor ?? ctx?.borderColor;

    const shorthandStyles = extractStyleShorthands({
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

    const dynamicStyle: CSSProperties | undefined = isSelected
        ? {
              ...(resolvedActiveColor ? { color: resolvedActiveColor, borderColor: resolvedActiveColor } : {}),
              ...(resolvedBorderColor ? { borderColor: resolvedBorderColor } : {}),
          }
        : resolvedBorderColor
          ? { borderColor: resolvedBorderColor }
          : undefined;

    return (
        <button
            type="button"
            role="radio"
            aria-checked={isSelected}
            aria-pressed={isSelected}
            disabled={isDisabled}
            data-selected={isSelected ? 'true' : undefined}
            {...rest}
            onClick={(event) => {
                onClick?.(event);
                if (!event.defaultPrevented && !isDisabled) {
                    ctx?.select(value);
                }
            }}
            className={cx(
                'inline-flex cursor-pointer items-center justify-center gap-1.5 rounded-[8px] border border-solid font-medium transition-colors',
                SIZE_CLASSES[resolvedSize],
                isSelected
                    ? 'border-[var(--color-brand-primary,var(--app-accent,#0068ff))] bg-[var(--color-brand-primary-light,#ebf6ff)] text-[var(--color-brand-primary,var(--app-accent,#0068ff))]'
                    : 'border-[var(--color-line-border,var(--app-border,#e4e7ec))] bg-[var(--color-bg-primary,var(--app-surface,#ffffff))] text-[var(--color-text-text-primary,var(--app-text,#101828))] hover:border-[var(--color-line-border-strong,#d0d5dd)]',
                isDisabled && 'cursor-not-allowed opacity-50',
                FOCUS_RING_CLASS,
                className,
            )}
            style={mergeStyles(shorthandStyles, dynamicStyle, style)}
        >
            {children}
        </button>
    );
}

export const Selector = Object.assign(SelectorGroup, {
    Group: SelectorGroup,
    Item: SelectorItem,
});

SelectorGroup.displayName = 'CompatSelector.Group';
SelectorItem.displayName = 'CompatSelector.Item';
