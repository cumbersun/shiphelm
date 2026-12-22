import { useRef, useState, type PointerEvent } from 'react';

export const SIDEBAR_WIDTH_KEY = 'codrive-console-sidebar-width';
export const DEFAULT_SIDEBAR_WIDTH = 208;
const MIN_WIDTH = 184;
const MAX_WIDTH = 320;
const clamp = (width: number) => Math.min(MAX_WIDTH, Math.max(MIN_WIDTH, width));

export function readSidebarWidth() {
    try {
        const value = Number(localStorage.getItem(SIDEBAR_WIDTH_KEY));
        return Number.isFinite(value) && value > 0 ? clamp(value) : DEFAULT_SIDEBAR_WIDTH;
    } catch { return DEFAULT_SIDEBAR_WIDTH; }
}

export function SidebarResizeHandle({ width, onChange }: { width: number; onChange: (width: number) => void }) {
    const drag = useRef<{ x: number; width: number; pointerId: number }>();
    const [resizing, setResizing] = useState(false);
    function update(value: number) {
        const next = clamp(value);
        onChange(next);
        try { localStorage.setItem(SIDEBAR_WIDTH_KEY, String(next)); } catch { /* Keep the in-memory preference. */ }
    }
    function stop(event: PointerEvent<HTMLDivElement>) {
        if (drag.current?.pointerId !== event.pointerId) return;
        drag.current = undefined;
        setResizing(false);
    }
    return (
        <div
            role="separator"
            tabIndex={0}
            aria-label="调整侧栏宽度"
            aria-orientation="vertical"
            aria-controls="desktop-sidebar"
            aria-valuemin={MIN_WIDTH}
            aria-valuemax={MAX_WIDTH}
            aria-valuenow={width}
            aria-valuetext={`${width} 像素`}
            className="sidebar-resize-handle"
            data-resizing={resizing || undefined}
            onPointerDown={(event) => {
                if (event.button !== 0) return;
                event.preventDefault();
                event.currentTarget.focus();
                event.currentTarget.setPointerCapture(event.pointerId);
                drag.current = { x: event.clientX, width, pointerId: event.pointerId };
                setResizing(true);
            }}
            onPointerMove={(event) => {
                if (drag.current && drag.current.pointerId === event.pointerId) update(drag.current.width + event.clientX - drag.current.x);
            }}
            onPointerUp={stop}
            onPointerCancel={stop}
            onLostPointerCapture={stop}
            onDoubleClick={() => update(DEFAULT_SIDEBAR_WIDTH)}
            onKeyDown={(event) => {
                const next = { ArrowLeft: width - 8, ArrowRight: width + 8, Home: MIN_WIDTH, End: MAX_WIDTH }[event.key];
                if (next === undefined) return;
                event.preventDefault();
                update(next);
            }}
        />
    );
}
