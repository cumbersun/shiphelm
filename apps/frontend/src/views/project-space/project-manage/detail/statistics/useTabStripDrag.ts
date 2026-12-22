import { useLayoutEffect, useRef, useState, type PointerEvent as ReactPointerEvent } from 'react';

type Preview = { id: string; index: number };
type Drag = { cancel: () => void };

// The hot zone belongs to the visible strip, including when it is narrower than a single long tab.
export function tabScrollSpeed(x: number, width: number) {
    const zone = Math.min(52, width / 4);
    if (!zone) return 0;
    const distance = x < zone ? x : width - x;
    const strength = Math.max(0, Math.min(1, 1 - distance / zone));
    return (x < zone ? -1 : 1) * 850 * strength ** 2;
}

// Each threshold is halfway between two possible centers of the *dragged* tab.
// Using the other tabs' original centers makes a wide tab lag behind the pointer.
export function tabDropThresholds(firstLeft: number, draggedWidth: number, otherWidths: number[], gap: number) {
    let center = firstLeft + draggedWidth / 2;
    return otherWidths.map((width) => {
        const advance = width + gap;
        const threshold = center + advance / 2;
        center += advance;
        return threshold;
    });
}

export function useTabStripDrag(order: string[], enabled: boolean, onReorder: (order: string[]) => void) {
    const viewport = useRef<HTMLDivElement>(null);
    const strip = useRef<HTMLDivElement>(null);
    const active = useRef<Drag | null>(null);
    const suppressClick = useRef(false);
    const [preview, setPreview] = useState<Preview | null>(null);
    const positions = useRef<Map<HTMLElement, number> | null>(null);
    const animations = useRef(new WeakMap<HTMLElement, Animation>());

    // Animate only displaced neighbors. The slot itself is always at its final layout coordinates.
    useLayoutEffect(() => {
        const previous = positions.current;
        positions.current = null;
        if (!previous || !viewport.current) return;
        for (const [tab, x] of previous) {
            animations.current.get(tab)?.cancel();
            const delta = x - (tab.getBoundingClientRect().left + viewport.current.scrollLeft);
            if (Math.abs(delta) > 1) {
                animations.current.set(tab, tab.animate([{ translate: delta + 'px' }, { translate: '0px' }],
                    { duration: 130, easing: 'ease-out' }));
            }
        }
    }, [preview]);

    const orderKey = order.join('|');
    useLayoutEffect(() => () => active.current?.cancel(), [orderKey, enabled]);

    function start(event: ReactPointerEvent<HTMLElement>, id: string) {
        if (!enabled || !event.isPrimary || event.button !== 0 || active.current || !viewport.current || !strip.current) return;
        const scroller = viewport.current;
        const host = strip.current;
        suppressClick.current = false;
        const source = event.currentTarget;
        const pointer = event.pointerId;
        const tabs = Array.from(scroller.querySelectorAll<HTMLElement>('[data-sort-id]'));
        tabs.forEach((tab) => animations.current.get(tab)?.cancel());
        const bounds = source.getBoundingClientRect();
        const grab = event.clientX - bounds.left;
        const originX = event.clientX;
        const originY = event.clientY;
        const neighbors = tabs.filter((tab) => tab !== source);
        const first = tabs[0].getBoundingClientRect();
        const gap = tabs[1].getBoundingClientRect().left - first.right;
        const thresholds = tabDropThresholds(
            first.left - scroller.getBoundingClientRect().left + scroller.scrollLeft,
            bounds.width, neighbors.map((tab) => tab.getBoundingClientRect().width), gap,
        );
        const reducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
        let x = originX;
        let y = originY;
        let index = order.indexOf(id);
        let dragging = false;
        let frame = 0;
        let lastTime = 0;
        let remainder = 0;

        function paint(time: number) {
            frame = 0;
            const rect = scroller.getBoundingClientRect();
            const localX = x - rect.left;
            const inRow = y >= rect.top - 8 && y <= rect.bottom + 8;
            const speed = inRow ? tabScrollSpeed(localX, rect.width) : 0;
            const pixels = speed * Math.min(32, time - (lastTime || time)) / 1000 + remainder;
            const step = Math.trunc(pixels);
            remainder = pixels - step;
            lastTime = time;
            scroller.scrollLeft += step;
            host.style.setProperty('--stat-drag-x', Math.max(0, Math.min(localX - grab, rect.width - bounds.width)) + 'px');

            if (inRow) {
                const center = Math.max(0, Math.min(rect.width, localX)) + scroller.scrollLeft - grab + bounds.width / 2;
                const next = thresholds.filter((threshold) => threshold < center).length;
                if (next !== index) {
                    if (!reducedMotion) {
                        positions.current = new Map(neighbors.map((tab) => [
                            tab, tab.getBoundingClientRect().left + scroller.scrollLeft,
                        ]));
                    }
                    index = next;
                }
                setPreview((current) => current?.id === id && current.index === index ? current : { id, index });
            }
            const canScroll = speed < 0
                ? scroller.scrollLeft > 0
                : scroller.scrollLeft + scroller.clientWidth < scroller.scrollWidth - 1;
            if (speed && canScroll) frame = requestAnimationFrame(paint);
        }

        function move(e: PointerEvent) {
            if (e.pointerId !== pointer) return;
            x = e.clientX;
            y = e.clientY;
            if (!dragging) {
                if (Math.abs(x - originX) < 5) return;
                if (Math.abs(y - originY) > Math.abs(x - originX)) return cancel();
                dragging = true;
                suppressClick.current = true;
                host.setPointerCapture(pointer);
                host.style.setProperty('--stat-drag-width', bounds.width + 'px');
                host.style.setProperty('--stat-drag-height', bounds.height + 'px');
                host.style.setProperty('--stat-drag-font', getComputedStyle(source).font);
                host.style.setProperty('--stat-drag-top', bounds.top - host.getBoundingClientRect().top + 'px');
            }
            e.preventDefault();
            if (!frame) frame = requestAnimationFrame(paint);
        }

        function cancel() {
            active.current = null;
            cancelAnimationFrame(frame);
            window.removeEventListener('pointermove', move);
            window.removeEventListener('pointerup', drop);
            window.removeEventListener('pointercancel', interrupted);
            window.removeEventListener('blur', cancel);
            window.removeEventListener('resize', cancel);
            window.removeEventListener('keydown', escape, true);
            host.removeEventListener('lostpointercapture', lostCapture);
            if (host.hasPointerCapture(pointer)) host.releasePointerCapture(pointer);
            setPreview(null);
        }
        function interrupted(e: PointerEvent) {
            if (e.pointerId === pointer) cancel();
        }
        function lostCapture(e: PointerEvent) {
            if (e.target === host) interrupted(e);
        }
        function escape(e: KeyboardEvent) {
            if (dragging && e.key === 'Escape') {
                e.preventDefault();
                e.stopImmediatePropagation();
                cancel();
            }
        }
        function drop(e: PointerEvent) {
            if (e.pointerId !== pointer) return;
            const rect = scroller.getBoundingClientRect();
            // A frame can be queued when pointerup arrives. Save the slot React has actually painted.
            const shownIndex = Array.from(scroller.querySelectorAll('[data-sort-id]')).indexOf(source);
            cancel();
            if (!dragging || e.clientY < rect.top - 8 || e.clientY > rect.bottom + 8 ||
                e.clientX < rect.left - 8 || e.clientX > rect.right + 8 || shownIndex < 0 || order[shownIndex] === id) return;
            const next = order.filter((key) => key !== id);
            next.splice(shownIndex, 0, id);
            onReorder(next);
        }
        active.current = { cancel };
        window.addEventListener('pointermove', move, { passive: false });
        window.addEventListener('pointerup', drop);
        window.addEventListener('pointercancel', interrupted);
        window.addEventListener('blur', cancel);
        window.addEventListener('resize', cancel);
        window.addEventListener('keydown', escape, true);
        host.addEventListener('lostpointercapture', lostCapture);
    }

    return { strip, viewport, start, preview, suppressClick };
}
