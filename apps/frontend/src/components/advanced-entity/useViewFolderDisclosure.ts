import { useEffect, useState } from 'react';

export const FOLDER_TRANSITION_MS = 180;

/** Keep closing descendants mounted until the height transition has finished. */
export function useViewFolderDisclosure() {
    const [collapsed, setCollapsed] = useState<Set<string>>(new Set());
    const [moving, setMoving] = useState<Set<string>>(new Set());
    useEffect(() => {
        if (!moving.size) return;
        // Start the cleanup clock after React commits the rows, so rendering time
        // does not cut short the CSS transition on large folders.
        const timer = window.setTimeout(() => setMoving(new Set()), FOLDER_TRANSITION_MS);
        return () => window.clearTimeout(timer);
    }, [moving]);

    function toggleFolder(id: string) {
        setCollapsed(current => {
            const next = new Set(current);
            if (next.has(id)) next.delete(id); else next.add(id);
            return next;
        });
        if (!window.matchMedia?.('(prefers-reduced-motion: no-preference)').matches) return;

        setMoving(current => new Set(current).add(id));
    }

    return { collapsed, setCollapsed, moving, toggleFolder };
}
