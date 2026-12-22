import { useCallback, useState } from 'react';

/** Keep paging tied to the visible query scope, before its next request or slice. */
export function useListPagination(scope: string, total?: number, initialPageSize: number | (() => number) = 20) {
    const [state, setState] = useState(() => ({
        scope,
        page: 1,
        pageSize: typeof initialPageSize === 'function' ? initialPageSize() : initialPageSize,
    }));
    const lastPage = total === undefined ? Infinity : Math.max(1, Math.ceil(total / state.pageSize));
    const page = state.scope === scope ? Math.min(state.page, lastPage) : 1;
    if (state.scope !== scope || state.page !== page) setState({ ...state, scope, page });

    const onChange = useCallback((nextPage: number, pageSize: number) => {
        setState(current => ({ scope, pageSize, page: current.pageSize === pageSize ? Math.max(1, nextPage) : 1 }));
    }, [scope]);
    const syncTotal = useCallback((count: number) => {
        setState(current => {
            const last = Math.max(1, Math.ceil(count / current.pageSize));
            return current.scope === scope && current.page > last ? { ...current, page: last } : current;
        });
    }, [scope]);

    return { page, pageSize: state.pageSize, onChange, syncTotal };
}
