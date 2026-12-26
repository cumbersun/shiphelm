import {
    createContext,
    useCallback,
    useContext,
    useId,
    useRef,
    useState,
    type ButtonHTMLAttributes,
    type CSSProperties,
    type HTMLAttributes,
    type KeyboardEvent,
    type ReactNode,
} from 'react';
import { cx, FOCUS_RING_CLASS, mergeStyles } from './styleProps';

export type TabsVariantType = 'primary' | 'secondary' | 'pills' | 'outline' | 'default' | 'capsules' | 'tabsCard';
export type TabsSize = 'xs' | 'sm' | 'md' | 'lg';

export interface TabsSlotClassNames {
    root?: string;
    list?: string;
    tab?: string;
    panel?: string;
    slider?: string;
}

export interface TabsSlotStyles {
    root?: CSSProperties;
    list?: CSSProperties;
    tab?: CSSProperties;
    panel?: CSSProperties;
    slider?: CSSProperties;
}

export interface TabsProps extends Omit<HTMLAttributes<HTMLDivElement>, 'onChange' | 'defaultValue'> {
    value?: string | null;
    defaultValue?: string | null;
    onChange?: (value: string | null) => void;
    type?: TabsVariantType;
    variant?: TabsVariantType;
    size?: TabsSize;
    orientation?: 'horizontal' | 'vertical';
    removeTabsPx?: boolean;
    removeAnimation?: boolean;
    fullWidth?: boolean;
    keepMounted?: boolean;
    classNames?: TabsSlotClassNames;
    styles?: TabsSlotStyles;
    children?: ReactNode;
}

export interface TabsListProps extends HTMLAttributes<HTMLDivElement> {
    grow?: boolean;
    children?: ReactNode;
}

export interface TabsTabProps extends Omit<ButtonHTMLAttributes<HTMLButtonElement>, 'value'> {
    value: string;
    leftSection?: ReactNode;
    rightSection?: ReactNode;
    children?: ReactNode;
}

export interface TabsPanelProps extends HTMLAttributes<HTMLDivElement> {
    value: string;
    children?: ReactNode;
}

interface TabsContextValue {
    baseId: string;
    activeValue: string | null;
    setActiveValue: (next: string | null) => void;
    variant: TabsVariantType;
    size: TabsSize;
    orientation: 'horizontal' | 'vertical';
    removeTabsPx: boolean;
    removeAnimation: boolean;
    fullWidth: boolean;
    keepMounted: boolean;
    classNames?: TabsSlotClassNames;
    styles?: TabsSlotStyles;
}

const TabsContext = createContext<TabsContextValue | null>(null);

const TAB_SIZE_CLASSES: Record<TabsSize, string> = {
    xs: 'h-7 text-[12px]',
    sm: 'h-8 text-[13px]',
    md: 'h-9 text-[14px]',
    lg: 'h-10 text-[15px]',
};

function TabsList({ children, grow, className, style, onKeyDown, ...rest }: TabsListProps) {
    const ctx = useContext(TabsContext);
    const listRef = useRef<HTMLDivElement | null>(null);

    const handleKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
        onKeyDown?.(event);
        if (event.defaultPrevented || !listRef.current) return;

        const isHorizontal = (ctx?.orientation ?? 'horizontal') === 'horizontal';
        const prevKey = isHorizontal ? 'ArrowLeft' : 'ArrowUp';
        const nextKey = isHorizontal ? 'ArrowRight' : 'ArrowDown';
        if (![prevKey, nextKey, 'Home', 'End'].includes(event.key)) return;

        const tabs = Array.from(
            listRef.current.querySelectorAll<HTMLButtonElement>('[role="tab"]:not([disabled])'),
        );
        if (tabs.length === 0) return;

        const currentIdx = tabs.indexOf(document.activeElement as HTMLButtonElement);
        let nextIdx = currentIdx;
        if (event.key === nextKey) nextIdx = (currentIdx + 1) % tabs.length;
        else if (event.key === prevKey) nextIdx = (currentIdx - 1 + tabs.length) % tabs.length;
        else if (event.key === 'Home') nextIdx = 0;
        else if (event.key === 'End') nextIdx = tabs.length - 1;

        event.preventDefault();
        const target = tabs[nextIdx];
        target?.focus();
        const nextVal = target?.getAttribute('data-tab-value');
        if (nextVal !== null && nextVal !== undefined) {
            ctx?.setActiveValue(nextVal);
        }
    };

    const isPills = ctx?.variant === 'pills' || ctx?.variant === 'secondary' || ctx?.variant === 'capsules';

    return (
        <div
            ref={listRef}
            role="tablist"
            aria-orientation={ctx?.orientation ?? 'horizontal'}
            {...rest}
            onKeyDown={handleKeyDown}
            className={cx(
                'flex items-center',
                ctx?.orientation === 'vertical' ? 'flex-col items-stretch' : 'flex-row',
                isPills
                    ? 'gap-1 rounded-[8px] bg-[var(--color-bg-tertiary,var(--app-surface-subtle,#f2f4f7))] p-1'
                    : 'gap-4 border-b border-solid border-[var(--color-line-border-subtle,var(--app-border,#e4e7ec))]',
                (grow || ctx?.fullWidth) && 'w-full',
                ctx?.classNames?.list,
                className,
            )}
            style={mergeStyles(ctx?.styles?.list, style)}
        >
            {children}
        </div>
    );
}

function TabsTab({
    value,
    disabled,
    leftSection,
    rightSection,
    className,
    style,
    onClick,
    children,
    ...rest
}: TabsTabProps) {
    const ctx = useContext(TabsContext);
    const isActive = ctx?.activeValue === value;
    const isPills = ctx?.variant === 'pills' || ctx?.variant === 'secondary' || ctx?.variant === 'capsules';
    const tabId = ctx ? `${ctx.baseId}-tab-${value}` : undefined;
    const panelId = ctx ? `${ctx.baseId}-panel-${value}` : undefined;

    return (
        <button
            type="button"
            role="tab"
            id={tabId}
            aria-selected={isActive}
            aria-controls={panelId}
            tabIndex={isActive ? 0 : -1}
            disabled={disabled}
            data-active={isActive ? 'true' : undefined}
            data-tab-value={value}
            {...rest}
            onClick={(event) => {
                onClick?.(event);
                if (!event.defaultPrevented && !disabled) {
                    ctx?.setActiveValue(value);
                }
            }}
            className={cx(
                'relative inline-flex shrink-0 cursor-pointer items-center justify-center gap-1.5 border-0 bg-transparent font-medium whitespace-nowrap',
                !ctx?.removeAnimation && 'transition-colors',
                TAB_SIZE_CLASSES[ctx?.size ?? 'md'],
                !ctx?.removeTabsPx && (isPills ? 'px-3' : 'px-2'),
                ctx?.fullWidth && 'flex-1',
                isPills
                    ? cx(
                          'rounded-[6px]',
                          isActive
                              ? 'bg-[var(--color-bg-primary,var(--app-surface,#ffffff))] text-[var(--color-text-text-primary,var(--app-text,#101828))] shadow-xs'
                              : 'text-[var(--color-text-text-secondary,var(--app-text-muted,#667085))] hover:text-[var(--color-text-text-primary,var(--app-text,#101828))]',
                      )
                    : cx(
                          'border-b-2 border-solid -mb-[1px]',
                          isActive
                              ? 'border-[var(--color-brand-primary,var(--app-accent,#0068ff))] text-[var(--color-text-text-primary,var(--app-text,#101828))] font-semibold'
                              : 'border-transparent text-[var(--color-text-text-secondary,var(--app-text-muted,#667085))] hover:text-[var(--color-text-text-primary,var(--app-text,#101828))]',
                      ),
                disabled && 'cursor-not-allowed opacity-50',
                FOCUS_RING_CLASS,
                ctx?.classNames?.tab,
                className,
            )}
            style={mergeStyles(ctx?.styles?.tab, style)}
        >
            {leftSection}
            <span>{children}</span>
            {rightSection}
        </button>
    );
}

function TabsPanel({ value, className, style, children, ...rest }: TabsPanelProps) {
    const ctx = useContext(TabsContext);
    const isActive = ctx?.activeValue === value;
    if (!isActive && !ctx?.keepMounted) return null;

    const tabId = ctx ? `${ctx.baseId}-tab-${value}` : undefined;
    const panelId = ctx ? `${ctx.baseId}-panel-${value}` : undefined;

    return (
        <div
            role="tabpanel"
            id={panelId}
            aria-labelledby={tabId}
            hidden={!isActive}
            {...rest}
            className={cx(ctx?.classNames?.panel, className)}
            style={mergeStyles(ctx?.styles?.panel, style)}
        >
            {children}
        </div>
    );
}

function TabsRoot({
    value,
    defaultValue = null,
    onChange,
    type,
    variant,
    size = 'md',
    orientation = 'horizontal',
    removeTabsPx = false,
    removeAnimation = false,
    fullWidth = false,
    keepMounted = false,
    className,
    classNames,
    style,
    styles,
    children,
    ...rest
}: TabsProps) {
    const baseId = useId();
    const [uncontrolled, setUncontrolled] = useState<string | null>(defaultValue);
    const isControlled = value !== undefined;
    const activeValue = isControlled ? value : uncontrolled;

    const setActiveValue = useCallback(
        (next: string | null) => {
            if (!isControlled) setUncontrolled(next);
            onChange?.(next);
        },
        [isControlled, onChange],
    );

    const resolvedVariant = variant ?? type ?? 'primary';

    return (
        <TabsContext.Provider
            value={{
                baseId,
                activeValue,
                setActiveValue,
                variant: resolvedVariant,
                size,
                orientation,
                removeTabsPx,
                removeAnimation,
                fullWidth,
                keepMounted,
                classNames,
                styles,
            }}
        >
            <div
                {...rest}
                className={cx(
                    'flex',
                    orientation === 'vertical' ? 'flex-row gap-4' : 'flex-col',
                    classNames?.root,
                    className,
                )}
                style={mergeStyles(styles?.root, style)}
            >
                {children}
            </div>
        </TabsContext.Provider>
    );
}

export const Tabs = Object.assign(TabsRoot, {
    List: TabsList,
    Tab: TabsTab,
    Panel: TabsPanel,
});

TabsRoot.displayName = 'CompatTabs';
TabsList.displayName = 'CompatTabs.List';
TabsTab.displayName = 'CompatTabs.Tab';
TabsPanel.displayName = 'CompatTabs.Panel';
