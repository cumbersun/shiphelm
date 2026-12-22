/** Opt-in right-sheet resizing, independent of navigation and form drawers. */
import { useEffect, useRef, useState, type CSSProperties } from 'react';
const DEFAULT_WIDTH = 768;
const MIN_WIDTH = 480;
const MAX_WIDTH = 1120;
const limits = (viewport: number) => ({ min: Math.min(MIN_WIDTH, viewport), max: Math.min(MAX_WIDTH, Math.max(MIN_WIDTH, viewport - 32)) });
const clamp = (width: number, viewport: number) => Math.max(limits(viewport).min, Math.min(limits(viewport).max, width));
function storedWidth(key?: string) {
    try { const value = Number(key && localStorage.getItem(key)); return Number.isFinite(value) && value > 0 ? Math.max(MIN_WIDTH, Math.min(MAX_WIDTH, value)) : DEFAULT_WIDTH; }
    catch { return DEFAULT_WIDTH; }
}
export function useSheetResize(key: string | undefined, enabled: boolean, open: boolean, controls: string) {
    const [preferred, setPreferred] = useState(() => storedWidth(key));
    const [viewport, setViewport] = useState(() => window.innerWidth);
    const [resizing, setResizing] = useState(false);
    const drag = useRef<{ x: number; width: number; pointerId: number }>();
    const width = clamp(preferred, viewport);
    const update = (value: number) => {
        const next = clamp(value, viewport); setPreferred(next);
        try { if (key) localStorage.setItem(key, String(next)); } catch { /* Keep the current width in memory. */ }
    };
    useEffect(() => {
        if (!enabled || !open) { drag.current = undefined; setResizing(false); return; }
        const resize = () => { setViewport(window.innerWidth); drag.current = undefined; setResizing(false); };
        resize(); window.addEventListener('resize', resize);
        return () => window.removeEventListener('resize', resize);
    }, [enabled, open]);
    const stop = () => { drag.current = undefined; setResizing(false); };
    return {
        style: enabled ? { '--sheet-width': `${width}px` } as CSSProperties : undefined,
        handle: enabled && open && viewport >= 768 ? <div role="separator" tabIndex={0} className="sheet-resize-handle" aria-label="调整抽屉宽度" aria-orientation="vertical" aria-controls={controls}
            aria-valuemin={limits(viewport).min} aria-valuemax={limits(viewport).max} aria-valuenow={width} aria-valuetext={`${width} 像素`} data-resizing={resizing || undefined}
            onPointerDown={event => {
                if (event.button !== 0) return;
                event.preventDefault(); event.currentTarget.focus(); event.currentTarget.setPointerCapture(event.pointerId);
                drag.current = { x: event.clientX, width, pointerId: event.pointerId }; setResizing(true);
            }}
            onPointerMove={event => { if (drag.current && drag.current.pointerId === event.pointerId) update(drag.current.width + drag.current.x - event.clientX); }}
            onPointerUp={stop} onPointerCancel={stop} onLostPointerCapture={stop} onDoubleClick={() => update(DEFAULT_WIDTH)}
            onKeyDown={event => {
                const value = { ArrowLeft: width + 16, ArrowRight: width - 16, Home: limits(viewport).min, End: limits(viewport).max }[event.key];
                if (value !== undefined) { event.preventDefault(); update(value); }
            }} /> : null,
    };
}
