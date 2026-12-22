import { useEffect, useState } from 'react';

function readClosed(key: string | null): Set<string> {
    if (key) {
        try {
            const value: unknown = JSON.parse(localStorage.getItem(key) ?? '[]');
            if (Array.isArray(value) && value.every(item => typeof item === 'string')) return new Set(value);
        } catch { /* Unavailable or invalid storage defaults to expanded. */ }
    }
    return new Set();
}

/** List preferences are independent of the board and never shared across users. */
export function useListCollapsedGroups(userId?: string) {
    const key = userId ? `workbench-list-collapsed-groups:${userId}` : null;
    const [state, setState] = useState(() => ({ key, closed: readClosed(key) }));
    if (state.key !== key) setState({ key, closed: readClosed(key) });
    useEffect(() => {
        if (!key || state.key !== key) return;
        try { localStorage.setItem(key, JSON.stringify([...state.closed])); } catch { /* Retain in-memory preferences. */ }
    }, [key, state]);
    const setClosed = (update: Set<string> | ((previous: Set<string>) => Set<string>)) => {
        setState(previous => ({ key, closed: typeof update === 'function' ? update(previous.closed) : update }));
    };
    return [state.closed, setClosed] as const;
}
