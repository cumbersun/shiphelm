import { useCallback, useEffect, useRef } from 'react';

/** Shared dismissal boundary for filter builders with portalled dropdowns. */
export function useFilterPopoverLayers(open: boolean) {
    const nested = useRef(new Map<string, (() => void) | undefined>());
    const escapeFromNested = useRef(false);
    const setNestedOpen = useCallback((id: string, next: boolean, close?: () => void) => {
        if (next) nested.current.set(id, close); else nested.current.delete(id);
    }, []);
    useEffect(() => {
        if (!open) { nested.current.clear(); return; }
        // Snapshot before inner menus handle Escape and unregister themselves.
        const captureEscape = (event: KeyboardEvent) => {
            if (event.key === 'Escape') {
                escapeFromNested.current = nested.current.size > 0 || event.isComposing;
                const handlers = [...nested.current.values()];
                const close = handlers[handlers.length - 1];
                if (close && !event.isComposing) {
                    event.preventDefault();
                    event.stopPropagation();
                    close();
                }
                window.setTimeout(() => { escapeFromNested.current = false; }, 0);
            }
        };
        document.addEventListener('keydown', captureEscape, true);
        return () => document.removeEventListener('keydown', captureEscape, true);
    }, [open]);

    return { nested, escapeFromNested, setNestedOpen };
}
