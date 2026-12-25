import * as RadixPopover from '@radix-ui/react-popover';
import {
    createContext,
    isValidElement,
    useCallback,
    useContext,
    useEffect,
    useLayoutEffect,
    useRef,
    useState,
    type CSSProperties,
    type ReactNode,
} from 'react';
import { parseFloatingPosition, type FloatingPosition } from '../popoverPosition';
import { APP_OVERLAY_Z_INDEX } from '../overlayZIndex';
import { cx, mergeStyles } from './styleProps';

export interface HoverCardSlotClassNames {
    tooltip?: string;
    dropdown?: string;
}

export interface HoverCardSlotStyles {
    tooltip?: CSSProperties;
    dropdown?: CSSProperties;
}

export interface HoverCardProps {
    label?: ReactNode;
    children: ReactNode;
    opened?: boolean;
    defaultOpened?: boolean;
    onOpenChange?: (opened: boolean) => void;
    disabled?: boolean;
    position?: FloatingPosition;
    offset?: number;
    enterDelay?: number;
    openDelay?: number;
    leaveDelay?: number;
    closeDelay?: number;
    multiline?: boolean;
    withinPortal?: boolean;
    zIndex?: number;
    className?: string;
    classNames?: HoverCardSlotClassNames;
    style?: CSSProperties;
    styles?: HoverCardSlotStyles;
    role?: string;
    'aria-label'?: string;
}

interface HoverCardContextValue {
    isOpen: boolean;
    scheduleOpen: () => void;
    scheduleClose: () => void;
    clearTimer: () => void;
    setOpen: (next: boolean) => void;
    position: FloatingPosition;
    offset: number;
    withinPortal: boolean;
    zIndex: number;
    classNames?: HoverCardSlotClassNames;
    styles?: HoverCardSlotStyles;
}

const HoverCardContext = createContext<HoverCardContextValue | null>(null);

function HoverCardTarget({ children }: { children: ReactNode }) {
    const ctx = useContext(HoverCardContext);
    if (!ctx) return <>{children}</>;

    return (
        <RadixPopover.Anchor asChild>
            <span
                className="inline-flex"
                onMouseEnter={ctx.scheduleOpen}
                onMouseLeave={ctx.scheduleClose}
                onFocus={ctx.scheduleOpen}
                onBlur={ctx.scheduleClose}
            >
                {children}
            </span>
        </RadixPopover.Anchor>
    );
}

function HoverCardDropdown({
    children,
    className,
    style,
}: {
    children: ReactNode;
    className?: string;
    style?: CSSProperties;
}) {
    const ctx = useContext(HoverCardContext);
    const contentRef = useRef<HTMLDivElement | null>(null);

    useLayoutEffect(() => {
        if (!ctx?.isOpen) return;
        const wrapper = contentRef.current?.parentElement;
        if (wrapper?.hasAttribute('data-radix-popper-content-wrapper')) {
            wrapper.style.zIndex = String(ctx.zIndex);
        }
    }, [ctx?.isOpen, ctx?.zIndex]);

    if (!ctx || !ctx.isOpen) return null;

    const { side, align } = parseFloatingPosition(ctx.position);
    const body = (
        <RadixPopover.Content
            ref={contentRef}
            side={side}
            align={align}
            sideOffset={ctx.offset}
            avoidCollisions
            collisionPadding={8}
            onOpenAutoFocus={(event) => event.preventDefault()}
            onCloseAutoFocus={(event) => event.preventDefault()}
            onEscapeKeyDown={() => ctx.setOpen(false)}
            onMouseEnter={ctx.clearTimer}
            onMouseLeave={ctx.scheduleClose}
            className={cx(
                'rounded-[8px] border border-solid border-[var(--color-line-border-subtle,var(--app-border,#e4e7ec))] bg-[var(--color-bg-primary,var(--app-surface,#ffffff))] p-2.5 text-[12px] text-[var(--color-text-text-primary,var(--app-text,#101828))] shadow-lg outline-none',
                ctx.classNames?.tooltip,
                ctx.classNames?.dropdown,
                className,
            )}
            style={mergeStyles({ zIndex: ctx.zIndex }, ctx.styles?.tooltip, ctx.styles?.dropdown, style)}
        >
            {children}
        </RadixPopover.Content>
    );

    return ctx.withinPortal ? <RadixPopover.Portal>{body}</RadixPopover.Portal> : body;
}

/**
 * Public HoverCard primitive built on `@radix-ui/react-popover`.
 * Supports both Gate's `<HoverCard label={...}>{trigger}</HoverCard>` API
 * and compound `<HoverCard><HoverCard.Target /><HoverCard.Dropdown /></HoverCard>`.
 */
function HoverCardRoot({
    label,
    children,
    opened,
    defaultOpened = false,
    onOpenChange,
    disabled = false,
    position = 'bottom-start',
    offset = 6,
    enterDelay,
    openDelay,
    leaveDelay,
    closeDelay,
    multiline = true,
    withinPortal = true,
    zIndex = APP_OVERLAY_Z_INDEX.notification + 300,
    className,
    classNames,
    style,
    styles,
    role,
    'aria-label': ariaLabel,
}: HoverCardProps) {
    const resolvedEnterDelay = enterDelay ?? openDelay ?? 200;
    const resolvedLeaveDelay = leaveDelay ?? closeDelay ?? 150;

    const [uncontrolledOpen, setUncontrolledOpen] = useState(defaultOpened);
    const isControlled = opened !== undefined;
    const isOpen = disabled ? false : (isControlled ? opened : uncontrolledOpen);

    const timerRef = useRef<number | null>(null);
    const contentRef = useRef<HTMLDivElement | null>(null);

    const clearTimer = useCallback(() => {
        if (timerRef.current !== null && typeof window !== 'undefined') {
            window.clearTimeout(timerRef.current);
            timerRef.current = null;
        }
    }, []);

    useEffect(() => () => clearTimer(), [clearTimer]);

    const setOpen = useCallback(
        (next: boolean) => {
            if (disabled && next) return;
            if (!isControlled) setUncontrolledOpen(next);
            onOpenChange?.(next);
        },
        [disabled, isControlled, onOpenChange],
    );

    const scheduleOpen = useCallback(() => {
        if (disabled) return;
        clearTimer();
        if (resolvedEnterDelay > 0 && typeof window !== 'undefined') {
            timerRef.current = window.setTimeout(() => setOpen(true), resolvedEnterDelay);
        } else {
            setOpen(true);
        }
    }, [clearTimer, disabled, resolvedEnterDelay, setOpen]);

    const scheduleClose = useCallback(() => {
        clearTimer();
        if (resolvedLeaveDelay > 0 && typeof window !== 'undefined') {
            timerRef.current = window.setTimeout(() => setOpen(false), resolvedLeaveDelay);
        } else {
            setOpen(false);
        }
    }, [clearTimer, resolvedLeaveDelay, setOpen]);

    useLayoutEffect(() => {
        if (!isOpen) return;
        const wrapper = contentRef.current?.parentElement;
        if (wrapper?.hasAttribute('data-radix-popper-content-wrapper')) {
            wrapper.style.zIndex = String(zIndex);
        }
    }, [isOpen, zIndex]);

    const contextValue: HoverCardContextValue = {
        isOpen,
        scheduleOpen,
        scheduleClose,
        clearTimer,
        setOpen,
        position,
        offset,
        withinPortal,
        zIndex,
        classNames,
        styles,
    };

    // Compound usage when `label` is omitted
    if (label === undefined) {
        return (
            <HoverCardContext.Provider value={contextValue}>
                <RadixPopover.Root open={isOpen} onOpenChange={setOpen}>
                    {children}
                </RadixPopover.Root>
            </HoverCardContext.Provider>
        );
    }

    const { side, align } = parseFloatingPosition(position);

    const cardContent = (
        <RadixPopover.Content
            ref={contentRef}
            role={role}
            aria-label={ariaLabel}
            side={side}
            align={align}
            sideOffset={offset}
            avoidCollisions
            collisionPadding={8}
            onOpenAutoFocus={(event) => event.preventDefault()}
            onCloseAutoFocus={(event) => event.preventDefault()}
            onEscapeKeyDown={() => setOpen(false)}
            onMouseEnter={clearTimer}
            onMouseLeave={scheduleClose}
            className={cx(
                'rounded-[8px] border border-solid border-[var(--color-line-border-subtle,var(--app-border,#e4e7ec))] bg-[var(--color-bg-primary,var(--app-surface,#ffffff))] p-2.5 text-[12px] text-[var(--color-text-text-primary,var(--app-text,#101828))] shadow-lg outline-none',
                multiline ? 'whitespace-normal break-words' : 'whitespace-nowrap',
                className,
                classNames?.tooltip,
                classNames?.dropdown,
            )}
            style={mergeStyles({ zIndex }, style, styles?.tooltip, styles?.dropdown)}
        >
            {label}
        </RadixPopover.Content>
    );

    const anchorWrapper = (
        <span
            className="inline-flex"
            onMouseEnter={scheduleOpen}
            onMouseLeave={scheduleClose}
            onFocus={scheduleOpen}
            onBlur={scheduleClose}
        >
            {isValidElement(children) ? children : <span>{children}</span>}
        </span>
    );

    return (
        <RadixPopover.Root open={isOpen} onOpenChange={setOpen}>
            <RadixPopover.Anchor asChild>{anchorWrapper}</RadixPopover.Anchor>
            {isOpen ? (
                withinPortal ? (
                    <RadixPopover.Portal>{cardContent}</RadixPopover.Portal>
                ) : (
                    cardContent
                )
            ) : null}
        </RadixPopover.Root>
    );
}

export const HoverCard = Object.assign(HoverCardRoot, {
    Target: HoverCardTarget,
    Dropdown: HoverCardDropdown,
});

HoverCardRoot.displayName = 'CompatHoverCard';
HoverCardTarget.displayName = 'CompatHoverCard.Target';
HoverCardDropdown.displayName = 'CompatHoverCard.Dropdown';
