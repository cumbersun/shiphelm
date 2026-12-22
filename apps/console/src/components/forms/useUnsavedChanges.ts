import { useEffect, useState } from 'react';

export function useUnsavedChanges(dirty: boolean, busy: boolean) {
    const [pending, setPending] = useState<(() => void) | null>(null);
    useEffect(() => {
        if (!dirty && !busy) return;
        const warn = (event: BeforeUnloadEvent) => {
            event.preventDefault();
            event.returnValue = '';
        };
        window.addEventListener('beforeunload', warn);
        return () => window.removeEventListener('beforeunload', warn);
    }, [dirty, busy]);
    return {
        pending,
        requestLeave: (action: () => void) => {
            if (busy) return;
            if (dirty) setPending(() => action);
            else action();
        },
        cancel: () => setPending(null),
        discard: () => {
            setPending(null);
            pending?.();
        },
    };
}
