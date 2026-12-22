import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import type { PointerEvent as ReactPointerEvent, RefObject } from 'react';
import './drawerResize.css';

export interface DrawerResizeOptions {
    /** Shared by drawers of the same entity type, not by individual records. */
    storageKey: string;
    minWidth: number;
    maxWidth?: number;
    /** Optional containing surface for an embedded panel; viewportInset reserves its main content. */
    containerRef?: RefObject<HTMLElement>;
    targetRef?: RefObject<HTMLElement>;
    label?: string;
    /** Fullscreen keeps its own width and temporarily hides the handle. */
    disabled?: boolean;
    /** Total horizontal space reserved outside the drawer. */
    viewportInset?: number;
    /** Fixed gap between the drawer and the right side of the viewport. */
    rightInset?: number;
    /** Left-anchored panels resize from their right edge. Existing drawers use the left edge. */
    resizeEdge?: 'left' | 'right';
}

const storageKeyFor = (key: string) => `codrive:drawer-width:${key}`;
function readWidth(key: string): number | null {
    if (!key) return null;
    try {
        const value = Number(localStorage.getItem(storageKeyFor(key)));
        return Number.isFinite(value) && value > 0 ? value : null;
    } catch { return null; }
}
function saveWidth(key: string, width: number | null) {
    try {
        if (width === null) localStorage.removeItem(storageKeyFor(key));
        else localStorage.setItem(storageKeyFor(key), String(width));
    } catch { /* A blocked storage area must not prevent resizing. */ }
}

/** Used by Gate and Ant Design shells; only geometry and local preference change. */
export function useDrawerResize(defaultWidth: string, options?: DrawerResizeOptions, active = true) {
    const { storageKey = '', minWidth = 0, disabled = false, viewportInset = 20, rightInset = 10, maxWidth = Infinity, containerRef, targetRef, resizeEdge = 'left', label = '调整抽屉宽度' } = options ?? {};
    const [bounds, setBounds] = useState(() => ({ viewportWidth: window.innerWidth, sidebarRight: 0 }));
    const [preferred, setPreferred] = useState(() => ({ key: storageKey, width: readWidth(storageKey) }));
    const [resizing, setResizing] = useState(false);
    const preferredWidth = preferred.key === storageKey ? preferred.width : readWidth(storageKey);
    const maximum = Math.max(0, Math.min(maxWidth, bounds.viewportWidth - Math.max(viewportInset, bounds.sidebarRight + rightInset)));
    const minimum = Math.min(minWidth, maximum);
    const clamp = (width: number) => Math.round(Math.min(maximum, Math.max(minimum, width)));
    const enabled = Boolean(options) && !disabled;
    const canResize = enabled && active && maximum > minimum;
    const drag = useRef<{
        key: string; startX: number; startWidth: number; previous: number | null; width: number;
        target: HTMLElement; pointerId: number; frame: number | null; restore: () => void;
    } | null>(null);

    const finish = useCallback((commit: boolean, updateState = true) => {
        const current = drag.current;
        if (!current) return;
        drag.current = null;
        if (current.frame !== null) cancelAnimationFrame(current.frame);
        current.restore();
        if (current.target.hasPointerCapture?.(current.pointerId)) current.target.releasePointerCapture(current.pointerId);
        if (updateState) {
            setResizing(false);
            setPreferred({ key: current.key, width: commit && current.width !== current.startWidth ? current.width : current.previous });
        }
        if (commit && current.width !== current.startWidth) saveWidth(current.key, current.width);
    }, []);

    useLayoutEffect(() => {
        if (!options) return;
        const container = containerRef?.current;
        const sidebar = container ? null : document.querySelector<HTMLElement>('[data-app-sidebar]');
        const update = () => {
            // Measure the visible edge, including the sidebar's collapse animation.
            const sidebarRight = sidebar?.getBoundingClientRect().right ?? 0;
            const viewportWidth = container?.getBoundingClientRect().width ?? window.innerWidth;
            setBounds((current) => current.viewportWidth === viewportWidth && current.sidebarRight === sidebarRight
                ? current : { viewportWidth, sidebarRight });
        };
        update();
        const observer = new ResizeObserver(update);
        if (sidebar) observer.observe(sidebar);
        if (container) observer.observe(container);
        window.addEventListener('resize', update);
        return () => { observer.disconnect(); window.removeEventListener('resize', update); };
    }, [Boolean(options), active, containerRef]);
    useEffect(() => { if (!canResize) finish(false); }, [canResize, finish]);
    useEffect(() => () => finish(false, false), [storageKey, finish]);
    useEffect(() => {
        const cancelOnEscape = (event: KeyboardEvent) => {
            if (event.key !== 'Escape' || !drag.current) return;
            event.preventDefault(); event.stopPropagation(); finish(false);
        };
        document.addEventListener('keydown', cancelOnEscape, true);
        return () => document.removeEventListener('keydown', cancelOnEscape, true);
    }, [finish]);

    const width = !enabled ? defaultWidth : preferredWidth === null
        ? `clamp(${minimum}px, ${defaultWidth}, ${maximum}px)`
        : `${clamp(preferredWidth)}px`;
    const currentWidth = (target: HTMLElement) => (targetRef?.current ?? target.closest<HTMLElement>('[data-right-drawer-content], .ant-drawer-content-wrapper'))
        ?.getBoundingClientRect().width || preferredWidth || minimum;
    const reset = () => {
        finish(false);
        setPreferred({ key: storageKey, width: null });
        saveWidth(storageKey, null);
    };
    const move = (event: ReactPointerEvent<HTMLElement>) => {
        const current = drag.current;
        if (!current || current.pointerId !== event.pointerId) return;
        current.width = clamp(current.startWidth + (current.startX - event.clientX) * (resizeEdge === 'right' ? -1 : 1));
        if (current.frame === null) current.frame = requestAnimationFrame(() => {
            current.frame = null;
            setPreferred({ key: current.key, width: current.width });
        });
    };

    const handle = canResize ? <div
        className="drawer-resize-handle"
        data-resizing={resizing || undefined}
        role="separator"
        aria-label={label}
        aria-orientation="vertical"
        aria-valuemin={minimum}
        aria-valuemax={maximum}
        aria-valuenow={clamp(preferredWidth ?? (Number.parseFloat(defaultWidth) || minimum))}
        tabIndex={0}
        title="拖动调整宽度，双击恢复默认"
        onPointerDown={(event) => {
            if (event.button !== 0 || drag.current) return;
            event.preventDefault();
            event.stopPropagation();
            const target = event.currentTarget;
            const startWidth = currentWidth(target);
            const { cursor, userSelect } = document.body.style;
            document.body.style.cursor = 'ew-resize';
            document.body.style.userSelect = 'none';
            drag.current = {
                key: storageKey, startX: event.clientX, startWidth, previous: preferredWidth,
                width: startWidth, target, pointerId: event.pointerId, frame: null,
                restore: () => { document.body.style.cursor = cursor; document.body.style.userSelect = userSelect; },
            };
            target.setPointerCapture?.(event.pointerId);
            setResizing(true);
        }}
        onPointerMove={move}
        onPointerUp={(event) => {
            if (drag.current?.pointerId !== event.pointerId) return;
            move(event);
            finish(true);
        }}
        onPointerCancel={() => finish(false)}
        onLostPointerCapture={() => finish(false)}
        onDoubleClick={reset}
        onKeyDown={(event) => {
            if (event.key === 'Escape' && drag.current) {
                event.preventDefault(); event.stopPropagation(); finish(false); return;
            }
            if (!['ArrowLeft', 'ArrowRight', 'Home', 'End', 'Enter'].includes(event.key)) return;
            event.preventDefault(); event.stopPropagation();
            if (event.key === 'Enter') { reset(); return; }
            const next = clamp(event.key === 'Home' ? minimum : event.key === 'End' ? maximum
                : currentWidth(event.currentTarget) + (event.key === 'ArrowLeft' ? 1 : -1) * (resizeEdge === 'right' ? -1 : 1) * (event.shiftKey ? 64 : 24));
            setPreferred({ key: storageKey, width: next });
            saveWidth(storageKey, next);
        }}
    /> : null;

    return { width, resizing, handle };
}

/** Keep the navigation visible when the drawer approaches its maximum width. */
export const drawerNavigationRight = (width: string) => `min(calc(${width} + 26px), calc(100vw - 44px))`;
