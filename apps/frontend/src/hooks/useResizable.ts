import { useCallback, useEffect, useRef, useState } from 'react';

interface UseResizableOptions {
    defaultWidth: number;
    minWidth: number;
    maxWidth?: number;
    storageKey?: string;
    /** 'left'：把手在面板右侧（向右拖变宽）；'right'：把手在面板左侧（向左拖变宽）。 */
    direction?: 'left' | 'right';
}

// 可拖拽宽度（对齐 Pilot useResizable）：本地持久化、min/max 夹取、拖拽中锁选区。
export function useResizable({ defaultWidth, minWidth, maxWidth, storageKey, direction = 'left' }: UseResizableOptions) {
    const [width, setWidth] = useState(defaultWidth);
    const [dragging, setDragging] = useState(false);
    const draggingRef = useRef(false);
    const startX = useRef(0);
    const startWidth = useRef(0);
    const initialized = useRef(false);

    useEffect(() => {
        if (initialized.current) return;
        initialized.current = true;
        if (!storageKey) return;
        const saved = localStorage.getItem(storageKey);
        if (saved) {
            const parsed = Number.parseInt(saved, 10);
            const withinMax = maxWidth === undefined || parsed <= maxWidth;
            if (!Number.isNaN(parsed) && parsed >= minWidth && withinMax) setWidth(parsed);
        }
    }, [storageKey, minWidth, maxWidth]);

    useEffect(() => {
        if (!initialized.current || !storageKey) return;
        localStorage.setItem(storageKey, String(width));
    }, [width, storageKey]);

    const onMouseDown = useCallback(
        (e: React.MouseEvent) => {
            e.preventDefault();
            draggingRef.current = true;
            setDragging(true);
            startX.current = e.clientX;
            startWidth.current = width;
            document.body.style.userSelect = 'none';
            document.body.style.cursor = 'col-resize';

            const onMouseMove = (ev: MouseEvent) => {
                if (!draggingRef.current) return;
                const delta = ev.clientX - startX.current;
                const newWidth = direction === 'left' ? startWidth.current + delta : startWidth.current - delta;
                const clamped = maxWidth === undefined ? Math.max(minWidth, newWidth) : Math.max(minWidth, Math.min(maxWidth, newWidth));
                setWidth(clamped);
            };
            const onMouseUp = () => {
                draggingRef.current = false;
                setDragging(false);
                document.body.style.userSelect = '';
                document.body.style.cursor = '';
                window.removeEventListener('mousemove', onMouseMove);
                window.removeEventListener('mouseup', onMouseUp);
            };
            window.addEventListener('mousemove', onMouseMove);
            window.addEventListener('mouseup', onMouseUp);
        },
        [width, minWidth, maxWidth, direction],
    );

    return { width: `${width}px`, dragging, onMouseDown };
}
