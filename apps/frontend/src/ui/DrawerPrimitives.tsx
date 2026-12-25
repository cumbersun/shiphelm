import {
    createContext,
    forwardRef,
    useContext,
    useEffect,
    useMemo,
    useRef,
    type CSSProperties,
    type HTMLAttributes,
    type ReactNode,
} from 'react';
import { createPortal } from 'react-dom';

export interface DrawerRootProps {
    opened: boolean;
    onOpenChange?: (opened: boolean) => void;
    direction?: 'left' | 'right' | 'top' | 'bottom';
    withOverlay?: boolean;
    trapped?: boolean;
    removeScrollLock?: boolean;
    disableAnimation?: boolean;
    withinPortal?: boolean;
    children?: ReactNode;
}

interface DrawerContextValue {
    opened: boolean;
    onOpenChange?: (opened: boolean) => void;
    direction: 'left' | 'right' | 'top' | 'bottom';
    trapped: boolean;
    withinPortal: boolean;
}

const DrawerContext = createContext<DrawerContextValue | null>(null);

let activeScrollLocks = 0;
let previousBodyOverflow: string | null = null;

function lockBodyScroll() {
    if (typeof document === 'undefined') return () => {};
    if (activeScrollLocks === 0) {
        previousBodyOverflow = document.body.style.overflow;
        document.body.style.overflow = 'hidden';
    }
    activeScrollLocks += 1;
    let released = false;
    return () => {
        if (released) return;
        released = true;
        activeScrollLocks = Math.max(0, activeScrollLocks - 1);
        if (activeScrollLocks === 0 && previousBodyOverflow !== null) {
            document.body.style.overflow = previousBodyOverflow;
            previousBodyOverflow = null;
        }
    };
}

export function DrawerRoot({
    opened,
    onOpenChange,
    direction = 'right',
    trapped = true,
    removeScrollLock = false,
    withinPortal = true,
    children,
}: DrawerRootProps) {
    useEffect(() => {
        if (!opened || removeScrollLock) return;
        return lockBodyScroll();
    }, [opened, removeScrollLock]);

    const value = useMemo<DrawerContextValue>(
        () => ({ opened, onOpenChange, direction, trapped, withinPortal }),
        [opened, onOpenChange, direction, trapped, withinPortal],
    );

    if (!opened) return null;
    return <DrawerContext.Provider value={value}>{children}</DrawerContext.Provider>;
}

export function DrawerPortal({ children }: { children?: ReactNode }) {
    const ctx = useContext(DrawerContext);
    if (!ctx?.opened) return null;
    if (ctx.withinPortal && typeof document !== 'undefined') {
        return createPortal(children, document.body);
    }
    return <>{children}</>;
}

export type DrawerOverlayProps = HTMLAttributes<HTMLDivElement>;

export const DrawerOverlay = forwardRef<HTMLDivElement, DrawerOverlayProps>(
    ({ style, onClick, className, ...rest }, ref) => {
        const ctx = useContext(DrawerContext);
        const mergedStyle: CSSProperties = {
            position: 'fixed',
            inset: 0,
            background: 'var(--color-bg-mask, rgba(16, 24, 40, 0.45))',
            ...style,
        };
        return (
            <div
                ref={ref}
                className={className ? `shiphelm-drawer-overlay ${className}` : 'shiphelm-drawer-overlay'}
                style={mergedStyle}
                onClick={(event) => {
                    onClick?.(event);
                    if (!event.defaultPrevented && event.target === event.currentTarget) {
                        ctx?.onOpenChange?.(false);
                    }
                }}
                {...rest}
            />
        );
    },
);
DrawerOverlay.displayName = 'DrawerOverlay';

export type DrawerContentProps = HTMLAttributes<HTMLDivElement>;

function getDirectionStyle(direction: DrawerContextValue['direction']): CSSProperties {
    switch (direction) {
        case 'left':
            return { position: 'fixed', top: 0, bottom: 0, left: 0 };
        case 'top':
            return { position: 'fixed', top: 0, left: 0, right: 0 };
        case 'bottom':
            return { position: 'fixed', bottom: 0, left: 0, right: 0 };
        case 'right':
        default:
            return { position: 'fixed', top: 0, bottom: 0, right: 0 };
    }
}

export const DrawerContent = forwardRef<HTMLDivElement, DrawerContentProps>(
    ({ style, className, children, ...rest }, ref) => {
        const ctx = useContext(DrawerContext);
        const innerRef = useRef<HTMLDivElement | null>(null);

        const setRefs = (node: HTMLDivElement | null) => {
            innerRef.current = node;
            if (typeof ref === 'function') ref(node);
            else if (ref) ref.current = node;
        };

        useEffect(() => {
            if (!ctx?.opened) return;
            const handleKeyDown = (event: KeyboardEvent) => {
                if (event.key !== 'Escape' || event.defaultPrevented) return;
                ctx.onOpenChange?.(false);
            };
            const handleMouseDown = (event: MouseEvent) => {
                const panel = innerRef.current;
                if (!panel) return;
                const target = event.target as Node | null;
                if (target && panel.contains(target)) return;
                if (target instanceof Element && target.closest('.shiphelm-drawer-overlay')) return;
                // Defer to allow inner handlers (e.g. portaled selects) to settle.
                window.requestAnimationFrame(() => {
                    if (!panel.isConnected) return;
                    if (target && panel.contains(target)) return;
                    ctx.onOpenChange?.(false);
                });
            };
            document.addEventListener('keydown', handleKeyDown);
            document.addEventListener('mousedown', handleMouseDown);
            return () => {
                document.removeEventListener('keydown', handleKeyDown);
                document.removeEventListener('mousedown', handleMouseDown);
            };
        }, [ctx]);

        const direction = ctx?.direction ?? 'right';
        const mergedStyle: CSSProperties = {
            ...getDirectionStyle(direction),
            ...style,
        };

        return (
            <div
                ref={setRefs}
                role="dialog"
                aria-modal="true"
                className={className ? `shiphelm-drawer-content ${className}` : 'shiphelm-drawer-content'}
                style={mergedStyle}
                {...rest}
            >
                {children}
            </div>
        );
    },
);
DrawerContent.displayName = 'DrawerContent';
