import type { CSSProperties, ReactNode } from 'react';

export type NotificationType = 'success' | 'error' | 'warning' | 'info' | 'information' | 'pending' | 'loading';

export type NotificationPosition =
    | 'top-left'
    | 'top-center'
    | 'top-right'
    | 'bottom-left'
    | 'bottom-center'
    | 'bottom-right';

export interface NotificationData {
    id?: string;
    type?: NotificationType;
    title?: ReactNode;
    message?: ReactNode;
    autoClose?: boolean | number;
    withCloseButton?: boolean;
    position?: NotificationPosition;
    onClose?: (props: NotificationData) => void;
    className?: string;
    style?: CSSProperties;
}

export interface NormalizedNotification extends NotificationData {
    id: string;
    type: NotificationType;
    autoClose: false | number;
    withCloseButton: boolean;
    position: NotificationPosition;
}

export interface NotificationState {
    notifications: NormalizedNotification[];
    queue: NormalizedNotification[];
}

export type NotificationAction =
    | { type: 'SHOW'; payload: NormalizedNotification; limit: number }
    | { type: 'UPDATE'; payload: Partial<NotificationData> & { id: string } }
    | { type: 'HIDE'; id: string }
    | { type: 'CLEAN' }
    | { type: 'CLEAN_QUEUE' };

export const DEFAULT_NOTIFICATION_AUTO_CLOSE_MS = 4000;
export const DEFAULT_NOTIFICATION_LIMIT = 5;
export const NOTIFICATIONS_UNMOUNTED_ERROR = 'Notifications context is not mounted yet.';

let sequence = 0;

export function generateNotificationId(): string {
    sequence += 1;
    return `shiphelm-notice-${sequence}`;
}

export function resolveAutoCloseMs(
    autoClose: boolean | number | undefined,
    type: NotificationType = 'info',
): false | number {
    if (autoClose === false) return false;
    if (typeof autoClose === 'number') {
        return autoClose > 0 && Number.isFinite(autoClose) ? autoClose : false;
    }
    if (autoClose === true) return DEFAULT_NOTIFICATION_AUTO_CLOSE_MS;
    if (type === 'pending' || type === 'loading') return false;
    return DEFAULT_NOTIFICATION_AUTO_CLOSE_MS;
}

export function normalizeNotificationInput(
    input: NotificationData,
    idFactory: () => string = generateNotificationId,
): NormalizedNotification {
    const type: NotificationType = input.type ?? 'info';
    const id = input.id && input.id.trim() !== '' ? input.id : idFactory();
    return {
        ...input,
        id,
        type,
        autoClose: resolveAutoCloseMs(input.autoClose, type),
        withCloseButton: input.withCloseButton ?? true,
        position: input.position ?? 'top-center',
    };
}

export function reduceNotificationState(
    state: NotificationState,
    action: NotificationAction,
): NotificationState {
    switch (action.type) {
        case 'SHOW': {
            const item = action.payload;
            const limit = Math.max(1, action.limit);
            const inActive = state.notifications.findIndex((n) => n.id === item.id);
            if (inActive >= 0) {
                const next = state.notifications.slice();
                next[inActive] = item;
                return { ...state, notifications: next };
            }
            const inQueue = state.queue.findIndex((n) => n.id === item.id);
            if (inQueue >= 0) {
                const nextQueue = state.queue.slice();
                nextQueue[inQueue] = item;
                return { ...state, queue: nextQueue };
            }
            if (state.notifications.length < limit) {
                return {
                    ...state,
                    notifications: [...state.notifications, item],
                };
            }
            return {
                ...state,
                queue: [...state.queue, item],
            };
        }
        case 'UPDATE': {
            const { id, ...patch } = action.payload;
            const updateEntry = (entry: NormalizedNotification): NormalizedNotification => {
                if (entry.id !== id) return entry;
                const nextType = patch.type ?? entry.type;
                return {
                    ...entry,
                    ...patch,
                    id: entry.id,
                    type: nextType,
                    autoClose:
                        patch.autoClose !== undefined
                            ? resolveAutoCloseMs(patch.autoClose, nextType)
                            : entry.autoClose,
                    withCloseButton: patch.withCloseButton ?? entry.withCloseButton,
                    position: patch.position ?? entry.position,
                };
            };
            return {
                notifications: state.notifications.map(updateEntry),
                queue: state.queue.map(updateEntry),
            };
        }
        case 'HIDE': {
            const nextNotifications = state.notifications.filter((n) => n.id !== action.id);
            const nextQueue = state.queue.filter((n) => n.id !== action.id);
            if (nextNotifications.length < state.notifications.length && nextQueue.length > 0) {
                const [promoted, ...restQueue] = nextQueue;
                return {
                    notifications: [...nextNotifications, promoted],
                    queue: restQueue,
                };
            }
            return {
                notifications: nextNotifications,
                queue: nextQueue,
            };
        }
        case 'CLEAN':
            return { notifications: [], queue: [] };
        case 'CLEAN_QUEUE':
            return { ...state, queue: [] };
        default:
            return state;
    }
}

export interface NotificationStore {
    getState: () => NotificationState;
    subscribe: (listener: () => void) => () => void;
    show: (data: NotificationData) => string;
    update: (data: Partial<NotificationData> & { id: string }) => void;
    hide: (id: string) => void;
    clean: () => void;
    cleanQueue: () => void;
}

export function createNotificationStore(options?: {
    limit?: number;
    idFactory?: () => string;
}): NotificationStore {
    const limit = options?.limit ?? DEFAULT_NOTIFICATION_LIMIT;
    const idFactory = options?.idFactory ?? generateNotificationId;
    let state: NotificationState = { notifications: [], queue: [] };
    const listeners = new Set<() => void>();

    const emit = () => {
        for (const listener of listeners) {
            listener();
        }
    };

    const dispatch = (action: NotificationAction) => {
        const next = reduceNotificationState(state, action);
        if (next !== state) {
            state = next;
            emit();
        }
    };

    return {
        getState: () => state,
        subscribe: (listener) => {
            listeners.add(listener);
            return () => {
                listeners.delete(listener);
            };
        },
        show: (data) => {
            const normalized = normalizeNotificationInput(data, idFactory);
            dispatch({ type: 'SHOW', payload: normalized, limit });
            return normalized.id;
        },
        update: (data) => {
            dispatch({ type: 'UPDATE', payload: data });
        },
        hide: (id) => {
            const target =
                state.notifications.find((n) => n.id === id) ??
                state.queue.find((n) => n.id === id);
            dispatch({ type: 'HIDE', id });
            if (target?.onClose) {
                target.onClose(target);
            }
        },
        clean: () => {
            dispatch({ type: 'CLEAN' });
        },
        cleanQueue: () => {
            dispatch({ type: 'CLEAN_QUEUE' });
        },
    };
}
