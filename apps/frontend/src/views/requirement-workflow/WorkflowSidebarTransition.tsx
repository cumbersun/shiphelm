import { useLayoutEffect, useRef, type ReactNode } from 'react';
import { AnimatePresence, motion, useIsPresent, useReducedMotion } from 'framer-motion';

function View({ children }: { children: ReactNode }) {
    const present = useIsPresent();
    const reduced = useReducedMotion();
    const ref = useRef<HTMLDivElement>(null);
    useLayoutEffect(() => { if (ref.current) ref.current.inert = !present; }, [present]);
    return <motion.div ref={ref} className="wf-sidebar-view" data-exiting={!present || undefined} aria-hidden={!present || undefined}
        initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }} transition={{ duration: reduced ? 0 : 0.15 }}>
        {children}
    </motion.div>;
}

export function WorkflowSidebarTransition({ viewKey, children }: { viewKey: string; children: ReactNode }) {
    return <div className="wf-sidebar-views"><AnimatePresence initial={false}><View key={viewKey}>{children}</View></AnimatePresence></div>;
}
