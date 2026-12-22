import { useEffect, useRef, type ReactNode } from 'react';

/** Render in Gate Select's optionsInnerContent so listeners follow the portalled list's lifetime. */
export function SelectInfiniteScroll({ enabled, hasMore, loading, onLoadMore, children }: {
    enabled: boolean;
    hasMore?: boolean;
    loading?: boolean;
    onLoadMore?: () => Promise<unknown>;
    children?: ReactNode;
}) {
    const markerRef = useRef<HTMLDivElement>(null);

    useEffect(() => {
        const element = markerRef.current?.closest<HTMLElement>('[role="listbox"]');
        if (!enabled || !hasMore || loading || !onLoadMore || !element) return undefined;
        let pending = false;
        const handleScroll = () => {
            if (pending || element.scrollTop + element.clientHeight < element.scrollHeight - 32) return;
            pending = true;
            void onLoadMore().catch(() => undefined).finally(() => { pending = false; });
        };
        element.addEventListener('scroll', handleScroll, { passive: true });
        return () => element.removeEventListener('scroll', handleScroll);
    }, [enabled, hasMore, loading, onLoadMore]);

    return <div ref={markerRef}>{children}</div>;
}
