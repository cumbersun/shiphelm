import type { CSSProperties, HTMLAttributes, ReactNode } from 'react';
import { AlertCircle, AlertTriangle, CheckCircle2, Info, X } from 'lucide-react';
import { cx, FOCUS_RING_CLASS } from './styleProps';

export type AlertType = 'info' | 'warning' | 'error' | 'success';

export interface AlertProps extends Omit<HTMLAttributes<HTMLDivElement>, 'title'> {
    type?: AlertType;
    title?: ReactNode;
    children?: ReactNode;
    icon?: ReactNode;
    rightSection?: ReactNode;
    withCloseButton?: boolean;
    onClose?: () => void;
    className?: string;
    style?: CSSProperties;
}

const ALERT_TYPE_CLASSES: Record<AlertType, string> = {
    info: 'border-[var(--color-line-divider-strong,var(--app-border,#bfdbfe))] bg-[var(--color-cmpt-button-soft,var(--app-surface-alt,#eff6ff))] text-[var(--color-text-text-primary,var(--app-text,#070808))]',
    warning:
        'border-[var(--tag-status-warning-border,#f59e0b)] bg-[var(--tag-status-warning-bg,#fffbeb)] text-[var(--color-text-text-primary,var(--app-text,#070808))]',
    error: 'border-[var(--app-danger,#e5484d)] bg-[color-mix(in_srgb,var(--app-danger,#e5484d)_10%,var(--color-bg-primary,var(--app-surface,#ffffff)))] text-[var(--color-text-text-primary,var(--app-text,#070808))]',
    success:
        'border-[var(--tag-status-success-border,#22c55e)] bg-[var(--tag-status-success-bg,#f0fdf4)] text-[var(--color-text-text-primary,var(--app-text,#070808))]',
};

const ALERT_ICON_COLOR: Record<AlertType, string> = {
    info: 'text-[var(--app-accent,#2563eb)]',
    warning: 'text-[var(--tag-status-warning-fg,#d97706)]',
    error: 'text-[var(--app-danger,#e5484d)]',
    success: 'text-[var(--tag-status-success-fg,#16a34a)]',
};

function DefaultAlertIcon({ type }: { type: AlertType }) {
    switch (type) {
        case 'warning':
            return <AlertTriangle size={16} aria-hidden="true" />;
        case 'error':
            return <AlertCircle size={16} aria-hidden="true" />;
        case 'success':
            return <CheckCircle2 size={16} aria-hidden="true" />;
        case 'info':
        default:
            return <Info size={16} aria-hidden="true" />;
    }
}

export function Alert({
    type = 'info',
    title,
    children,
    icon,
    rightSection,
    withCloseButton = false,
    onClose,
    className,
    style,
    ...rest
}: AlertProps) {
    return (
        <div
            role="alert"
            data-alert-type={type}
            className={cx(
                'flex items-start justify-between gap-3 rounded-[8px] border border-solid px-3.5 py-2.5 text-[13px] leading-5',
                ALERT_TYPE_CLASSES[type],
                className,
            )}
            style={style}
            {...rest}
        >
            <div className="flex min-w-0 flex-1 items-start gap-2.5">
                <span className={cx('mt-0.5 inline-flex shrink-0 items-center', ALERT_ICON_COLOR[type])}>
                    {icon ?? <DefaultAlertIcon type={type} />}
                </span>
                <div className="min-w-0 flex-1">
                    {title !== undefined && title !== null && title !== false ? (
                        <div className="font-medium text-[var(--color-text-text-primary,var(--app-text,#070808))]">
                            {title}
                        </div>
                    ) : null}
                    {children !== undefined && children !== null && children !== false ? (
                        <div className="text-[12px] text-[var(--color-text-text-secondary,var(--app-text-muted,#525866))]">
                            {children}
                        </div>
                    ) : null}
                </div>
            </div>
            {rightSection || withCloseButton ? (
                <div className="flex shrink-0 items-center gap-2">
                    {rightSection}
                    {withCloseButton ? (
                        <button
                            type="button"
                            aria-label="关闭提示"
                            onClick={onClose}
                            className={cx(
                                'inline-flex h-6 w-6 cursor-pointer items-center justify-center rounded-[4px] border-0 bg-transparent text-[var(--color-text-text-secondary,var(--app-text-muted,#84888c))] hover:text-[var(--color-text-text-primary,var(--app-text,#070808))]',
                                FOCUS_RING_CLASS,
                            )}
                        >
                            <X size={14} aria-hidden="true" />
                        </button>
                    ) : null}
                </div>
            ) : null}
        </div>
    );
}
