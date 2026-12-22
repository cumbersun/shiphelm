import { useEffect, useRef } from 'react';

/** Local completion can precede platform persistence/projection; follow briefly,
 * then leave recovery to the existing step polling. Never mutate form drafts. */
export function useWorkflowResultRefresh(
    scope: string,
    runs: readonly { id: string; status: string }[] | undefined,
    refresh: (() => void | Promise<void>) | undefined,
) {
    const latest = useRef(refresh);
    latest.current = refresh;
    const completed = refresh ? (runs ?? []).filter((run) => run.status === 'completed').map((run) => run.id).sort().join('|') : '';
    useEffect(() => {
        if (!scope || !completed) return;
        let disposed = false;
        let timer: ReturnType<typeof setTimeout> | undefined;
        const delays = [500, 1000, 2000];
        let attempt = 0;
        const update = async () => {
            try { await latest.current?.(); } catch { /* Existing query error/retry UI remains authoritative. */ }
            if (!disposed && attempt < delays.length) timer = setTimeout(() => { void update(); }, delays[attempt++]);
        };
        void update();
        return () => { disposed = true; clearTimeout(timer); };
    }, [scope, completed]);
}
