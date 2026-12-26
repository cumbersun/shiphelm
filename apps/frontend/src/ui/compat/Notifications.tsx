import {
    createContext,
    useContext,
    useEffect,
    useMemo,
    useRef,
    useSyncExternalStore,
    type CSSProperties,
    type ReactNode,
} from 'react';
import { createPortal } from 'react-dom';
import { AlertCircle, AlertTriangle, CheckCircle2, Info, X } from 'lucide-react';
import { InlineLoading } from '../InlineLoading';
import { APP_OVERLAY_Z_INDEX } from '../overlayZIndex';
import {
    createNotificationStore,
    DEFAULT_NOTIFICATION_LIMIT,
    NOTIFICATIONS_UNMOUNTED_ERROR,
    type NotificationData,
    type NotificationPosition,
    type NotificationState,
    type NotificationStore,
    type NotificationType,
    type NormalizedNotification,
} from './notificationStore';
import { cx, FOCUS_RING_CLASS } from './styleProps';

export type { NotificationData, NotificationPosition, NotificationType };

export interface NotificationsProviderProps {
    children?: ReactNode;
    limit?: number;
}

export interface NotificationsProps {
    zIndex?: number;
    position?: NotificationPosition;
    limit?: number;
    className?: string;
    style?: CSSProperties;
}

export interface UseNotificationsResult {
    notifications: NormalizedNotification[];
    queue: NormalizedNotification[];
    showNotification: (data: NotificationData) => string;
    hideNotification: (id: string) => void;
    updateNotification: (data: Partial<NotificationData> & { id: string }) => void;
    clean: () => void;
    cleanQueue: () => void;
}

const NotificationsContext = createContext<NotificationStore | null>(null);

const EMPTY_NOTIFICATION_STATE: NotificationState = {
    notifications: [],
    queue: [],
};

let activeGlobalStore: NotificationStore | null = null;

function requireGlobalStore(): NotificationStore {
    if (!activeGlobalStore) {
        throw new Error(NOTIFICATIONS_UNMOUNTED_ERROR);
    }
    return activeGlobalStore;
}

export function showNotification(data: NotificationData): string {
    return requireGlobalStore().show(data);
}

export function hideNotification(id: string): void {
    requireGlobalStore().hide(id);
}

export function updateNotification(data: Partial<NotificationData> & { id: string }): void {
    requireGlobalStore().update(data);
}

export const notifications = {
    show: showNotification,
    hide: hideNotification,
    update: updateNotification,
    clean: () => requireGlobalStore().clean(),
    cleanQueue: () => requireGlobalStore().cleanQueue(),
};

export function NotificationsProvider({
    children,
    limit = DEFAULT_NOTIFICATION_LIMIT,
}: NotificationsProviderProps) {
    const storeRef = useRef<NotificationStore | null>(null);
    if (!storeRef.current) {
        storeRef.current = createNotificationStore({ limit });
    }
    const store = storeRef.current;

    useEffect(() => {
        activeGlobalStore = store;
        return () => {
            if (activeGlobalStore === store) {
                activeGlobalStore = null;
            }
        };
    }, [store]);

    return (
        <NotificationsContext.Provider value={store}>
            {children}
        </NotificationsContext.Provider>
    );
}

export function useNotifications(): UseNotificationsResult {
    const contextStore = useContext(NotificationsContext);
    const store = contextStore ?? activeGlobalStore;

    const snapshot = useSyncExternalStore(
        (listener) => (store ? store.subscribe(listener) : () => undefined),
        () => (store ? store.getState() : EMPTY_NOTIFICATION_STATE),
        () => EMPTY_NOTIFICATION_STATE,
    );

    return useMemo<UseNotificationsResult>(() => {
        const resolveStore = (): NotificationStore => {
            if (!store) {
                throw new Error(NOTIFICATIONS_UNMOUNTED_ERROR);
            }
            return store;
        };

        return {
            notifications: snapshot.notifications,
            queue: snapshot.queue,
            showNotification: (data) => resolveStore().show(data),
            hideNotification: (id) => resolveStore().hide(id),
            updateNotification: (data) => resolveStore().update(data),
            clean: () => resolveStore().clean(),
            cleanQueue: () => resolveStore().cleanQueue(),
        };
    }, [store, snapshot]);
}

const POSITION_CLASSES: Record<NotificationPosition, string> = {
    'top-left': 'top-4 left-4 items-start',
    'top-center': 'top-4 left-1/2 -translate-x-1/2 items-center',
    'top-right': 'top-4 right-4 items-end',
    'bottom-left': 'bottom-4 left-4 items-start',
    'bottom-center': 'bottom-4 left-1/2 -translate-x-1/2 items-center',
    'bottom-right': 'bottom-4 right-4 items-end',
};

function NotificationIcon({ type }: { type: NotificationType }) {
    switch (type) {
        case 'success':
            return <CheckCircle2 size={16} className="text-[var(--tag-status-success-fg,#16a34a)]" aria-hidden="true" />;
        case 'error':
            return <AlertCircle size={16} className="text-[var(--app-danger,#e5484d)]" aria-hidden="true" />;
        case 'warning':
            return <AlertTriangle size={16} className="text-[var(--tag-status-warning-fg,#d97706)]" aria-hidden="true" />;
        case 'pending':
        case 'loading':
            return <InlineLoading size={14} />;
        case 'info':
        case 'information':
        default:
            return <Info size={16} className="text-[var(--app-accent,#2563eb)]" aria-hidden="true" />;
    }
}

function NotificationItem({
    item,
    onDismiss,
}: {
    item: NormalizedNotification;
    onDismiss: (id: string) => void;
}) {
    useEffect(() => {
        if (item.autoClose === false || item.autoClose <= 0) return undefined;
        const timer = window.setTimeout(() => {
            onDismiss(item.id);
        }, item.autoClose);
        return () => window.clearTimeout(timer);
    }, [item.id, item.autoClose, onDismiss]);

    return (
        <div
            role={item.type === 'error' ? 'alert' : 'status'}
            aria-live={item.type === 'error' ? 'assertive' : 'polite'}
            data-notification-id={item.id}
            data-notification-type={item.type}
            className={cx(
                'pointer-events-auto flex max-w-[420px] items-start gap-2.5 rounded-[8px] border border-solid border-[var(--color-line-divider-strong,var(--app-border,#d9dce0))] bg-[var(--color-bg-primary,var(--app-surface,#ffffff))] px-3.5 py-2.5 text-[13px] text-[var(--color-text-text-primary,var(--app-text,#070808))] shadow-lg',
                item.className,
            )}
            style={item.style}
        >
            <span className="mt-0.5 inline-flex shrink-0 items-center">
                <NotificationIcon type={item.type} />
            </span>
            <div className="min-w-0 flex-1 leading-5">
                {item.title ? <div className="font-medium">{item.title}</div> : null}
                {item.message ? (
                    <div className="break-words text-[var(--color-text-text-primary,var(--app-text,#070808))]">
                        {item.message}
                    </div>
                ) : null}
            </div>
            {item.withCloseButton ? (
                <button
                    type="button"
                    aria-label="关闭通知"
                    onClick={() => onDismiss(item.id)}
                    className={cx(
                        'inline-flex h-5 w-5 shrink-0 cursor-pointer items-center justify-center rounded-[4px] border-0 bg-transparent text-[var(--color-text-text-tertiary,var(--app-text-muted,#84888c))] hover:text-[var(--color-text-text-primary,var(--app-text,#070808))]',
                        FOCUS_RING_CLASS,
                    )}
                >
                    <X size={13} aria-hidden="true" />
                </button>
            ) : null}
        </div>
    );
}

export function Notifications({
    zIndex = APP_OVERLAY_Z_INDEX.notification,
    position = 'top-center',
    className,
    style,
}: NotificationsProps) {
    const contextStore = useContext(NotificationsContext);
    const store = contextStore ?? activeGlobalStore;

    const snapshot = useSyncExternalStore(
        (listener) => (store ? store.subscribe(listener) : () => undefined),
        () => (store ? store.getState() : EMPTY_NOTIFICATION_STATE),
        () => EMPTY_NOTIFICATION_STATE,
    );

    if (typeof document === 'undefined' || snapshot.notifications.length === 0) {
        return null;
    }

    const content = (
        <div
            className={cx(
                'pointer-events-none fixed flex flex-col gap-2',
                POSITION_CLASSES[position],
                className,
            )}
            style={{ zIndex, ...style }}
        >
            {snapshot.notifications.map((item) => (
                <NotificationItem
                    key={item.id}
                    item={item}
                    onDismiss={(id) => store?.hide(id)}
                />
            ))}
        </div>
    );

    return createPortal(content, document.body);
}
