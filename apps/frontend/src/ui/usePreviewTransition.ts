import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { useReducedMotion } from 'framer-motion';

/** Gate forwards transitionProps to Mantine, although its public type omits it. */
export function usePreviewTransition(open: boolean, onClose: () => void, sessionKey: string) {
    const reduced = useReducedMotion();
    // Mount closed first so conditionally mounted previews also get an enter transition.
    const [entered, setEntered] = useState(false);
    const [closing, setClosing] = useState(false);
    const pendingClose = useRef(false);
    const trigger = useRef<HTMLElement | null>(null);
    const callback = useRef(onClose);
    callback.current = onClose;

    useLayoutEffect(() => {
        if (open) trigger.current = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    }, [open]);

    useEffect(() => {
        pendingClose.current = false;
        setClosing(false);
        setEntered(open);
    }, [open, sessionKey]);

    const close = () => {
        if (pendingClose.current) return;
        pendingClose.current = true;
        setClosing(true);
    };

    const onExited = () => {
        if (!pendingClose.current) return;
        pendingClose.current = false;
        // Let the caller clear preview data / revoke object URLs only after exit.
        callback.current();
        if (trigger.current?.isConnected) trigger.current.focus({ preventScroll: true });
    };

    return {
        opened: open && entered && !closing,
        close,
        classNames: {
            root: `preview-motion-root${closing || !open ? ' preview-motion-exit' : ''}`,
            content: 'preview-motion-content',
            overlay: 'preview-motion-overlay',
        },
        transitionProps: {
            transition: {
                in: { opacity: 1, transform: 'translateY(0) scale(1)' },
                out: { opacity: 0, transform: reduced ? 'none' : 'translateY(8px) scale(0.98)' },
                transitionProperty: reduced ? 'opacity' : 'opacity, transform',
            },
            duration: reduced ? 0 : 220,
            exitDuration: reduced ? 0 : 150,
            timingFunction: 'cubic-bezier(0.22, 1, 0.36, 1)',
            onExited,
        },
    };
}
