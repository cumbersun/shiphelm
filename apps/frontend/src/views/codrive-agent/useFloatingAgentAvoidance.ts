import { useLayoutEffect, useRef, useState } from 'react';
import { avoidPropertyPanels, type FloatingAgentObstacle } from './floatingAgentAvoidance';
import { getDefaultFloatingAgentPosition, type FloatingAgentPosition } from './floatingAgentPosition';

const PROPERTY_PANELS = '[data-property-sidebar], aside.requirement-detail-properties, aside.project-detail-properties, .requirement-create-sidebar';

export function useFloatingAgentAvoidance(preferred: FloatingAgentPosition | null, open: boolean, dragging: boolean) {
    const [layout, setLayout] = useState<{ position: FloatingAgentPosition; behindPanel: boolean } | null>(null);
    // A manual drop wins until the visible property-panel layout actually changes.
    // Observer notifications alone (including the button's own animation) must not revoke it.
    const manualLayout = useRef<{ elements: Element[]; geometry: string } | null>(null);
    useLayoutEffect(() => {
        if (open) return;
        let frame = 0;
        const observed = new Set<Element>();
        const measure = () => {
            frame = 0;
            const panels = Array.from(document.querySelectorAll(PROPERTY_PANELS));
            const current = new Set(panels);
            for (const element of observed) if (!current.has(element)) { resize.unobserve(element); observed.delete(element); }
            const rects: FloatingAgentObstacle[] = [];
            const elements: Element[] = [];
            for (const element of panels) {
                if (!observed.has(element)) { resize.observe(element); observed.add(element); }
                const style = getComputedStyle(element);
                if (style.visibility === 'hidden' || style.display === 'none' || element.getAttribute('data-open') === 'false') continue;
                const rect = element.getBoundingClientRect();
                if (rect.width <= 0 || rect.height <= 0 || rect.right <= 0 || rect.left >= window.innerWidth || rect.bottom <= 0 || rect.top >= window.innerHeight) continue;
                elements.push(element);
                rects.push(rect);
            }
            const viewport = { width: window.innerWidth, height: window.innerHeight };
            const geometry = JSON.stringify([viewport.width, viewport.height, rects.map(({ left, right, top, bottom }) => [left, right, top, bottom])]);
            if (dragging) {
                manualLayout.current = { elements, geometry };
                return;
            }
            const manual = manualLayout.current;
            const keepManualPosition = manual !== null && manual.geometry === geometry &&
                manual.elements.length === elements.length && manual.elements.every((element, index) => element === elements[index]);
            if (!keepManualPosition) manualLayout.current = null;
            const next = avoidPropertyPanels(preferred ?? getDefaultFloatingAgentPosition(viewport), viewport, keepManualPosition ? [] : rects);
            setLayout(previous => previous?.position.x === next.position.x && previous.position.y === next.position.y && previous.behindPanel === next.behindPanel ? previous : next);
        };
        const schedule = () => { if (!frame) frame = requestAnimationFrame(measure); };
        const resize = new ResizeObserver(schedule);
        const mutations = new MutationObserver(schedule);
        mutations.observe(document.body, { childList: true, subtree: true, attributes: true, attributeFilter: ['data-open'] });
        window.addEventListener('resize', schedule);
        document.addEventListener('scroll', schedule, true);
        document.addEventListener('transitionend', schedule, true);
        measure();
        return () => {
            cancelAnimationFrame(frame);
            resize.disconnect(); mutations.disconnect();
            window.removeEventListener('resize', schedule);
            document.removeEventListener('scroll', schedule, true);
            document.removeEventListener('transitionend', schedule, true);
        };
    }, [preferred, open, dragging]);
    return dragging ? null : layout;
}
