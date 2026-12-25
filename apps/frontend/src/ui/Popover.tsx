import * as RadixPopover from '@radix-ui/react-popover';
import {
    isValidElement,
    useCallback,
    useEffect,
    useLayoutEffect,
    useRef,
    useState,
    type CSSProperties,
    type ReactNode,
} from 'react';
import { parseFloatingPosition, type FloatingPosition } from './popoverPosition';

export type { FloatingPosition } from './popoverPosition';
export {
    DrawerRoot,
    DrawerPortal,
    DrawerOverlay,
    DrawerContent,
    type DrawerRootProps,
    type DrawerOverlayProps,
    type DrawerContentProps,
} from './DrawerPrimitives';

export interface PopoverProps {
    /** Interaction mode: 'click' (default), 'hover', or 'controlled' (caller manages open state). */
    mode?: 'click' | 'hover' | 'controlled';
    opened?: boolean;
    defaultOpened?: boolean;
    onOpenChange?: (opened: boolean) => void;
    content?: ReactNode;
    children: ReactNode;
    position?: FloatingPosition;
    offset?: number;
    withinPortal?: boolean;
    zIndex?: number;
    disabled?: boolean;
    flip?: boolean;
    floatingStrategy?: 'fixed' | 'absolute';
    className?: string;
    contentClassName?: string;
    style?: CSSProperties;
    contentStyle?: CSSProperties;
    closeOnClickOutside?: boolean;
    closeOnEscape?: boolean;
    width?: string | number;
    matchTargetWidth?: boolean;
    withArrow?: boolean;
    arrowSize?: number;
}

export function Popover({
    mode = 'click',
    opened,
    defaultOpened = false,
    onOpenChange,
    content,
    children,
    position = 'bottom',
    offset = 4,
    withinPortal = true,
    zIndex = 1000,
    disabled = false,
    flip = true,
    className,
    contentClassName,
    style,
    contentStyle,
    closeOnClickOutside = true,
    closeOnEscape = true,
    width,
    matchTargetWidth = false,
}: PopoverProps) {
    const [uncontrolledOpen, setUncontrolledOpen] = useState(defaultOpened);
    const isControlled = opened !== undefined;
    const isOpen = disabled ? false : (isControlled ? opened : uncontrolledOpen);
    const hoverTimerRef = useRef<number | null>(null);
    const contentRef = useRef<HTMLDivElement | null>(null);

    const setOpen = useCallback(
        (next: boolean) => {
            if (disabled && next) return;
            if (!isControlled) setUncontrolledOpen(next);
            onOpenChange?.(next);
        },
        [disabled, isControlled, onOpenChange],
    );

    const clearHoverTimer = useCallback(() => {
        if (hoverTimerRef.current !== null) {
            window.clearTimeout(hoverTimerRef.current);
            hoverTimerRef.current = null;
        }
    }, []);

    useEffect(() => () => clearHoverTimer(), [clearHoverTimer]);

    // Sync zIndex onto Radix's popper wrapper so stacking contexts match drawers/modals.
    useLayoutEffect(() => {
        if (!isOpen) return;
        const el = contentRef.current;
        const wrapper = el?.parentElement;
        if (wrapper?.hasAttribute('data-radix-popper-content-wrapper')) {
            wrapper.style.zIndex = String(zIndex);
        }
    }, [isOpen, zIndex]);

    const { side, align } = parseFloatingPosition(position);

    const handlePointerEnter = () => {
        if (mode !== 'hover' || disabled) return;
        clearHoverTimer();
        setOpen(true);
    };

    const handlePointerLeave = () => {
        if (mode !== 'hover') return;
        clearHoverTimer();
        hoverTimerRef.current = window.setTimeout(() => setOpen(false), 120);
    };

    const mergedContentStyle: CSSProperties = {
        zIndex,
        ...(width !== undefined ? { width } : {}),
        ...(matchTargetWidth ? { minWidth: 'var(--radix-popover-trigger-width)' } : {}),
        ...style,
        ...contentStyle,
    };

    const mergedContentClassName = ['shiphelm-popover-content', className, contentClassName]
        .filter(Boolean)
        .join(' ');

    const popoverBody = (
        <RadixPopover.Content
            ref={contentRef}
            side={side}
            align={align}
            sideOffset={offset}
            avoidCollisions={flip}
            collisionPadding={8}
            className={mergedContentClassName}
            style={mergedContentStyle}
            onPointerEnter={mode === 'hover' ? handlePointerEnter : undefined}
            onPointerLeave={mode === 'hover' ? handlePointerLeave : undefined}
            onOpenAutoFocus={(event) => {
                if (mode === 'controlled' || mode === 'hover') {
                    event.preventDefault();
                }
            }}
            onEscapeKeyDown={(event) => {
                if (!closeOnEscape) {
                    event.preventDefault();
                    return;
                }
                if (mode === 'controlled') {
                    onOpenChange?.(false);
                }
            }}
            onPointerDownOutside={(event) => {
                if (!closeOnClickOutside) {
                    event.preventDefault();
                    return;
                }
                if (mode === 'controlled') {
                    onOpenChange?.(false);
                }
            }}
        >
            {content}
        </RadixPopover.Content>
    );

    const anchorNode = isValidElement(children) ? (
        children
    ) : (
        <span style={{ display: 'inline-flex' }}>{children}</span>
    );

    return (
        <RadixPopover.Root
            open={isOpen}
            onOpenChange={(next) => {
                if (mode === 'controlled') {
                    onOpenChange?.(next);
                    return;
                }
                setOpen(next);
            }}
        >
            {mode === 'controlled' ? (
                <RadixPopover.Anchor asChild>{anchorNode}</RadixPopover.Anchor>
            ) : mode === 'hover' ? (
                <RadixPopover.Anchor asChild>
                    <span
                        style={{ display: 'inline-flex' }}
                        onPointerEnter={handlePointerEnter}
                        onPointerLeave={handlePointerLeave}
                    >
                        {children}
                    </span>
                </RadixPopover.Anchor>
            ) : (
                <RadixPopover.Trigger asChild>{anchorNode}</RadixPopover.Trigger>
            )}
            {withinPortal ? <RadixPopover.Portal>{popoverBody}</RadixPopover.Portal> : popoverBody}
        </RadixPopover.Root>
    );
}
