/**
 * Lightweight stand-ins for @gate/gate-ui used only in unit tests.
 * Avoids ThemeProvider / Mantine runtime requirements.
 */
import type { ReactNode } from 'react';

export type MockModalProps = {
    opened?: boolean;
    onClose?: () => void;
    children?: ReactNode;
    title?: ReactNode;
    [key: string]: unknown;
};

export function MockModal({ opened, onClose, children, title, zIndex, 'data-command-palette-blocking': commandPaletteBlocking }: MockModalProps) {
    // Gate UI keeps an empty Modal root mounted when closed. Preserve that
    // behavior for blocking-dialog tests so stale blocker markers are caught.
    if (!opened && commandPaletteBlocking === undefined) return null;
    return (
        <div data-testid="gate-modal" data-z-index={zIndex as string | number | undefined} data-command-palette-blocking={commandPaletteBlocking as string | undefined} role={opened ? 'dialog' : undefined}>
            {opened ? (
                <>
                    {title ? <div data-testid="gate-modal-title">{title}</div> : null}
                    <div data-testid="gate-modal-body">{children}</div>
                    <button type="button" data-testid="gate-modal-close" onClick={() => onClose?.()}>
                        close
                    </button>
                </>
            ) : null}
        </div>
    );
}

MockModal.Header = function MockModalHeader({ children }: { children?: ReactNode }) {
    return <div data-testid="gate-modal-header">{children}</div>;
};

MockModal.Footer = function MockModalFooter({ children }: { children?: ReactNode }) {
    return <div data-testid="gate-modal-footer">{children}</div>;
};

export type MockPopupProps = {
    opened?: boolean;
    onClose?: () => void;
    children?: ReactNode;
    title?: ReactNode;
    [key: string]: unknown;
};

export function MockPopup({ opened, onClose, children, title }: MockPopupProps) {
    if (!opened) return null;
    return (
        <div data-testid="gate-popup" role="dialog">
            {title ? <div data-testid="gate-popup-title">{title}</div> : null}
            <div data-testid="gate-popup-body">{children}</div>
            <button type="button" data-testid="gate-popup-close" onClick={() => onClose?.()}>
                close
            </button>
        </div>
    );
}

export type MockAction = {
    key: string;
    label: string;
    disabled?: boolean;
    danger?: boolean;
};

export type MockActionSheetProps = {
    opened?: boolean;
    onClose?: () => void;
    onAction?: (action: MockAction, index: number) => void;
    actions?: MockAction[];
    children?: ReactNode;
    title?: ReactNode;
    [key: string]: unknown;
};

export function MockActionSheet({
    opened,
    onClose,
    onAction,
    actions = [],
    children,
    title,
}: MockActionSheetProps) {
    if (!opened) return null;
    return (
        <div data-testid="gate-actionsheet" role="dialog">
            {title ? <div data-testid="gate-actionsheet-title">{title}</div> : null}
            {actions.map((action, index) => (
                <button
                    key={action.key}
                    type="button"
                    data-testid={`gate-actionsheet-action-${action.key}`}
                    disabled={action.disabled}
                    onClick={() => onAction?.(action, index)}
                >
                    {action.label}
                </button>
            ))}
            {children}
            <button type="button" data-testid="gate-actionsheet-close" onClick={() => onClose?.()}>
                cancel
            </button>
        </div>
    );
}

export type MockPopupMenuProps = {
    open?: boolean;
    onOpenChange?: (open: boolean) => void;
    children?: ReactNode;
    menu?: Array<{ key: string; label: string; disabled?: boolean; onClick?: () => void }>;
    [key: string]: unknown;
};

export function MockPopupMenu({ open, onOpenChange, children, menu = [] }: MockPopupMenuProps) {
    return (
        <div data-testid="gate-popupmenu">
            <div
                data-testid="gate-popupmenu-trigger"
                onClick={() => onOpenChange?.(!open)}
                onKeyDown={() => undefined}
                role="button"
                tabIndex={0}
            >
                {children}
            </div>
            {open ? (
                <div data-testid="gate-popupmenu-panel" role="menu">
                    {menu.map((item) => (
                        <button
                            key={item.key}
                            type="button"
                            role="menuitem"
                            data-testid={`gate-popupmenu-item-${item.key}`}
                            disabled={item.disabled}
                            onClick={() => {
                                if (item.disabled) return;
                                item.onClick?.();
                                onOpenChange?.(false);
                            }}
                        >
                            {item.label}
                        </button>
                    ))}
                </div>
            ) : null}
        </div>
    );
}

export type MockPopoverProps = {
    opened?: boolean;
    onOpenChange?: (open: boolean) => void;
    children?: ReactNode;
    content?: ReactNode;
    disabled?: boolean;
    [key: string]: unknown;
};

export function MockPopover({ opened, children, content }: MockPopoverProps) {
    return (
        <div data-testid="gate-popover">
            {children}
            {opened ? <div data-testid="gate-popover-content">{content}</div> : null}
        </div>
    );
}

export type MockPaginationProps = {
    total?: number;
    value?: number;
    onChange?: (page: number) => void;
    disabled?: boolean;
    [key: string]: unknown;
};

export function MockPagination({ total = 1, value = 1, onChange, disabled }: MockPaginationProps) {
    return (
        <div data-testid="gate-pagination" data-total={total} data-value={value} data-disabled={disabled ? '1' : '0'}>
            <button
                type="button"
                data-testid="gate-pagination-prev"
                disabled={disabled || value <= 1}
                onClick={() => onChange?.(Math.max(1, (value ?? 1) - 1))}
            >
                prev
            </button>
            <span data-testid="gate-pagination-label">
                {value}/{total}
            </span>
            <button
                type="button"
                data-testid="gate-pagination-next"
                disabled={disabled || value >= total}
                onClick={() => onChange?.(Math.min(total, (value ?? 1) + 1))}
            >
                next
            </button>
        </div>
    );
}
