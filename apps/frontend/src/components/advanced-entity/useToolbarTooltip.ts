import { useLayoutEffect, useRef, useState } from 'react';

/** Returning focus from an editor must not reopen its summary. A fresh hover or tab can. */
export function useToolbarTooltip(editorOpen: boolean) {
    const [visible, setVisible] = useState(false);
    const suppressed = useRef(false);
    const timer = useRef<ReturnType<typeof setTimeout>>();
    const hide = () => { clearTimeout(timer.current); setVisible(false); };
    const show = () => {
        if (editorOpen || suppressed.current) return;
        clearTimeout(timer.current);
        timer.current = setTimeout(() => setVisible(true), 250);
    };
    useLayoutEffect(() => {
        hide();
        if (editorOpen) suppressed.current = true;
        return () => clearTimeout(timer.current);
    }, [editorOpen]);
    return {
        opened: !editorOpen && visible,
        triggerProps: {
            onMouseEnter: () => { if (!editorOpen) { suppressed.current = false; show(); } },
            onMouseLeave: hide,
            onFocus: show,
            onBlur: () => { hide(); if (!editorOpen) suppressed.current = false; },
            onKeyDown: (event: React.KeyboardEvent) => {
                if (event.key === 'Escape') { hide(); suppressed.current = true; }
            },
        },
    };
}
