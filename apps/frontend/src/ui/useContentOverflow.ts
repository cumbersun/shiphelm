import { useLayoutEffect, useState, type RefObject } from 'react';

/** Measure actual clipped text, including text nested inside a Tag. Ignore hidden measuring copies. */
export function useContentOverflow(ref: RefObject<HTMLElement>, content: unknown) {
    const [overflow, setOverflow] = useState(false);
    useLayoutEffect(() => {
        const root = ref.current;
        if (!root) return;
        const elements = [root, ...root.querySelectorAll<HTMLElement>('*')]
            .filter(element => !element.closest('[aria-hidden="true"]'));
        const measure = () => setOverflow(elements.some(element => {
            if (!element.clientHeight) return false;
            const style = getComputedStyle(element);
            return (['hidden', 'clip'].includes(style.overflowX) && element.scrollWidth > element.clientWidth)
                || (['hidden', 'clip'].includes(style.overflowY) && element.scrollHeight > element.clientHeight);
        }));
        measure();
        const observer = new ResizeObserver(measure);
        elements.forEach(element => observer.observe(element));
        return () => observer.disconnect();
    }, [ref, content]);
    return overflow;
}
