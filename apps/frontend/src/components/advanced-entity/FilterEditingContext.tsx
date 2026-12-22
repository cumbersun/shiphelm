import { createContext, useContext, useEffect, useId, useRef, useState } from 'react';

export const FilterEditingContext = createContext<{
    showErrors: boolean;
    setNestedOpen: (id: string, open: boolean, close?: () => void) => void;
}>({ showErrors: false, setNestedOpen: () => undefined });

/** Each nested portal owns its registration, including cleanup when a row is removed. */
export function useFilterDropdown(close?: () => void) {
    const triggerRef = useRef<HTMLElement | null>(null);
    const triggerContainerRef = useRef<Element | null>(null);
    const closeRef = useRef(close);
    closeRef.current = close;
    const { setNestedOpen } = useContext(FilterEditingContext);
    const id = useId();
    const [opened, setOpened] = useState(false);
    useEffect(() => () => setNestedOpen(id, false), [id, setNestedOpen]);
    const onOpenChange = (open: boolean) => {
        setOpened(open);
        setNestedOpen(id, open, closeRef.current);
    };
    const gateProps = {
        'aria-expanded': opened,
        onDropdownOpen: () => {
            triggerRef.current = document.activeElement instanceof HTMLElement ? document.activeElement : null;
            triggerContainerRef.current = triggerRef.current?.closest('.filter-value') ?? null;
            onOpenChange(true);
        },
        onDropdownClose: () => {
            onOpenChange(false);
            // Search inputs live in a portal. Return focus after that portal closes,
            // but never steal focus from a different control clicked by the user.
            requestAnimationFrame(() => {
                if (document.activeElement !== document.body && !document.activeElement?.closest('.filter-select-menu')) return;
                const trigger = triggerRef.current?.isConnected ? triggerRef.current
                    : triggerContainerRef.current?.querySelector<HTMLElement>('button[aria-expanded], input');
                trigger?.focus();
            });
        },
    };
    return {
        ...gateProps,
        gateProps,
        onOpenChange,
    };
}
