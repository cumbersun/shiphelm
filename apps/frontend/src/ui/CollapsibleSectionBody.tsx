import { useLayoutEffect, useRef, type ReactNode } from 'react';
import { AnimatePresence, motion, useIsPresent, useReducedMotion } from 'framer-motion';

function AnimatedBody({ children, gapClassName }: { children: ReactNode; gapClassName: string }) {
    const present = useIsPresent();
    const reducedMotion = useReducedMotion();
    const ref = useRef<HTMLDivElement>(null);

    useLayoutEffect(() => {
        const element = ref.current;
        if (!element) return;
        if (!present && element.contains(document.activeElement)) {
            element.closest('.requirement-collapsible-section')
                ?.querySelector<HTMLButtonElement>('button[aria-expanded]')?.focus({ preventScroll: true });
        }
        element.toggleAttribute('inert', !present);
    }, [present]);

    return (
        <motion.div
            ref={ref}
            data-collapse-body
            aria-hidden={!present || undefined}
            initial={{ height: 0, opacity: 0, overflow: 'hidden' }}
            animate={{ height: 'auto', opacity: 1, overflow: 'hidden', transitionEnd: { overflow: 'visible' } }}
            exit={{ height: 0, opacity: 0, overflow: 'hidden', transition: { duration: reducedMotion ? 0 : 0.2 } }}
            transition={{ duration: reducedMotion ? 0 : 0.24, ease: [0.22, 1, 0.36, 1] }}
            style={{ minWidth: 0, pointerEvents: present ? undefined : 'none' }}
        >
            <div className={gapClassName}>{children}</div>
        </motion.div>
    );
}

/** Keep the body mounted through exit so its height and top spacing collapse together. */
export function CollapsibleSectionBody({ collapsed, children, gapClassName = 'pt-4' }: {
    collapsed: boolean;
    children: ReactNode;
    gapClassName?: string;
}) {
    return (
        <AnimatePresence initial={false}>
            {!collapsed && <AnimatedBody key="body" gapClassName={gapClassName}>{children}</AnimatedBody>}
        </AnimatePresence>
    );
}
