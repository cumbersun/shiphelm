import { useLayoutEffect, useRef } from 'react';
import { AutoScrollActivator, type AutoScrollOptions, type GridDragEvent, type GridResizeEvent } from '@dnd-grid/react';

export const boardAutoScroll: AutoScrollOptions = {
    activator: AutoScrollActivator.Pointer,
    canScroll: (element) => element.classList.contains('stat-chart-viewport'),
    threshold: { x: 0, y: 0.12 },
    acceleration: 12,
    interval: 16,
    layoutShiftCompensation: false,
};

// The grid scrolls its ancestor, but its drag sensor samples grid coordinates only on pointer moves.
// Resample the held pointer after each scroll so the same sensor drives the tile and its drop slot.
export function useBoardDragScroll() {
    const session = useRef<{
        pointer: Event;
        node: HTMLElement;
        scrolled: boolean;
        stop: () => void;
    } | null>(null);
    const settleAnimation = useRef<Animation | null>(null);
    const landing = useRef<{ node: HTMLElement; bounds: DOMRect } | null>(null);

    useLayoutEffect(() => () => {
        session.current?.stop();
        settleAnimation.current?.cancel();
    }, []);
    useLayoutEffect(() => {
        const drop = landing.current;
        if (!drop) return;
        landing.current = null;
        const bounds = drop.node.getBoundingClientRect();
        const dx = drop.bounds.left - bounds.left;
        const dy = drop.bounds.top - bounds.top;
        if (Math.hypot(dx, dy) > 1 && !window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
            settleAnimation.current = drop.node.animate([{ translate: `${dx}px ${dy}px` }, { translate: '0 0' }], {
                duration: 140,
                easing: 'ease-out',
            });
        }
    });

    function start({ event, node }: GridDragEvent | GridResizeEvent) {
        session.current?.stop();
        settleAnimation.current?.cancel();
        const viewport = node?.closest('.stat-chart-viewport');
        if (!node || !viewport || !('clientY' in event || 'touches' in event)) return;
        function sync() {
            const active = session.current;
            if (!active) return;
            active.scrolled = true;
            const pointer = active.pointer;
            const doc = active.node.ownerDocument;
            if (pointer instanceof MouseEvent) {
                doc.dispatchEvent(new MouseEvent('mousemove', pointer));
            } else if (typeof TouchEvent !== 'undefined' && pointer instanceof TouchEvent) {
                doc.dispatchEvent(new TouchEvent('touchmove', {
                    touches: Array.from(pointer.touches),
                    changedTouches: Array.from(pointer.changedTouches),
                    targetTouches: Array.from(pointer.targetTouches),
                }));
            }
        }
        session.current = {
            pointer: event,
            node,
            scrolled: false,
            stop: () => viewport.removeEventListener('scroll', sync),
        };
        viewport.addEventListener('scroll', sync, { passive: true });
    }
    function track({ event }: GridDragEvent | GridResizeEvent) {
        if (session.current) session.current.pointer = event;
    }
    function end(animateLanding = true) {
        const active = session.current;
        if (!active) return;
        active.stop();
        if (animateLanding && active.scrolled) landing.current = { node: active.node, bounds: active.node.getBoundingClientRect() };
        session.current = null;
    }
    return { start, track, end };
}
