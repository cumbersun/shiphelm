import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode, type RefObject } from 'react';

export interface WorkbenchVirtualRow<T> {
    key: string;
    /** Initial estimate including spacing; measured after mounting. */
    height: number;
    value: T;
}
const OVERSCAN = 400;
const EMPTY_KEYS: string[] = [];

function MeasuredRow({ rowKey, top, onMeasure, children }: {
    rowKey: string; top: number; onMeasure: (key: string, height: number) => void; children: ReactNode;
}) {
    const ref = useRef<HTMLDivElement>(null);
    useLayoutEffect(() => {
        const node = ref.current;
        if (!node) return;
        const measure = () => onMeasure(rowKey, node.getBoundingClientRect().height);
        measure();
        const observer = new ResizeObserver(measure);
        observer.observe(node);
        return () => observer.disconnect();
    }, [rowKey, onMeasure]);
    return <div ref={ref} data-virtual-row={rowKey} style={{ position: 'absolute', top, width: '100%' }}>{children}</div>;
}

/** Shared by the full-data board and inbox. Scroll work is O(log n + visible rows). */
export function WorkbenchVirtualRows<T>({ rows, scrollRef, renderRow, pinnedKeys = EMPTY_KEYS, locateKey, onLocated }: {
    rows: WorkbenchVirtualRow<T>[];
    scrollRef: RefObject<HTMLDivElement>;
    renderRow: (row: WorkbenchVirtualRow<T>) => ReactNode;
    pinnedKeys?: string[];
    locateKey?: string;
    onLocated?: (key: string) => void;
}) {
    const containerRef = useRef<HTMLDivElement>(null);
    const sizes = useRef(new Map<string, number>());
    const [measurement, setMeasurement] = useState(0);
    const [viewport, setViewport] = useState({ top: 0, height: 600 });
    const [focusedKey, setFocusedKey] = useState<string>();
    const lastLocated = useRef<string>();
    const onMeasure = useCallback((key: string, height: number) => {
        if (height > 0 && sizes.current.get(key) !== height) {
            sizes.current.set(key, height);
            setMeasurement(value => value + 1);
        }
    }, []);
    const layout = useMemo(() => {
        let total = 0;
        const indexes = new Map<string, number>();
        const offsets = rows.map((row, index) => {
            indexes.set(row.key, index);
            const top = total;
            total += sizes.current.get(row.key) ?? row.height;
            return top;
        });
        return { offsets, total, indexes };
    }, [rows, measurement]);

    useLayoutEffect(() => {
        const valid = new Set(rows.map(row => row.key));
        for (const key of sizes.current.keys()) if (!valid.has(key)) sizes.current.delete(key);
    }, [rows]);
    useEffect(() => {
        const root = scrollRef.current;
        if (!root) return;
        let frame = 0;
        const sync = () => {
            const height = root.clientHeight || 600;
            const top = Math.min(root.scrollTop, Math.max(0, (root.scrollHeight || layout.total) - height));
            if (root.scrollTop > top) root.scrollTop = top;
            setViewport(previous => previous.top === top && previous.height === height ? previous : { top, height });
        };
        const onScroll = () => {
            cancelAnimationFrame(frame);
            frame = requestAnimationFrame(sync);
        };
        sync();
        const observer = new ResizeObserver(sync);
        observer.observe(root);
        root.addEventListener('scroll', onScroll, { passive: true });
        return () => { cancelAnimationFrame(frame); observer.disconnect(); root.removeEventListener('scroll', onScroll); };
    }, [scrollRef, layout.total]);

    useEffect(() => {
        if (!locateKey) { lastLocated.current = undefined; return; }
        if (lastLocated.current === locateKey) return;
        const index = layout.indexes.get(locateKey);
        const root = scrollRef.current;
        if (index === undefined || !root) return;
        const top = Math.max(0, layout.offsets[index] - (viewport.height - rows[index].height) / 2);
        root.scrollTop = top;
        setViewport(previous => ({ ...previous, top }));
        lastLocated.current = locateKey;
    }, [locateKey, layout, rows, scrollRef, viewport.height]);

    // Binary search avoids scanning thousands of rows on each scroll frame.
    const lowerBound = (offset: number) => {
        let low = 0;
        let high = rows.length;
        while (low < high) {
            const mid = (low + high) >>> 1;
            if (layout.offsets[mid] < offset) low = mid + 1; else high = mid;
        }
        return low;
    };
    const first = Math.max(0, lowerBound(viewport.top - OVERSCAN) - 1);
    const end = Math.min(rows.length, lowerBound(viewport.top + viewport.height + OVERSCAN));
    const indexes = new Set<number>();
    for (let index = first; index < end; index++) indexes.add(index);
    for (const key of [...pinnedKeys, ...(focusedKey ? [focusedKey] : [])]) {
        const index = layout.indexes.get(key);
        if (index !== undefined) indexes.add(index);
    }
    useLayoutEffect(() => {
        if (!locateKey || !onLocated) return;
        const node = Array.from(containerRef.current?.children ?? []).find(child => (child as HTMLElement).dataset.virtualRow === locateKey);
        if (node) onLocated(locateKey);
    }, [locateKey, first, end, onLocated]);

    return <div ref={containerRef} data-workbench-virtual-list style={{ position: 'relative', height: layout.total, width: '100%', flexShrink: 0, overflowAnchor: 'none' }}
        onFocusCapture={event => setFocusedKey((event.target as HTMLElement).closest<HTMLElement>('[data-virtual-row]')?.dataset.virtualRow)}
        onBlurCapture={event => {
            if (!event.currentTarget.contains(event.relatedTarget as Node | null)) setFocusedKey(undefined);
        }}>
        {[...indexes].sort((a, b) => a - b).map(index => <MeasuredRow key={rows[index].key} rowKey={rows[index].key} top={layout.offsets[index]} onMeasure={onMeasure}>{renderRow(rows[index])}</MeasuredRow>)}
    </div>;
}
