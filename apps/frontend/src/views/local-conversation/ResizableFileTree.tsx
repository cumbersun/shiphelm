import '@/ui/drawerResize.css';
import { useEffect, useRef, useState, type ReactNode } from 'react';

export function treeWidthLimits(viewport: number, available: number) {
    const base = viewport <= 700 ? 140 : viewport <= 1100 ? 150 : 210;
    const max = Math.max(0, Math.min(base * 3, available - Math.min(240, available / 2)));
    return { base, min: Math.min(120, max), max };
}

export function ResizableFileTree({ open, children }: { open: boolean; children: ReactNode }) {
    const anchor = useRef<HTMLDivElement>(null);
    const [limits, setLimits] = useState(() => treeWidthLimits(window.innerWidth, window.innerWidth));
    const [preferred, setPreferred] = useState<number>();
    const [resizing, setResizing] = useState(false);
    const drag = useRef<{ x: number; width: number; rtl: boolean }>();
    const width = Math.max(limits.min, Math.min(preferred ?? limits.base, limits.max));
    useEffect(() => {
        const parent = anchor.current?.parentElement;
        if (!parent) return;
        const measure = () => setLimits(treeWidthLimits(window.innerWidth, parent.getBoundingClientRect().width));
        measure();
        const observer = typeof ResizeObserver === 'undefined' ? undefined : new ResizeObserver(measure);
        observer?.observe(parent); window.addEventListener('resize', measure);
        return () => { observer?.disconnect(); window.removeEventListener('resize', measure); };
    }, []);
    const clamp = (next: number) => Math.max(limits.min, Math.min(next, limits.max));
    return <div ref={anchor} className="cli-tree-resizable" hidden={!open} style={{ width }}>
        <div className="drawer-resize-handle cli-tree-resize-handle" data-resizing={resizing || undefined} role="separator" tabIndex={0} aria-label="调整文件目录宽度" aria-orientation="vertical" aria-valuemin={limits.min} aria-valuemax={Math.round(limits.max)} aria-valuenow={Math.round(width)}
            onPointerDown={(event) => { if (event.button !== 0) return; event.preventDefault(); event.currentTarget.focus(); setResizing(true); drag.current = { x: event.clientX, width, rtl: getComputedStyle(event.currentTarget).direction === 'rtl' }; event.currentTarget.setPointerCapture(event.pointerId); }}
            onPointerMove={(event) => { if (drag.current) setPreferred(clamp(drag.current.width + (event.clientX - drag.current.x) * (drag.current.rtl ? 1 : -1))); }}
            onPointerUp={(event) => { drag.current = undefined; setResizing(false); event.currentTarget.releasePointerCapture(event.pointerId); }}
            onPointerCancel={() => { drag.current = undefined; setResizing(false); }} onLostPointerCapture={() => { drag.current = undefined; setResizing(false); }}
            onDoubleClick={() => setPreferred(undefined)}
            onKeyDown={(event) => {
                const rtl = getComputedStyle(event.currentTarget).direction === 'rtl';
                if (event.key === 'ArrowLeft' || event.key === 'ArrowRight') { event.preventDefault(); event.stopPropagation(); setPreferred(clamp(width + (event.key === 'ArrowLeft' ? 16 : -16) * (rtl ? -1 : 1))); }
                if (event.key === 'Enter' || event.key === 'Home') { event.preventDefault(); setPreferred(undefined); }
                if (event.key === 'End') { event.preventDefault(); setPreferred(limits.max); }
            }} />
        {children}
    </div>;
}
