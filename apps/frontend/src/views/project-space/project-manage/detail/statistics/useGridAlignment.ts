import { useLayoutEffect, useRef, type RefObject } from 'react';
import type { GridDragEvent, GridResizeEvent } from '@dnd-grid/react';

import { gridSizing } from './boardLayout';

type Gesture = GridDragEvent | GridResizeEvent;
const capture = 8;
const release = 14;

function matchAxis(
    event: Gesture,
    horizontal: boolean,
    pitch: number,
    rawStart: number,
    rawSize: number,
    held?: number,
) {
    const item = event.placeholder ?? event.item;
    if (!item) return;
    const [pos, span, cross, breadth] = horizontal ? (['x', 'w', 'y', 'h'] as const) : (['y', 'h', 'x', 'w'] as const);
    const handle = 'handle' in event ? event.handle : undefined;
    const start = item[pos];
    const end = start + item[span];
    const origin = Math.round(start * pitch);
    const size = Math.round(item[span] * pitch - gridSizing.gap);
    const neighbours = event.layout.filter(
        (peer) =>
            peer.id !== item.id &&
            peer[cross] <= item[cross] + item[breadth] &&
            peer[cross] + peer[breadth] >= item[cross],
    );
    for (const leading of [true, false]) {
        const side = horizontal ? (leading ? 'w' : 'e') : leading ? 'n' : 's';
        if (handle && !handle.includes(side)) continue;
        const edge = leading ? start : end;
        if (!neighbours.some((peer) => edge === peer[pos] || edge === peer[pos] + peer[span])) continue;
        const line = leading ? origin : origin + size;
        const distance = Math.abs(line - (leading ? rawStart : rawStart + rawSize));
        if (distance <= (line === held ? release : capture)) return { line, shift: origin - rawStart, size };
    }
}

// dnd-grid moves the live tile in pixels and commits its compacted grid slot on release.
// Project a captured edge onto that same slot, without feeding corrected pixels back into pointer tracking.
export function useGridAlignment(container: RefObject<HTMLDivElement>, width: number) {
    const session = useRef<{
        event: Gesture;
        node: HTMLElement;
        observer: MutationObserver;
        update: () => void;
    } | null>(null);
    function clear() {
        const previous = session.current;
        previous?.observer.disconnect();
        // Keep the pointer-up paint free of the library's default transform transition.
        if (previous)
            requestAnimationFrame(() =>
                requestAnimationFrame(() => {
                    if (session.current?.node !== previous.node) previous.node.removeAttribute('data-aligning');
                }),
            );
        session.current = null;
        const root = container.current;
        if (!root) return;
        for (const axis of ['x', 'y']) {
            root.removeAttribute('data-guide-' + axis);
            for (const key of ['line', 'shift', 'size']) root.style.removeProperty('--stat-' + axis + '-' + key);
        }
    }
    useLayoutEffect(() => clear, [width]);
    function track(event: Gesture) {
        const root = container.current;
        const node = event.node?.closest<HTMLElement>('[data-dnd-grid-item-id]');
        if (!root || !node) return;
        if (session.current) {
            session.current.event = event;
            session.current.update();
            return;
        }
        const held: { x?: number; y?: number } = {};
        function update() {
            const current = session.current?.event;
            if (!current || !root || !node) return;
            const matrix = new DOMMatrixReadOnly(node.style.transform);
            for (const axis of ['x', 'y'] as const) {
                const horizontal = axis === 'x';
                const match = matchAxis(
                    current,
                    horizontal,
                    horizontal ? (width + gridSizing.gap) / gridSizing.cols : gridSizing.rowHeight + gridSizing.gap,
                    horizontal ? matrix.m41 : matrix.m42,
                    parseFloat(horizontal ? node.style.width : node.style.height),
                    held[axis],
                );
                held[axis] = match?.line;
                root.toggleAttribute('data-guide-' + axis, !!match);
                if (match) {
                    root.style.setProperty('--stat-' + axis + '-line', match.line + 'px');
                    root.style.setProperty('--stat-' + axis + '-shift', match.shift + 'px');
                    root.style.setProperty('--stat-' + axis + '-size', match.size + 'px');
                } else {
                    root.style.removeProperty('--stat-' + axis + '-shift');
                }
            }
        }
        const observer = new MutationObserver(update);
        observer.observe(node, { attributes: true, attributeFilter: ['style'] });
        node.setAttribute('data-aligning', '');
        session.current = { event, node, observer, update };
        update();
    }
    return { track, clear };
}
