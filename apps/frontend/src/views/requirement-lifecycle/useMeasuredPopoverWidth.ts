import { useCallback, useRef, useState } from 'react';

export function useMeasuredPopoverWidth<T extends HTMLElement>() {
    const observerRef = useRef<ResizeObserver | null>(null);
    const [width, setWidth] = useState<number>();

    const targetRef = useCallback((node: T | null) => {
        observerRef.current?.disconnect();
        observerRef.current = null;

        if (!node) return;

        const updateWidth = () => {
            const nextWidth = Math.round(node.getBoundingClientRect().width);
            if (nextWidth > 0) setWidth(nextWidth);
        };

        updateWidth();
        observerRef.current = new ResizeObserver(updateWidth);
        observerRef.current.observe(node);
    }, []);

    return { targetRef, width };
}
