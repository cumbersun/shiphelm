import { useCallback, useState } from 'react';

/** Reset before the query is rendered, so a new scope never requests an old offset. */
export function useMetricsDrilldownPagination(scope: string, pageSize: number) {
    const [state, setState] = useState({ scope, page: 1 });
    const page = state.scope === scope ? state.page : 1;
    if (state.scope !== scope) setState({ scope, page: 1 });
    const setPage = useCallback((next: number) => setState({ scope, page: Math.max(1, next) }), [scope]);
    const syncTotal = useCallback((total: number) => {
        const lastPage = Math.max(1, Math.ceil(total / pageSize));
        setState(current => current.scope === scope && current.page > lastPage
            ? { scope, page: lastPage } : current);
    }, [scope, pageSize]);
    return { page, setPage, syncTotal };
}
