import {
    cloneElement,
    createContext,
    isValidElement,
    useCallback,
    useContext,
    useMemo,
    useState,
    type MouseEventHandler,
    type ReactElement,
    type ReactNode,
} from 'react';

// ---------------------------------------------------------------------------
// Disabled helpers
// ---------------------------------------------------------------------------

export type DisableableProps = {
    disabled?: boolean;
    'aria-disabled'?: boolean | 'true' | 'false';
    'data-disabled'?: boolean | string;
    onClick?: MouseEventHandler;
};

export function isDisabledProp(props: DisableableProps | null | undefined): boolean {
    if (!props) return false;
    if (props.disabled === true) return true;
    if (props['aria-disabled'] === true || props['aria-disabled'] === 'true') return true;
    if (
        props['data-disabled'] === true ||
        props['data-disabled'] === '' ||
        props['data-disabled'] === 'true'
    ) {
        return true;
    }
    return false;
}

// ---------------------------------------------------------------------------
// Open state (Radix: open / defaultOpen / onOpenChange)
// ---------------------------------------------------------------------------

export type OverlayOpenState = {
    open: boolean;
    setOpen: (open: boolean) => void;
    onOpen: () => void;
    onClose: () => void;
    /** Root-level disable: blocks open */
    disabled: boolean;
};

export type OverlayRootProps = {
    children?: ReactNode;
    open?: boolean;
    defaultOpen?: boolean;
    onOpenChange?: (open: boolean) => void;
    disabled?: boolean;
};

export function useOverlayOpenState({
    open: openProp,
    defaultOpen = false,
    onOpenChange,
    disabled = false,
}: Omit<OverlayRootProps, 'children'>): OverlayOpenState {
    const [uncontrolledOpen, setUncontrolledOpen] = useState(defaultOpen);
    const isControlled = openProp !== undefined;
    const open = isControlled ? Boolean(openProp) : uncontrolledOpen;

    const setOpen = useCallback(
        (next: boolean) => {
            // Opening blocked when root disabled; closing always allowed
            if (next && disabled) return;
            if (!isControlled) {
                setUncontrolledOpen(next);
            }
            onOpenChange?.(next);
        },
        [disabled, isControlled, onOpenChange],
    );

    return useMemo(
        () => ({
            open,
            setOpen,
            onOpen: () => setOpen(true),
            onClose: () => setOpen(false),
            disabled,
        }),
        [open, setOpen, disabled],
    );
}

// ---------------------------------------------------------------------------
// Context factory
// ---------------------------------------------------------------------------

export function createOverlayContext(name: string) {
    const Ctx = createContext<OverlayOpenState | null>(null);

    function useOverlayContext(component: string): OverlayOpenState {
        const ctx = useContext(Ctx);
        if (!ctx) {
            throw new Error(`${component} must be used within <${name}>`);
        }
        return ctx;
    }

    return { Ctx, useOverlayContext } as const;
}

// ---------------------------------------------------------------------------
// Trigger / Close (asChild)
// ---------------------------------------------------------------------------

export type OverlayTriggerProps = {
    children: ReactElement;
    /** When true (default), merge props into the child instead of wrapping */
    asChild?: boolean;
    /** Disable this trigger (also merged onto child when asChild) */
    disabled?: boolean;
};

export type OverlayCloseProps = {
    children: ReactElement;
    asChild?: boolean;
    disabled?: boolean;
};

export function renderOverlayTrigger(
    component: string,
    { children, asChild = true, disabled: triggerDisabled = false }: OverlayTriggerProps,
    state: OverlayOpenState,
): ReactElement {
    if (!isValidElement(children)) {
        throw new Error(`${component} expects a single React element child`);
    }

    const child = children as ReactElement<DisableableProps>;
    const disabled = state.disabled || triggerDisabled || isDisabledProp(child.props);

    const handleClick: MouseEventHandler = (event) => {
        if (disabled) {
            event.preventDefault();
            return;
        }
        child.props.onClick?.(event);
        if (!event.defaultPrevented) {
            state.onOpen();
        }
    };

    if (!asChild) {
        return (
            <button type="button" disabled={disabled} aria-disabled={disabled || undefined} onClick={handleClick}>
                {children}
            </button>
        );
    }

    return cloneElement(child, {
        disabled: disabled || child.props.disabled,
        'aria-disabled': disabled || child.props['aria-disabled'] || undefined,
        onClick: handleClick,
    });
}

export function renderOverlayClose(
    component: string,
    { children, asChild = true, disabled: closeDisabled = false }: OverlayCloseProps,
    state: Pick<OverlayOpenState, 'onClose'>,
): ReactElement {
    if (!isValidElement(children)) {
        throw new Error(`${component} expects a single React element child`);
    }

    const child = children as ReactElement<DisableableProps>;
    const disabled = closeDisabled || isDisabledProp(child.props);

    const handleClick: MouseEventHandler = (event) => {
        if (disabled) {
            event.preventDefault();
            return;
        }
        child.props.onClick?.(event);
        if (!event.defaultPrevented) {
            state.onClose();
        }
    };

    if (!asChild) {
        return (
            <button type="button" disabled={disabled} aria-disabled={disabled || undefined} onClick={handleClick}>
                {children}
            </button>
        );
    }

    return cloneElement(child, {
        disabled: disabled || child.props.disabled,
        'aria-disabled': disabled || child.props['aria-disabled'] || undefined,
        onClick: handleClick,
    });
}

/** Apply disabled + optional click without forcing open (e.g. PopupMenu trigger owned by gate-ui). */
export function applyDisabledToChild(
    component: string,
    { children, asChild = true, disabled: triggerDisabled = false }: OverlayTriggerProps,
    rootDisabled: boolean,
): ReactElement {
    if (!isValidElement(children)) {
        throw new Error(`${component} expects a single React element child`);
    }

    const child = children as ReactElement<DisableableProps>;
    const disabled = rootDisabled || triggerDisabled || isDisabledProp(child.props);

    if (!asChild) {
        return (
            <button type="button" disabled={disabled} aria-disabled={disabled || undefined}>
                {children}
            </button>
        );
    }

    if (!disabled) return child;

    return cloneElement(child, {
        disabled: true,
        'aria-disabled': true,
        onClick: (event) => {
            event.preventDefault();
            // still allow child onClick? No — fully block when disabled
        },
    });
}
