import { DrawerContent, DrawerOverlay, DrawerPortal, DrawerRoot } from '@gate/popover';
import { AnimatePresence, animate, motion, useIsPresent, usePresence, useReducedMotion } from 'framer-motion';
import { createContext, useCallback, useContext, useEffect, useLayoutEffect, useRef } from 'react';
import type { ComponentProps, CSSProperties, KeyboardEvent, ReactNode, SyntheticEvent } from 'react';
import { usePreviewModalStore } from '@/components/GlobalPreviewModal/store';
import { WINDOW_TOP_BAR_HEIGHT, isDesktopClient } from '@/components/WindowTopBar';
import { useDrawerResize, type DrawerResizeOptions } from './useDrawerResize';

const MotionDrawerOverlay = motion.create(DrawerOverlay);
const ENTER_TRANSITION = { duration: 0.24, ease: [0.22, 1, 0.36, 1] as const };
const EXIT_TRANSITION = { duration: 0.18, ease: [0.4, 0, 1, 1] as const };
// Matching complex values interpolate smoothly and also clear the inset and shadow.
const HIDDEN_TRANSFORM = 'translateX(calc(100% + 48px))';
const VISIBLE_TRANSFORM = 'translateX(calc(0% + 0px))';

// Gate 0.19.x leaves aria-hidden behind on unmount (also under StrictMode).
// Restore the original attributes only after the last drawer has left; nested
// drawers must not reveal the page while their parent is still present.
const accessibilityLayers = new Set<symbol>();
let previousAriaHidden: Map<Element, string | null> | null = null;

function useDrawerAccessibilityCleanup() {
    useLayoutEffect(() => {
        if (!previousAriaHidden) {
            previousAriaHidden = new Map(Array.from(document.body.children, (el) => [el, el.getAttribute('aria-hidden')]));
        }
        const layer = Symbol();
        accessibilityLayers.add(layer);
        return () => {
            accessibilityLayers.delete(layer);
            queueMicrotask(() => {
                // A StrictMode remount or a quick reopen retains ownership.
                if (accessibilityLayers.size) return;
                previousAriaHidden?.forEach((value, el) => {
                    if (!el.isConnected) return;
                    if (value === null) el.removeAttribute('aria-hidden');
                    else el.setAttribute('aria-hidden', value);
                });
                previousAriaHidden = null;
            });
        };
    }, []);
}

function AnimatedDrawerContent({ style, getReturnFocusTarget, ...props }: ComponentProps<typeof DrawerContent> & {
    getReturnFocusTarget?: RightDrawerProps['getReturnFocusTarget'];
}) {
    const [isPresent, safeToRemove] = usePresence();
    const safeToRemoveRef = useRef(safeToRemove);
    useLayoutEffect(() => { safeToRemoveRef.current = safeToRemove; }, [safeToRemove]);
    const reducedMotion = useReducedMotion();
    const contentRef = useRef<HTMLDivElement>(null);
    useLayoutEffect(() => {
        const panel = contentRef.current;
        if (!panel) return;
        // Gate hides body children, including its own portal. Keep the active
        // surface's ancestor path readable without revealing background siblings.
        const revealPortalPath = () => {
            const panels = Array.from(document.querySelectorAll<HTMLElement>('[data-right-drawer-content]'));
            const topPanel = panels.reduce<HTMLElement | null>((top, current) => (
                !top || Number(current.style.zIndex) >= Number(top.style.zIndex) ? current : top
            ), null);
            if (panel !== topPanel) return;
            for (let element: HTMLElement | null = panel; element && element !== document.body; element = element.parentElement) {
                if (element.getAttribute('aria-hidden') === 'true') element.removeAttribute('aria-hidden');
            }
        };
        const observer = new MutationObserver(revealPortalPath);
        observer.observe(document.body, { subtree: true, childList: true, attributes: true, attributeFilter: ['aria-hidden'] });
        revealPortalPath();
        return () => observer.disconnect();
    }, []);
    useLayoutEffect(() => {
        const trigger = document.activeElement;
        const panel = contentRef.current;
        return () => {
            // Do not steal focus if the user has already moved to another layer.
            const target = getReturnFocusTarget?.() ?? trigger;
            if (target instanceof HTMLElement && target.isConnected
                && (panel?.contains(document.activeElement) || document.activeElement === document.body)) {
                target.focus({ preventScroll: true });
            }
        };
    }, [getReturnFocusTarget]);
    useLayoutEffect(() => {
        const panel = contentRef.current;
        if (!panel) return;
        let cancelled = false;
        // Animate the DOM surface directly: Gate recreates its composed ref on
        // render, which would remount a motion.create(DrawerContent) animation.
        const controls = animate(panel, {
            transform: reducedMotion || isPresent ? VISIBLE_TRANSFORM : HIDDEN_TRANSFORM,
        }, reducedMotion ? { duration: 0 } : isPresent ? ENTER_TRANSITION : EXIT_TRANSITION);
        void controls.then(() => {
            if (!cancelled && !isPresent) safeToRemoveRef.current?.();
        });
        return () => {
            cancelled = true;
            // Stop commits the current transform, so reversing never snaps.
            controls.stop();
        };
    }, [isPresent, reducedMotion]);
    return <DrawerContent ref={contentRef} tabIndex={-1} {...props} style={{ ...style, transform: reducedMotion ? VISIBLE_TRANSFORM : HIDDEN_TRANSFORM }} />;
}

const NestedDrawersContext = createContext<Set<symbol> | null>(null);

/** An editor/popover owns dismissal until the interaction that closes it ends. */
export function useDrawerDismissLayer(active: boolean) {
    const layers = useContext(NestedDrawersContext);
    useLayoutEffect(() => {
        if (!active || !layers) return;
        const id = Symbol();
        layers.add(id);
        return () => { layers.delete(id); };
    }, [active, layers]);
}

export interface RightDrawerRenderProps {
    close: () => void;
}

export interface RightDrawerProps {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    children: ReactNode | ((props: RightDrawerRenderProps) => ReactNode);
    width?: string;
    /** Minimum drawer panel width; when viewport is narrower, the page scrolls horizontally. */
    minWidth?: string;
    dataNodeId?: string;
    className?: string;
    zIndex?: number;
    removeScrollLock?: boolean;
    /** When false, the dimmed overlay behind the drawer is not rendered. */
    withOverlay?: boolean;
    /** Optional visual override for the overlay, for example a transparent click-away layer. */
    overlayStyle?: CSSProperties;
    /** Read-only object previews can share focus and stacking with the Abee companion. */
    allowAgentCompanion?: boolean;
    /** When false, overlay / outside-pointer dismiss from DrawerRoot is ignored. Explicit `close()` still works. */
    closeOnClickOutside?: boolean;
    /** When false, the drawer does not trap focus, so page navigation stays usable. */
    trapped?: boolean;
    /** When false, Escape stays inside this drawer instead of dismissing it or an ancestor drawer. */
    closeOnEscape?: boolean;
    /** Smoothly resize an already open surface, for preview fullscreen toggles. */
    animateResize?: boolean;
    /** Optional manual resizing; ordinary dialogs retain their existing dimensions. */
    resize?: DrawerResizeOptions;
    /** Outside navigation follows the resolved drawer width without rerendering page content. */
    navigation?: (width: string) => ReactNode;
    /** Resolve a stable trigger when the element that opened the drawer has unmounted. */
    getReturnFocusTarget?: () => HTMLElement | null;
}

export function RightDrawer(props: RightDrawerProps) {
    // Retain the whole open tree (including content and dimensions) during exit.
    // Business callbacks/URL updates still happen immediately on logical close.
    return (
        <AnimatePresence>
            {props.open ? <RightDrawerPanel key="drawer" {...props} /> : null}
        </AnimatePresence>
    );
}

function RightDrawerPanel({
    onOpenChange,
    children,
    width = 'min(720px, calc(100vw - 48px))',
    minWidth,
    dataNodeId,
    className,
    zIndex = 100,
    removeScrollLock = false,
    withOverlay = true,
    overlayStyle,
    allowAgentCompanion = false,
    closeOnClickOutside = true,
    trapped = true,
    closeOnEscape = true,
    animateResize = false,
    resize,
    navigation,
    getReturnFocusTarget,
}: RightDrawerProps) {
    useDrawerAccessibilityCleanup();
    const isPresent = useIsPresent();
    const drawerResize = useDrawerResize(width, resize, isPresent);
    const reducedMotion = useReducedMotion();
    const blockExitInteraction = useCallback((event: SyntheticEvent) => {
        if (isPresent) return false;
        event.preventDefault();
        event.stopPropagation();
        return true;
    }, [isPresent]);
    const parentDrawers = useContext(NestedDrawersContext);
    const nestedDrawers = useRef(new Set<symbol>());
    const internalClickRef = useRef(false);
    const layerInteractionRef = useRef(false);
    const keyboardInteractionRef = useRef<globalThis.KeyboardEvent | null>(null);
    const internalClickResetFrameRef = useRef<number | null>(null);
    const topOffset = isDesktopClient() ? WINDOW_TOP_BAR_HEIGHT : 0;
    const panelHeight = `calc(100dvh - ${topOffset}px)`;

    const handleContentClickCapture = useCallback((event: SyntheticEvent) => {
        if (blockExitInteraction(event)) return;
        internalClickRef.current = true;
        if (internalClickResetFrameRef.current !== null) {
            window.cancelAnimationFrame?.(internalClickResetFrameRef.current);
        }
        const resetInternalClick = () => {
            internalClickRef.current = false;
            internalClickResetFrameRef.current = null;
        };
        internalClickResetFrameRef.current = window.requestAnimationFrame
            ? window.requestAnimationFrame(resetInternalClick)
            : window.setTimeout(resetInternalClick, 16);
    }, [blockExitInteraction]);

    useEffect(() => {
        if (!parentDrawers) return;
        const id = Symbol();
        parentDrawers.add(id);
        return () => { parentDrawers.delete(id); };
    }, [parentDrawers]);

    useEffect(() => {
        // Snapshot higher layers before their close handlers unmount them.
        // Gate also defers outside-click checks until the next frame.
        let pointerLayer = false;
        const hasOpenPopover = () => Array.from(document.querySelectorAll<HTMLElement>(
            '.mantine-Popover-dropdown, [data-radix-popper-content-wrapper], .activity-slash-menu, .activity-mention-suggestion',
        )).some(element => {
            const style = getComputedStyle(element);
            return element.getClientRects().length > 0 && style.display !== 'none' && style.visibility !== 'hidden';
        });
        const hasHigherLayer = () => nestedDrawers.current.size > 0
                || usePreviewModalStore.getState().open
                // Capture before Select/Popover handlers close their surface.
                // The same Escape or outside click must not also close the drawer.
                || hasOpenPopover()
                // Comment images use react-photo-view, independently of the global preview.
                || document.querySelector('.PhotoView-Portal:not(.PhotoView-Slider__willClose)') !== null;
        // Abee is a sibling of the drawer, not a child portal. Snapshot its
        // entry before opening it removes that entry from the DOM.
        const isCompanionInteraction = (event: Event) => event.composedPath().some(target => target instanceof Element
            && target.matches('.agent-floating-button, [data-agent-cursor-scope], .agent-companion-portal'));
        const handlePointerStart = (event: Event) => { pointerLayer = hasHigherLayer() || isCompanionInteraction(event); };
        const handleLayerInteraction = (event: Event) => {
            keyboardInteractionRef.current = event.type === 'keydown' ? event as globalThis.KeyboardEvent : null;
            layerInteractionRef.current = hasHigherLayer() || isCompanionInteraction(event) || (event.type === 'click' && pointerLayer);
            pointerLayer = false;
        };
        // Comboboxes dismiss on mousedown, before Gate receives click.
        document.addEventListener('mousedown', handlePointerStart, true);
        document.addEventListener('touchstart', handlePointerStart, true);
        document.addEventListener('click', handleLayerInteraction, true);
        document.addEventListener('keydown', handleLayerInteraction, true);
        return () => {
            document.removeEventListener('mousedown', handlePointerStart, true);
            document.removeEventListener('touchstart', handlePointerStart, true);
            document.removeEventListener('click', handleLayerInteraction, true);
            document.removeEventListener('keydown', handleLayerInteraction, true);
            layerInteractionRef.current = false;
        };
    }, []);

    const handleContentPointerDownCapture = handleContentClickCapture;

    const handleContentKeyDownCapture = useCallback((event: KeyboardEvent) => {
        if (blockExitInteraction(event)) return;
        // React events from child portals bubble through the drawer even though
        // their DOM is outside it (dialogs, dropdowns and their Escape handlers).
        if (!event.currentTarget.contains(event.target as Node)) layerInteractionRef.current = true;
    }, [blockExitInteraction]);

    const handleContentKeyDown = useCallback((event: KeyboardEvent) => {
        if (event.key !== 'Escape' || event.defaultPrevented || layerInteractionRef.current) return;
        // Own keyboard dismissal separately from Gate's shared outside/Escape callback.
        event.stopPropagation();
        if (isPresent && closeOnEscape) {
            event.preventDefault();
            onOpenChange(false);
        }
    }, [closeOnEscape, isPresent, onOpenChange]);

    const handleRootOpenChange = useCallback((nextOpen: boolean) => {
        if (!isPresent) return;
        // @gate/popover checks outside clicks in requestAnimationFrame. When an
        // inner remove button deletes itself during the click (for example a
        // MultiSelect pill), its target is detached before that check and is
        // otherwise mistaken for an outside click.
        if (!nextOpen && (internalClickRef.current || layerInteractionRef.current)) return;
        // Gate's document Escape handler ignores preventDefault. Editors and
        // child menus may consume Escape without stopping native propagation.
        if (!nextOpen && keyboardInteractionRef.current?.defaultPrevented) return;
        if (!nextOpen && !closeOnClickOutside) return;
        onOpenChange(nextOpen);
    }, [closeOnClickOutside, isPresent, onOpenChange]);

    const close = useCallback(() => {
        if (!isPresent) return;
        internalClickRef.current = false;
        onOpenChange(false);
    }, [isPresent, onOpenChange]);

    useEffect(() => {
        // The focus trap lands on the first button, sometimes after this effect.
        // In detail drawers that button is a header icon, and Gate Tooltip opens
        // on focus, so the tip appears without a hover. Keep the surface focused.
        const moveFocusOffHeaderIcon = () => {
            const active = document.activeElement;
            if (!(active instanceof HTMLElement)) return;
            if (!active.matches('button') || !active.closest('.detail-header-actions')) return;
            const panel = active.closest<HTMLElement>('[data-right-drawer-content]');
            if (!panel || panel === active) return;
            panel.focus({ preventScroll: true });
        };
        moveFocusOffHeaderIcon();
        const frame = window.requestAnimationFrame(moveFocusOffHeaderIcon);
        const timer = window.setTimeout(moveFocusOffHeaderIcon, 0);
        return () => {
            window.cancelAnimationFrame(frame);
            window.clearTimeout(timer);
        };
    }, []);

    const contentStyle = {
        '--right-drawer-top-offset': `${topOffset}px`,
        '--detail-drawer-header-height': '48px',
        '--gui-drawer-horizontal-width': drawerResize.width,
        '--gui-drawer-radius': '16px',
        '--gui-drawer-zIndex': zIndex + 1,
        width: drawerResize.width,
        // The resize hook owns the minimum and must yield to sidebar clearance.
        minWidth: resize && !resize.disabled ? 0 : minWidth ?? 0,
        maxWidth: drawerResize.width,
        top: topOffset + 10,
        right: 10,
        height: `calc(100dvh - ${topOffset + 20}px)`,
        maxHeight: `calc(100dvh - ${topOffset + 20}px)`,
        padding: 0,
        border: 0,
        outline: 0,
        borderRadius: 16,
        overflow: 'hidden',
        transition: animateResize && !reducedMotion && !drawerResize.resizing
            ? 'width 180ms cubic-bezier(0.22, 1, 0.36, 1), max-width 180ms cubic-bezier(0.22, 1, 0.36, 1)'
            : 'none',
        background: 'var(--detail-drawer-bg, var(--color-bg-primary))',
        boxShadow: '-16px 0 40px var(--app-shadow-pop), -4px 0 12px var(--app-shadow-soft)',
        zIndex: zIndex + 1,
    } as CSSProperties;

    return (
        <div dir="ltr" style={{ display: 'contents' }}>
            <DrawerRoot
                opened
                onOpenChange={handleRootOpenChange}
                direction="right"
                withOverlay={withOverlay}
                trapped={trapped && !allowAgentCompanion}
                removeScrollLock={removeScrollLock}
                // Gate supplies dismissal, focus trapping and scroll locking.
                // Our Motion wrapper is the only transform animation owner.
                disableAnimation
                withinPortal
            >
                <DrawerPortal>
                    <div dir="ltr" style={{ display: 'contents' }}>
                        {isPresent ? navigation?.(drawerResize.width) : null}
                        {withOverlay ? (
                            <MotionDrawerOverlay
                                data-agent-modal-priority={allowAgentCompanion ? undefined : 'true'}
                                initial={{ opacity: 0 }}
                                animate={{ opacity: overlayStyle?.opacity ?? 1 }}
                                exit={{ opacity: 0, transition: { duration: reducedMotion ? 0 : 0.18 } }}
                                transition={{ duration: reducedMotion ? 0 : 0.24 }}
                                style={{ zIndex, top: topOffset, height: panelHeight, ...overlayStyle, transition: 'none' }}
                            />
                        ) : null}
                        {!isPresent && !withOverlay ? (
                            <div aria-hidden style={{ position: 'fixed', inset: 0, top: topOffset, zIndex }} />
                        ) : null}
                        <AnimatedDrawerContent
                            getReturnFocusTarget={getReturnFocusTarget}
                            className={className}
                            data-drawer-motion={isPresent ? 'present' : 'exiting'}
                            data-right-drawer-content
                            data-drawer-resizable={resize ? '' : undefined}
                            data-node-id={dataNodeId}
                            style={contentStyle}
                            onClickCapture={handleContentClickCapture}
                            onPointerDownCapture={handleContentPointerDownCapture}
                            onKeyDownCapture={handleContentKeyDownCapture}
                            onKeyDown={handleContentKeyDown}
                        >
                            <NestedDrawersContext.Provider value={nestedDrawers.current}>
                                {resize ? <div className="drawer-resize-body">
                                    {typeof children === 'function' ? children({ close }) : children}
                                </div> : typeof children === 'function' ? children({ close }) : children}
                                {drawerResize.handle}
                            </NestedDrawersContext.Provider>
                        </AnimatedDrawerContent>
                    </div>
                </DrawerPortal>
            </DrawerRoot>
        </div>
    );
}
