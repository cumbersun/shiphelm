import { useEffect, useRef } from 'react';

const activeDropdowns: symbol[] = [];

/** Close only the last opened dropdown, including when a portal leaves focus on body.
 * Modal callers must also disable their window-capture Escape while a dropdown is open.
 * Closing here must not change the caller's selection/commit rules.
 */
export function useDropdownEscape(open: boolean, onClose: () => void) {
    const closeRef = useRef(onClose);
    closeRef.current = onClose;
    useEffect(() => {
        if (!open) return;
        const id = Symbol('dropdown');
        activeDropdowns.push(id);
        const handleKeyDown = (event: KeyboardEvent) => {
            if (event.key !== 'Escape' || activeDropdowns[activeDropdowns.length - 1] !== id) return;
            event.stopImmediatePropagation();
            if (event.isComposing) return;
            event.preventDefault();
            closeRef.current();
        };
        document.addEventListener('keydown', handleKeyDown, true);
        return () => {
            activeDropdowns.splice(activeDropdowns.indexOf(id), 1);
            document.removeEventListener('keydown', handleKeyDown, true);
        };
    }, [open]);
}
