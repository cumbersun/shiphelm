import { useLayoutEffect, useRef } from 'react';
const SIDEBAR_FIELD_CLEAR_SELECTOR = '[data-sidebar-field-clear]';
const SIDEBAR_FIELD_PORTAL_SELECTOR = '[role="listbox"], [data-floating-ui-portal], [class*="Popover"], [class*="dropdown"], [class*="gui_"]';
function isInsideOverlayLayer(target: Element, container: HTMLElement | null) {
    if (target.closest(SIDEBAR_FIELD_PORTAL_SELECTOR)) return true;
    const targetLayer = target.closest('body > *');
    if (!targetLayer) return false;
    return targetLayer !== (container?.closest('body > *') ?? null);
}

export function useSidebarFieldPointerDismiss({
    editing,
    containerRef,
    onClear,
    onDismiss,
}: {
    editing: boolean;
    containerRef: React.RefObject<HTMLElement | null>;
    onClear: () => void;
    onDismiss: () => void;
}) {
    const onClearRef = useRef(onClear);
    const onDismissRef = useRef(onDismiss);
    onClearRef.current = onClear;
    onDismissRef.current = onDismiss;

    useLayoutEffect(() => {
        if (!editing) return undefined;
        const handlePointerDown = (event: PointerEvent) => {
            const target = event.target;
            if (!(target instanceof Element)) return;
            if (target.closest(SIDEBAR_FIELD_CLEAR_SELECTOR)) {
                event.preventDefault();
                event.stopPropagation();
                onClearRef.current();
                return;
            }
            if (containerRef.current?.contains(target)) return;
            if (isInsideOverlayLayer(target, containerRef.current)) return;
            onDismissRef.current();
        };
        document.addEventListener('pointerdown', handlePointerDown, true);
        return () => document.removeEventListener('pointerdown', handlePointerDown, true);
    }, [containerRef, editing]);
}

export function SidebarFieldClearButton({ ariaLabel, onClear }: { ariaLabel: string; onClear?: () => void }) {
    return (
        <button
            type="button"
            data-sidebar-field-clear=""
            onClick={onClear}
            className="inline-flex size-6 shrink-0 cursor-pointer items-center justify-center rounded-full border-0 bg-transparent p-0 hover:bg-[var(--color-cmpt-button-soft,#f5f6f7)]"
            aria-label={ariaLabel}
        >
            <svg width="12" height="12" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" aria-hidden><path d="m4 4 8 8M12 4l-8 8" /></svg>
        </button>
    );
}
