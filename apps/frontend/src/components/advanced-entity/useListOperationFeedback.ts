import { useEffect, useRef, useState } from 'react';

/** A fetch alone never owns a toolbar spinner. Only the initiating control does. */
export function useListOperationFeedback(pending: boolean, scope: string) {
    const [operation, setOperation] = useState<{ source: string; scope: string; settled?: boolean }>();
    const wasPending = useRef(pending);
    useEffect(() => { setOperation(undefined); }, [scope]);
    useEffect(() => {
        if (wasPending.current && !pending) setOperation(current => current ? { ...current, settled: true } : current);
        wasPending.current = pending;
    }, [pending]);
    return {
        begin: (source: string) => setOperation({ source, scope }),
        reset: () => setOperation(undefined),
        owns: (source: string) => operation?.scope === scope && operation.source === source && !operation.settled,
        matches: (source: string) => operation?.scope === scope && operation.source === source,
    };
}
