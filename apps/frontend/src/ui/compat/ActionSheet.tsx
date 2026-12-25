import { useEffect, type CSSProperties, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { APP_OVERLAY_Z_INDEX } from '../overlayZIndex';
import { cx, FOCUS_RING_CLASS } from './styleProps';

export interface ActionSheetAction {
    key: string;
    label: ReactNode;
    disabled?: boolean;
    danger?: boolean;
    description?: ReactNode;
    icon?: ReactNode;
}

export interface ActionSheetProps {
    opened?: boolean;
    onClose?: () => void;
    title?: ReactNode;
    description?: ReactNode;
    cancelText?: ReactNode;
    actions?: ActionSheetAction[];
    onAction?: (action: ActionSheetAction, index: number) => void;
    children?: ReactNode;
    zIndex?: number;
    closeOnOverlayClick?: boolean;
    closeOnEscape?: boolean;
    className?: string;
    style?: CSSProperties;
}

export function ActionSheet({
    opened = false,
    onClose,
    title,
    description,
    cancelText = '取消',
    actions = [],
    onAction,
    children,
    zIndex = APP_OVERLAY_Z_INDEX.requirementDetailModal,
    closeOnOverlayClick = true,
    closeOnEscape = true,
    className,
    style,
}: ActionSheetProps) {
    useEffect(() => {
        if (!opened || !closeOnEscape) return undefined;
        const handleKeyDown = (event: KeyboardEvent) => {
            if (event.key === 'Escape') {
                event.stopPropagation();
                onClose?.();
            }
        };
        window.addEventListener('keydown', handleKeyDown);
        return () => window.removeEventListener('keydown', handleKeyDown);
    }, [opened, closeOnEscape, onClose]);

    if (!opened || typeof document === 'undefined') {
        return null;
    }

    const panel = (
        <div
            className="fixed inset-0 flex items-end justify-center bg-black/40 p-3 sm:items-center"
            style={{ zIndex }}
            onClick={(event) => {
                if (closeOnOverlayClick && event.target === event.currentTarget) {
                    onClose?.();
                }
            }}
        >
            <div
                role="dialog"
                aria-modal="true"
                className={cx(
                    'flex w-full max-w-[420px] flex-col overflow-hidden rounded-[12px] border border-solid border-[var(--color-line-divider-strong,var(--app-border,#d9dce0))] bg-[var(--color-bg-primary,var(--app-surface,#ffffff))] text-[var(--color-text-text-primary,var(--app-text,#070808))] shadow-xl',
                    className,
                )}
                style={style}
            >
                {title || description ? (
                    <div className="border-b border-solid border-[var(--color-line-divider-subtle,var(--app-border,#e5e7eb))] px-4 py-3 text-center">
                        {title ? <div className="text-[14px] font-semibold">{title}</div> : null}
                        {description ? (
                            <div className="mt-1 text-[12px] text-[var(--color-text-text-secondary,var(--app-text-muted,#84888c))]">
                                {description}
                            </div>
                        ) : null}
                    </div>
                ) : null}

                {actions.length > 0 ? (
                    <div className="flex flex-col divide-y divide-[var(--color-line-divider-subtle,var(--app-border,#e5e7eb))]">
                        {actions.map((action, index) => (
                            <button
                                key={action.key}
                                type="button"
                                disabled={action.disabled}
                                onClick={() => {
                                    if (action.disabled) return;
                                    onAction?.(action, index);
                                }}
                                className={cx(
                                    'flex w-full items-center justify-center gap-2 border-0 bg-transparent px-4 py-3 text-[14px] font-medium transition-colors',
                                    FOCUS_RING_CLASS,
                                    action.disabled
                                        ? 'cursor-not-allowed opacity-45'
                                        : 'cursor-pointer hover:bg-[var(--color-cmpt-button-soft,var(--app-surface-alt,#f5f6f7))]',
                                    action.danger
                                        ? 'text-[var(--app-danger,#e5484d)]'
                                        : 'text-[var(--color-text-text-primary,var(--app-text,#070808))]',
                                )}
                            >
                                {action.icon}
                                <span>{action.label}</span>
                            </button>
                        ))}
                    </div>
                ) : null}

                {children ? <div className="px-4 py-3">{children}</div> : null}

                {cancelText !== null && cancelText !== false ? (
                    <div className="border-t-4 border-solid border-[var(--color-cmpt-button-soft,var(--app-surface-alt,#f5f6f7))]">
                        <button
                            type="button"
                            onClick={() => onClose?.()}
                            className={cx(
                                'flex w-full cursor-pointer items-center justify-center border-0 bg-transparent px-4 py-3 text-[14px] font-medium text-[var(--color-text-text-secondary,var(--app-text-muted,#525866))] hover:bg-[var(--color-cmpt-button-soft,var(--app-surface-alt,#f5f6f7))]',
                                FOCUS_RING_CLASS,
                            )}
                        >
                            {cancelText}
                        </button>
                    </div>
                ) : null}
            </div>
        </div>
    );

    return createPortal(panel, document.body);
}
