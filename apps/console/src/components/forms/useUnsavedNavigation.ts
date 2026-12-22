import { useContext, useEffect, useRef, useState } from 'react';
import { UNSAFE_NavigationContext, useLocation } from 'react-router-dom';

/** Console-owned headless navigation guard, adapted from Codrive useUnsavedChangesGuard.
 * No main-site UI, state or runtime dependency; retains push/replace and Back/Forward recovery. */
export function useUnsavedNavigation(dirty: boolean, busy: boolean) {
    const { navigator, basename } = useContext(UNSAFE_NavigationContext);
    const location = useLocation();
    const latest = useRef({ dirty, busy, pathname: location.pathname });
    latest.current = { dirty, busy, pathname: location.pathname };
    const pending = useRef<() => void>();
    const bypass = useRef(false);
    const [open, setOpen] = useState(false);
    useEffect(() => {
        const relativePath = (path: string) => basename !== '/' && path.startsWith(basename + '/') ? path.slice(basename.length) : path;
        const push = navigator.push;
        const replace = navigator.replace;
        const shouldBlock = (to: Parameters<typeof push>[0]) => {
            const pathname = typeof to === 'string' ? relativePath(new URL(to, window.location.href).pathname) : to.pathname ? relativePath(to.pathname) : undefined;
            return !bypass.current && (latest.current.dirty || latest.current.busy) && Boolean(pathname && pathname !== latest.current.pathname);
        };
        const block = (proceed: () => void) => { pending.current = latest.current.busy ? undefined : proceed; setOpen(!latest.current.busy); };
        const guardedPush: typeof push = (...args) => {
            if (shouldBlock(args[0])) block(() => push.apply(navigator, args));
            else push.apply(navigator, args);
        };
        const guardedReplace: typeof replace = (...args) => {
            if (shouldBlock(args[0])) block(() => replace.apply(navigator, args));
            else replace.apply(navigator, args);
        };
        navigator.push = guardedPush;
        navigator.replace = guardedReplace;
        // Browser back/forward moves the URL before popstate. Restore the current entry
        // before asking, and only replay that movement after explicit confirmation.
        let currentIndex = window.history.state?.idx as number | undefined;
        let restoring = false;
        let replaying = false;
        let replayAfterRestore: (() => void) | undefined;
        const onPop = (event: PopStateEvent) => {
            const nextIndex = event.state?.idx as number | undefined;
            if (restoring) { restoring = false; event.stopImmediatePropagation(); replayAfterRestore?.(); replayAfterRestore = undefined; return; }
            if (replaying) { replaying = false; currentIndex = nextIndex; return; }
            if ((latest.current.dirty || latest.current.busy) && relativePath(window.location.pathname) !== latest.current.pathname && currentIndex != null && nextIndex != null) {
                const delta = nextIndex - currentIndex;
                if (delta) {
                    event.stopImmediatePropagation();
                    restoring = true;
                    window.history.go(-delta);
                    block(() => {
                        const replay = () => { replaying = true; window.history.go(delta); };
                        if (restoring) replayAfterRestore = replay; else replay();
                    });
                    return;
                }
            }
            currentIndex = nextIndex;
        };
        const beforeUnload = (event: BeforeUnloadEvent) => {
            if (!latest.current.dirty) return;
            event.preventDefault(); event.returnValue = '';
        };
        window.addEventListener('popstate', onPop, true);
        window.addEventListener('beforeunload', beforeUnload);
        return () => {
            if (navigator.push === guardedPush) navigator.push = push;
            if (navigator.replace === guardedReplace) navigator.replace = replace;
            window.removeEventListener('popstate', onPop, true);
            window.removeEventListener('beforeunload', beforeUnload);
        };
    }, [navigator, basename, location.key]);
    return {
        open,
        allowNextNavigation: () => { bypass.current = true; queueMicrotask(() => { bypass.current = false; }); },
        cancel: () => { pending.current = undefined; setOpen(false); },
        discard: () => { const proceed = pending.current; pending.current = undefined; setOpen(false); proceed?.(); },
    };
}
