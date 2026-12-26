import {
    useCallback,
    useEffect,
    useId,
    useRef,
    type CSSProperties,
    type HTMLAttributes,
    type KeyboardEvent as ReactKeyboardEvent,
    type ReactNode,
} from 'react';
import { createPortal } from 'react-dom';
import { X } from 'lucide-react';
import { APP_OVERLAY_Z_INDEX } from '../overlayZIndex';
import {
    cx,
    FOCUS_RING_CLASS,
    mergeStyles,
    toCssSize,
    toRadiusCss,
    type CssLength,
} from './styleProps';

export interface ModalSlotClassNames {
    root?: string;
    overlay?: string;
    inner?: string;
    content?: string;
    header?: string;
    title?: string;
    body?: string;
    close?: string;
    footer?: string;
}

export interface ModalSlotStyles {
    root?: CSSProperties;
    overlay?: CSSProperties;
    inner?: CSSProperties;
    content?: CSSProperties;
    header?: CSSProperties;
    title?: CSSProperties;
    body?: CSSProperties;
    close?: CSSProperties;
    footer?: CSSProperties;
}

export interface ModalProps extends Omit<HTMLAttributes<HTMLDivElement>, 'title'> {
    opened: boolean;
    onClose: () => void;
    title?: ReactNode;
    type?: 'xs' | 'sm' | 'md' | 'lg' | 'xl' | string;
    size?: CssLength;
    fullscreen?: boolean;
    centered?: boolean;
    padding?: CssLength;
    radius?: CssLength;
    withHeader?: boolean;
    withCloseButton?: boolean;
    withOverlay?: boolean;
    closeOnClickOutside?: boolean;
    closeOnEscape?: boolean;
    confirmMode?: boolean;
    trapFocus?: boolean;
    lockScroll?: boolean;
    removeScrollLock?: boolean;
    returnFocus?: boolean;
    onExitTransitionEnd?: () => void;
    zIndex?: number;
    withinPortal?: boolean;
    classNames?: ModalSlotClassNames;
    styles?: ModalSlotStyles;
    children?: ReactNode;
}

export interface ModalHeaderProps extends HTMLAttributes<HTMLDivElement> {
    children?: ReactNode;
}

export interface ModalFooterProps extends HTMLAttributes<HTMLDivElement> {
    children?: ReactNode;
}

const MODAL_WIDTH_BY_TYPE: Record<string, string> = {
    xs: '360px',
    sm: '420px',
    md: '520px',
    lg: '680px',
    xl: '860px',
};

const FOCUSABLE_SELECTOR = [
    'a[href]',
    'button:not([disabled])',
    'textarea:not([disabled])',
    'input:not([disabled])',
    'select:not([disabled])',
    '[tabindex]:not([tabindex="-1"])',
].join(',');

function getFocusableElements(container: HTMLElement): HTMLElement[] {
    return Array.from(container.querySelectorAll<HTMLElement>(FOCUSABLE_SELECTOR)).filter(
        (el) => !el.hasAttribute('disabled') && el.getAttribute('aria-hidden') !== 'true',
    );
}

function ModalHeader({ children, className, ...rest }: ModalHeaderProps) {
    return (
        <div
            {...rest}
            className={cx(
                'flex shrink-0 items-center justify-between gap-3 px-6 pt-5 pb-3 text-[16px] font-semibold text-[var(--color-text-text-primary,var(--app-text,#101828))]',
                className,
            )}
        >
            {children}
        </div>
    );
}

function ModalFooter({ children, className, ...rest }: ModalFooterProps) {
    return (
        <div
            {...rest}
            className={cx(
                'flex shrink-0 items-center justify-end gap-3 px-6 pt-3 pb-5',
                className,
            )}
        >
            {children}
        </div>
    );
}

function ModalRoot({
    opened,
    onClose,
    title,
    type = 'md',
    size,
    fullscreen = false,
    centered = true,
    padding,
    radius = 12,
    withHeader,
    withCloseButton = true,
    withOverlay = true,
    closeOnClickOutside = true,
    closeOnEscape = true,
    confirmMode = false,
    trapFocus = true,
    lockScroll = true,
    removeScrollLock = false,
    returnFocus = true,
    onExitTransitionEnd: _onExitTransitionEnd,
    zIndex = APP_OVERLAY_Z_INDEX.requirementDetailModal,
    withinPortal = true,
    className,
    classNames,
    style,
    styles,
    onKeyDown,
    children,
    ...rest
}: ModalProps) {
    const titleId = useId();
    const contentRef = useRef<HTMLDivElement | null>(null);
    const previousFocusRef = useRef<HTMLElement | null>(null);
    const onCloseRef = useRef(onClose);
    onCloseRef.current = onClose;

    const effectiveLockScroll = lockScroll && !removeScrollLock;

    useEffect(() => {
        if (!opened || typeof document === 'undefined') return undefined;
        previousFocusRef.current = document.activeElement instanceof HTMLElement ? document.activeElement : null;

        const prevOverflow = document.body.style.overflow;
        if (effectiveLockScroll) {
            document.body.style.overflow = 'hidden';
        }

        const focusFrame = window.requestAnimationFrame(() => {
            const container = contentRef.current;
            if (!container) return;
            if (!container.contains(document.activeElement)) {
                const focusables = getFocusableElements(container);
                (focusables[0] ?? container).focus({ preventScroll: true });
            }
        });

        return () => {
            window.cancelAnimationFrame(focusFrame);
            if (effectiveLockScroll) {
                document.body.style.overflow = prevOverflow;
            }
            if (returnFocus && previousFocusRef.current?.isConnected) {
                previousFocusRef.current.focus({ preventScroll: true });
            }
        };
    }, [opened, effectiveLockScroll, returnFocus]);

    useEffect(() => {
        if (!opened || !closeOnEscape || typeof window === 'undefined') return undefined;
        const handleWindowKeyDown = (event: KeyboardEvent) => {
            if (event.key !== 'Escape') return;
            if (event.defaultPrevented) return;
            const container = contentRef.current;
            if (container && document.activeElement && !container.contains(document.activeElement)) {
                // Allow top-most modal to still close when focus is on body.
                if (document.activeElement !== document.body) return;
            }
            event.stopPropagation();
            onCloseRef.current();
        };
        window.addEventListener('keydown', handleWindowKeyDown);
        return () => window.removeEventListener('keydown', handleWindowKeyDown);
    }, [opened, closeOnEscape]);

    const handleContentKeyDown = useCallback(
        (event: ReactKeyboardEvent<HTMLDivElement>) => {
            onKeyDown?.(event);
            if (event.defaultPrevented) return;

            if (event.key === 'Escape' && closeOnEscape) {
                event.stopPropagation();
                onClose();
                return;
            }

            if (event.key === 'Tab' && trapFocus && contentRef.current) {
                const focusables = getFocusableElements(contentRef.current);
                if (focusables.length === 0) {
                    event.preventDefault();
                    contentRef.current.focus();
                    return;
                }
                const first = focusables[0];
                const last = focusables[focusables.length - 1];
                if (event.shiftKey) {
                    if (document.activeElement === first || !contentRef.current.contains(document.activeElement)) {
                        event.preventDefault();
                        last.focus();
                    }
                } else if (document.activeElement === last || !contentRef.current.contains(document.activeElement)) {
                    event.preventDefault();
                    first.focus();
                }
            }
        },
        [closeOnEscape, onClose, onKeyDown, trapFocus],
    );

    if (!opened) return null;

    const showHeader = withHeader ?? (title !== undefined || withCloseButton);
    const resolvedWidth = fullscreen
        ? '100vw'
        : toCssSize(size) ?? MODAL_WIDTH_BY_TYPE[type] ?? toCssSize(type) ?? '520px';

    const contentStyle = mergeStyles(
        {
            width: fullscreen ? '100vw' : '100%',
            maxWidth: fullscreen ? '100vw' : resolvedWidth,
            height: fullscreen ? '100vh' : undefined,
            maxHeight: fullscreen ? '100vh' : 'calc(100vh - 32px)',
            borderRadius: fullscreen ? 0 : toRadiusCss(radius),
        },
        styles?.content,
        style,
    );

    const bodyStyle = mergeStyles(
        padding !== undefined ? { padding: toCssSize(padding) } : undefined,
        styles?.body,
    );

    const modalNode = (
        <div
            {...rest}
            className={cx('fixed inset-0', classNames?.root, className)}
            style={mergeStyles({ zIndex }, styles?.root)}
            data-modal-opened="true"
            data-confirm-mode={confirmMode ? 'true' : undefined}
        >
            {withOverlay ? (
                <div
                    aria-hidden="true"
                    className={cx(
                        'fixed inset-0 bg-[var(--color-bg-mask,rgba(16,24,40,0.45))] transition-opacity',
                        classNames?.overlay,
                    )}
                    style={styles?.overlay}
                    onClick={() => {
                        if (closeOnClickOutside) onClose();
                    }}
                />
            ) : null}

            <div
                className={cx(
                    'fixed inset-0 flex overflow-y-auto',
                    fullscreen ? 'p-0' : 'p-4',
                    centered ? 'items-center justify-center' : 'items-start justify-center pt-12',
                    !withOverlay && 'pointer-events-none',
                    classNames?.inner,
                )}
                style={styles?.inner}
                onClick={(event) => {
                    if (closeOnClickOutside && event.target === event.currentTarget) {
                        onClose();
                    }
                }}
            >
                <div
                    ref={contentRef}
                    role="dialog"
                    aria-modal="true"
                    aria-labelledby={title ? titleId : undefined}
                    tabIndex={-1}
                    onKeyDown={handleContentKeyDown}
                    className={cx(
                        'pointer-events-auto relative flex flex-col overflow-hidden border border-solid border-[var(--color-line-border,var(--app-border,#e4e7ec))] bg-[var(--color-bg-primary,var(--app-surface,#ffffff))] text-[var(--color-text-text-primary,var(--app-text,#101828))] shadow-xl outline-none',
                        classNames?.content,
                    )}
                    style={contentStyle}
                >
                    {showHeader ? (
                        <div
                            className={cx(
                                'flex shrink-0 items-center justify-between gap-3 px-6 pt-5 pb-3',
                                classNames?.header,
                            )}
                            style={styles?.header}
                        >
                            <div
                                id={titleId}
                                className={cx(
                                    'min-w-0 flex-1 truncate text-[16px] font-semibold leading-6 text-[var(--color-text-text-primary,var(--app-text,#101828))]',
                                    classNames?.title,
                                )}
                                style={styles?.title}
                            >
                                {title}
                            </div>
                            {withCloseButton ? (
                                <button
                                    type="button"
                                    aria-label="关闭"
                                    onClick={onClose}
                                    className={cx(
                                        'inline-flex h-7 w-7 shrink-0 cursor-pointer items-center justify-center rounded-[6px] border-0 bg-transparent text-[var(--color-icon-icon-secondary,var(--app-text-muted,#667085))] transition-colors hover:bg-[var(--color-bg-tertiary,var(--app-surface-subtle,#f2f4f7))] hover:text-[var(--color-text-text-primary,var(--app-text,#101828))]',
                                        FOCUS_RING_CLASS,
                                        classNames?.close,
                                    )}
                                    style={styles?.close}
                                >
                                    <X size={16} aria-hidden />
                                </button>
                            ) : null}
                        </div>
                    ) : null}

                    <div
                        className={cx(
                            'min-h-0 flex-1 overflow-y-auto',
                            padding === undefined ? 'px-6 pb-6' : '',
                            classNames?.body,
                        )}
                        style={bodyStyle}
                    >
                        {children}
                    </div>
                </div>
            </div>
        </div>
    );

    if (withinPortal && typeof document !== 'undefined') {
        return createPortal(modalNode, document.body);
    }
    return modalNode;
}

export const Modal = Object.assign(ModalRoot, {
    Header: ModalHeader,
    Footer: ModalFooter,
});

ModalRoot.displayName = 'CompatModal';
ModalHeader.displayName = 'CompatModal.Header';
ModalFooter.displayName = 'CompatModal.Footer';
