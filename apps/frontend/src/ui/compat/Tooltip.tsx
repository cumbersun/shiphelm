import * as RadixPopover from '@radix-ui/react-popover';
import {
    cloneElement,
    isValidElement,
    useCallback,
    useEffect,
    useLayoutEffect,
    useRef,
    useState,
    type CSSProperties,
    type FocusEvent,
    type KeyboardEvent,
    type MouseEvent,
    type ReactElement,
    type ReactNode,
} from 'react';
import { X } from 'lucide-react';
import { parseFloatingPosition, type FloatingPosition } from '../popoverPosition';
import { APP_OVERLAY_Z_INDEX } from '../overlayZIndex';
import { cx, mergeStyles, toCssSize, type CssLength } from './styleProps';

export interface TooltipEvents {
    hover?: boolean;
    focus?: boolean;
    touch?: boolean;
}

export interface TooltipSlotClassNames {
    tooltip?: string;
    arrow?: string;
}

export interface TooltipSlotStyles {
    tooltip?: CSSProperties;
    arrow?: CSSProperties;
}

export interface TooltipProps {
    label: ReactNode;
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
    w?: CssLength;
    color?: string;
    withArrow?: boolean;
    arrowSize?: number;
    arrowPosition?: 'center' | 'side';
    withinPortal?: boolean;
    floatingStrategy?: 'fixed' | 'absolute';
    zIndex?: number;
    withClose?: boolean;
    events?: TooltipEvents;
    className?: string;
    tooltipClassName?: string;
    classNames?: TooltipSlotClassNames;
    style?: CSSProperties;
    styles?: TooltipSlotStyles;
    onMouseEnterTooltip?: (event: MouseEvent<HTMLDivElement>) => void;
    onMouseLeaveTooltip?: (event: MouseEvent<HTMLDivElement>) => void;
    onMouseEnter?: (event: MouseEvent<HTMLElement>) => void;
    onMouseLeave?: (event: MouseEvent<HTMLElement>) => void;
    onFocus?: (event: FocusEvent<HTMLElement>) => void;
    onBlur?: (event: FocusEvent<HTMLElement>) => void;
    onClick?: (event: MouseEvent<HTMLElement>) => void;
    onMouseDown?: (event: MouseEvent<HTMLElement>) => void;
    onKeyDown?: (event: KeyboardEvent<HTMLElement>) => void;
}

/**
 * Public Tooltip primitive built on `@radix-ui/react-popover` + `parseFloatingPosition`.
 * Compatible with the legacy UI Tooltip API including controlled `opened`,
 * `events`, `enterDelay`/`leaveDelay`, `multiline`, `zIndex`, and ESC dismissal.
 */
export function Tooltip({
    label,
    children,
    opened,
    defaultOpened = false,
    onOpenChange,
    disabled = false,
    position = 'top',
    offset = 6,
    enterDelay,
    openDelay,
    leaveDelay,
    closeDelay,
    multiline = false,
    w,
    color,
    withArrow = true,
    arrowSize = 6,
    withinPortal = true,
    zIndex = APP_OVERLAY_Z_INDEX.notification,
    withClose = false,
    events,
    className,
    tooltipClassName,
    classNames,
    style,
    styles,
    onMouseEnterTooltip,
    onMouseLeaveTooltip,
    onMouseEnter,
    onMouseLeave,
    onFocus,
    onBlur,
    onClick,
    onMouseDown,
    onKeyDown,
}: TooltipProps) {
    const hoverEnabled = events?.hover ?? true;
    const focusEnabled = events?.focus ?? true;
    const resolvedEnterDelay = enterDelay ?? openDelay ?? 0;
    const resolvedLeaveDelay = leaveDelay ?? closeDelay ?? 0;

    const [uncontrolledOpen, setUncontrolledOpen] = useState(defaultOpened);
    const isControlled = opened !== undefined;
    const isOpen = !disabled && label !== null && label !== undefined && label !== ''
        ? (isControlled ? opened : uncontrolledOpen)
        : false;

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

    const { side, align } = parseFloatingPosition(position);

    const handleTriggerMouseEnter = (event: MouseEvent<HTMLElement>) => {
        onMouseEnter?.(event);
        if (hoverEnabled && !isControlled) scheduleOpen();
    };

    const handleTriggerMouseLeave = (event: MouseEvent<HTMLElement>) => {
        onMouseLeave?.(event);
        if (hoverEnabled && !isControlled) scheduleClose();
    };

    const handleTriggerFocus = (event: FocusEvent<HTMLElement>) => {
        onFocus?.(event);
        if (focusEnabled && !isControlled) scheduleOpen();
    };

    const handleTriggerBlur = (event: FocusEvent<HTMLElement>) => {
        onBlur?.(event);
        if (focusEnabled && !isControlled) scheduleClose();
    };

    const handleTriggerKeyDown = (event: KeyboardEvent<HTMLElement>) => {
        onKeyDown?.(event);
        if (event.key === 'Escape' && isOpen) {
            clearTimer();
            setOpen(false);
        }
    };

    let triggerNode: ReactElement;
    if (isValidElement<Record<string, unknown>>(children)) {
        const childProps = children.props;
        triggerNode = cloneElement(children, {
            onMouseEnter: (event: MouseEvent<HTMLElement>) => {
                (childProps.onMouseEnter as ((e: MouseEvent<HTMLElement>) => void) | undefined)?.(event);
                handleTriggerMouseEnter(event);
            },
            onMouseLeave: (event: MouseEvent<HTMLElement>) => {
                (childProps.onMouseLeave as ((e: MouseEvent<HTMLElement>) => void) | undefined)?.(event);
                handleTriggerMouseLeave(event);
            },
            onFocus: (event: FocusEvent<HTMLElement>) => {
                (childProps.onFocus as ((e: FocusEvent<HTMLElement>) => void) | undefined)?.(event);
                handleTriggerFocus(event);
            },
            onBlur: (event: FocusEvent<HTMLElement>) => {
                (childProps.onBlur as ((e: FocusEvent<HTMLElement>) => void) | undefined)?.(event);
                handleTriggerBlur(event);
            },
            onClick: onClick
                ? (event: MouseEvent<HTMLElement>) => {
                      (childProps.onClick as ((e: MouseEvent<HTMLElement>) => void) | undefined)?.(event);
                      onClick(event);
                  }
                : childProps.onClick,
            onMouseDown: onMouseDown
                ? (event: MouseEvent<HTMLElement>) => {
                      (childProps.onMouseDown as ((e: MouseEvent<HTMLElement>) => void) | undefined)?.(event);
                      onMouseDown(event);
                  }
                : childProps.onMouseDown,
            onKeyDown: (event: KeyboardEvent<HTMLElement>) => {
                (childProps.onKeyDown as ((e: KeyboardEvent<HTMLElement>) => void) | undefined)?.(event);
                handleTriggerKeyDown(event);
            },
        });
    } else {
        triggerNode = (
            <span
                className="inline-flex"
                onMouseEnter={handleTriggerMouseEnter}
                onMouseLeave={handleTriggerMouseLeave}
                onFocus={handleTriggerFocus}
                onBlur={handleTriggerBlur}
                onClick={onClick}
                onMouseDown={onMouseDown}
                onKeyDown={handleTriggerKeyDown}
            >
                {children}
            </span>
        );
    }

    const tooltipStyle = mergeStyles(
        {
            zIndex,
            maxWidth: toCssSize(w) ?? (multiline ? '320px' : undefined),
            backgroundColor: color,
        },
        style,
        styles?.tooltip,
    );

    const contentBody = (
        <RadixPopover.Content
            ref={contentRef}
            role="tooltip"
            side={side}
            align={align}
            sideOffset={offset}
            avoidCollisions
            collisionPadding={8}
            onOpenAutoFocus={(event) => event.preventDefault()}
            onCloseAutoFocus={(event) => event.preventDefault()}
            onEscapeKeyDown={() => setOpen(false)}
            onMouseEnter={(event) => {
                onMouseEnterTooltip?.(event);
                if (hoverEnabled && !isControlled) clearTimer();
            }}
            onMouseLeave={(event) => {
                onMouseLeaveTooltip?.(event);
                if (hoverEnabled && !isControlled) scheduleClose();
            }}
            className={cx(
                'rounded-[6px] bg-[var(--color-bg-inverse-primary,#101828)] px-2.5 py-1.5 text-[12px] leading-[18px] text-[var(--color-text-text-inverse,#ffffff)] shadow-md outline-none',
                multiline ? 'whitespace-normal break-words' : 'whitespace-nowrap',
                className,
                tooltipClassName,
                classNames?.tooltip,
            )}
            style={tooltipStyle}
        >
            <div className="flex items-start gap-1.5">
                <div className="min-w-0 flex-1">{label}</div>
                {withClose ? (
                    <button
                        type="button"
                        aria-label="关闭提示"
                        onClick={() => setOpen(false)}
                        className="mt-0.5 inline-flex h-4 w-4 shrink-0 cursor-pointer items-center justify-center rounded border-0 bg-transparent text-current opacity-75 hover:opacity-100"
                    >
                        <X size={12} aria-hidden />
                    </button>
                ) : null}
            </div>
            {withArrow ? (
                <RadixPopover.Arrow
                    width={arrowSize * 2}
                    height={arrowSize}
                    className={cx('fill-[var(--color-bg-inverse-primary,#101828)]', classNames?.arrow)}
                    style={styles?.arrow}
                />
            ) : null}
        </RadixPopover.Content>
    );

    return (
        <RadixPopover.Root open={isOpen} onOpenChange={setOpen}>
            <RadixPopover.Anchor asChild>{triggerNode}</RadixPopover.Anchor>
            {isOpen ? (
                withinPortal ? (
                    <RadixPopover.Portal>{contentBody}</RadixPopover.Portal>
                ) : (
                    contentBody
                )
            ) : null}
        </RadixPopover.Root>
    );
}
