import {
    useEffect,
    useId,
    useRef,
    type CSSProperties,
    type HTMLAttributes,
    type ReactNode,
} from 'react';
import { createPortal } from 'react-dom';
import { X } from 'lucide-react';
import { APP_OVERLAY_Z_INDEX } from '../overlayZIndex';
import { cx, FOCUS_RING_CLASS, mergeStyles, toCssSize, type CssLength } from './styleProps';

export type PopupPosition = 'bottom' | 'top' | 'left' | 'right' | 'center';

export interface PopupSlotClassNames {
    root?: string;
    overlay?: string;
    content?: string;
    header?: string;
    title?: string;
    body?: string;
    close?: string;
}

export interface PopupSlotStyles {
    root?: CSSProperties;
    overlay?: CSSProperties;
    content?: CSSProperties;
    header?: CSSProperties;
    title?: CSSProperties;
    body?: CSSProperties;
    close?: CSSProperties;
}

export interface PopupProps extends Omit<HTMLAttributes<HTMLDivElement>, 'title'> {
    opened: boolean;
    onClose: () => void;
    title?: ReactNode;
    position?: PopupPosition;
    height?: CssLength;
    width?: CssLength;
    withOverlay?: boolean;
    withCloseButton?: boolean;
    closeOnClickOutside?: boolean;
    closeOnEscape?: boolean;
    withinPortal?: boolean;
    zIndex?: number;
    classNames?: PopupSlotClassNames;
    styles?: PopupSlotStyles;
    children?: ReactNode;
}

const POSITION_CONTAINER_CLASS: Record<PopupPosition, string> = {
    bottom: 'items-end justify-center',
    top: 'items-start justify-center',
    left: 'items-stretch justify-start',
    right: 'items-stretch justify-end',
    center: 'items-center justify-center p-4',
};

const POSITION_PANEL_CLASS: Record<PopupPosition, string> = {
    bottom: 'w-full max-h-[85vh] rounded-t-[16px]',
    top: 'w-full max-h-[85vh] rounded-b-[16px]',
    left: 'h-full max-w-[90vw] rounded-r-[16px]',
    right: 'h-full max-w-[90vw] rounded-l-[16px]',
    center: 'w-full max-w-[480px] max-h-[85vh] rounded-[12px]',
};

/**
 * Public Popup sheet primitive compatible with the legacy UI Popup API.
 */
export function Popup({
    opened,
    onClose,
    title,
    position = 'bottom',
    height,
    width,
    withOverlay = true,
    withCloseButton = true,
    closeOnClickOutside = true,
    closeOnEscape = true,
    withinPortal = true,
    zIndex = APP_OVERLAY_Z_INDEX.requirementDetailModal,
    className,
    classNames,
    style,
    styles,
    children,
    ...rest
}: PopupProps) {
    const titleId = useId();
    const onCloseRef = useRef(onClose);
    onCloseRef.current = onClose;

    useEffect(() => {
        if (!opened || !closeOnEscape || typeof window === 'undefined') return undefined;
        const handleKeyDown = (event: KeyboardEvent) => {
            if (event.key === 'Escape' && !event.defaultPrevented) {
                event.stopPropagation();
                onCloseRef.current();
            }
        };
        window.addEventListener('keydown', handleKeyDown);
        return () => window.removeEventListener('keydown', handleKeyDown);
    }, [opened, closeOnEscape]);

    if (!opened) return null;

    const showHeader = title !== undefined || withCloseButton;
    const panelStyle = mergeStyles(
        {
            height: toCssSize(height),
            width: toCssSize(width),
        },
        styles?.content,
        style,
    );

    const node = (
        <div
            {...rest}
            className={cx('fixed inset-0 flex', POSITION_CONTAINER_CLASS[position], classNames?.root, className)}
            style={mergeStyles({ zIndex }, styles?.root)}
        >
            {withOverlay ? (
                <div
                    aria-hidden="true"
                    className={cx(
                        'fixed inset-0 bg-[var(--color-bg-mask,rgba(16,24,40,0.45))]',
                        classNames?.overlay,
                    )}
                    style={styles?.overlay}
                    onClick={() => {
                        if (closeOnClickOutside) onClose();
                    }}
                />
            ) : null}

            <div
                role="dialog"
                aria-modal="true"
                aria-labelledby={title ? titleId : undefined}
                className={cx(
                    'relative z-10 flex flex-col overflow-hidden border border-solid border-[var(--color-line-border,var(--app-border,#e4e7ec))] bg-[var(--color-bg-primary,var(--app-surface,#ffffff))] text-[var(--color-text-text-primary,var(--app-text,#101828))] shadow-xl',
                    POSITION_PANEL_CLASS[position],
                    classNames?.content,
                )}
                style={panelStyle}
            >
                {showHeader ? (
                    <div
                        className={cx(
                            'flex shrink-0 items-center justify-between gap-3 border-b border-solid border-[var(--color-line-border-subtle,var(--app-border,#f2f3f4))] px-4 py-3',
                            classNames?.header,
                        )}
                        style={styles?.header}
                    >
                        <div
                            id={titleId}
                            className={cx(
                                'min-w-0 flex-1 truncate text-[15px] font-semibold text-[var(--color-text-text-primary,var(--app-text,#101828))]',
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
                                    'inline-flex h-7 w-7 shrink-0 cursor-pointer items-center justify-center rounded-[6px] border-0 bg-transparent text-[var(--color-icon-icon-secondary,var(--app-text-muted,#667085))] hover:bg-[var(--color-bg-tertiary,var(--app-surface-subtle,#f2f4f7))]',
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

                <div className={cx('min-h-0 flex-1 overflow-y-auto p-4', classNames?.body)} style={styles?.body}>
                    {children}
                </div>
            </div>
        </div>
    );

    if (withinPortal && typeof document !== 'undefined') {
        return createPortal(node, document.body);
    }
    return node;
}
