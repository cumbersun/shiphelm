import { useCallback, useEffect, useRef, useState } from 'react';
export function useResource<T>(
    load: () => Promise<T>,
    key: string,
    retainData = false,
) {
    const loader = useRef(load);
    loader.current = load;
    const sequence = useRef(0);
    const [state, setState] = useState<{
        key?: string;
        data?: T;
        error?: Error;
        loading: boolean;
    }>({ loading: true });
    const refresh = useCallback(async () => {
        const current = ++sequence.current;
        setState((previous) => ({
            key,
            data:
                retainData || previous.key === key ? previous.data : undefined,
            loading: true,
        }));
        try {
            const data = await loader.current();
            if (current === sequence.current)
                setState({ key, data, loading: false });
        } catch (error) {
            if (current === sequence.current)
                setState((previous) => ({
                    key,
                    data:
                        (error as { status?: number }).status === 401 ||
                        (error as { status?: number }).status === 403
                            ? undefined
                            : previous.data,
                    error: error as Error,
                    loading: false,
                }));
        }
    }, [key, retainData]);
    useEffect(() => {
        void refresh();
        return () => {
            sequence.current++;
        };
    }, [key, refresh]);
    return {
        ...(retainData || state.key === key ? state : { loading: true }),
        refresh,
    };
}
