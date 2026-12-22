import { useEffect, useRef } from 'react';

/** Restore keyboard focus after replacing an editor, without reopening hover previews on pointer dismissal. */
export function usePropertyEditFocus<T extends HTMLElement = HTMLButtonElement>(opened: boolean) {
    const triggerRef = useRef<T>(null);
    const wasOpen = useRef(false);
    const restoreFocus = useRef(true);
    useEffect(() => {
        if (!opened) return;
        restoreFocus.current = true;
        const onPointerDown = () => { restoreFocus.current = false; };
        const onKeyDown = (event: KeyboardEvent) => {
            if (event.key === 'Escape' && !event.isComposing) restoreFocus.current = true;
        };
        document.addEventListener('pointerdown', onPointerDown, true);
        document.addEventListener('keydown', onKeyDown, true);
        return () => {
            document.removeEventListener('pointerdown', onPointerDown, true);
            document.removeEventListener('keydown', onKeyDown, true);
        };
    }, [opened]);
    useEffect(() => {
        const closed = wasOpen.current && !opened;
        wasOpen.current = opened;
        if (!closed || !restoreFocus.current) return;
        const frame = requestAnimationFrame(() => {
            if (document.activeElement === document.body) triggerRef.current?.focus();
        });
        return () => cancelAnimationFrame(frame);
    }, [opened]);
    return triggerRef;
}
