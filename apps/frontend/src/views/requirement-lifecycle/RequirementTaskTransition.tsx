import { useEffect, useLayoutEffect, useRef, type ReactNode } from 'react';

/** Animate the existing DOM without remounting editable rows or duplicating actionable tasks. */
export function RequirementTaskTransition({ selectionKey, children }: { selectionKey: string; children: ReactNode }) {
    const ref = useRef<HTMLDivElement>(null);
    const lastSelection = useRef(selectionKey);
    const animationRef = useRef<Animation>();
    const lastHeight = useRef<number>();
    useLayoutEffect(() => {
        const element = ref.current;
        if (!element) return;
        const changed = lastSelection.current !== selectionKey;
        const height = element.scrollHeight;
        const previousHeight = lastHeight.current;
        lastSelection.current = selectionKey;
        lastHeight.current = height;
        if (!changed) return;
        animationRef.current?.cancel();
        if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) return;
        animationRef.current = element.animate?.([
            { height: `${previousHeight ?? height}px`, opacity: 0, transform: 'translateY(5px)' },
            { height: `${height}px`, opacity: 1, transform: 'translateY(0)' },
        ], { duration: 240, easing: 'cubic-bezier(.22,1,.36,1)' });
    });
    useEffect(() => () => animationRef.current?.cancel(), []);
    return <div ref={ref} className="requirement-task-content">{children}</div>;
}
