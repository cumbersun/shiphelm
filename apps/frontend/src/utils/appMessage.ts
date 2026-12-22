import { hideNotification, showNotification, type NotificationData } from '@gate/gate-ui';

const ERROR_DEDUPE_WINDOW_MS = 1200;

type NoticeType = NonNullable<NotificationData['type']>;

let lastErrorToast: { fingerprint: string; shownAt: number } | null = null;

function textOf(content: unknown): string {
    if (typeof content === 'string' || typeof content === 'number') return String(content).trim();
    if (content && typeof content === 'object' && 'content' in content) {
        const value = (content as { content?: unknown }).content;
        if (typeof value === 'string' || typeof value === 'number') return String(value).trim();
    }
    return '';
}

/** antd message 的时长单位是秒；Gate 的 autoClose 是毫秒，0 表示不自动关闭。 */
function autoCloseFromAntdDuration(duration?: number): boolean | number | undefined {
    if (duration === undefined) return undefined;
    if (duration === 0) return false;
    return duration * 1000;
}

function show(type: NoticeType, content: unknown, duration?: number, onClose?: () => void): string {
    const message = typeof content === 'string' || typeof content === 'number' || content == null
        ? String(content ?? '')
        : content;
    try {
        return showNotification({
            type,
            message: message as NotificationData['message'],
            autoClose: autoCloseFromAntdDuration(duration),
            onClose: onClose ? () => onClose() : undefined,
        });
    } catch (error) {
        if (error instanceof Error && error.message.includes('not mounted')) return '';
        throw error;
    }
}

export const appMessage = {
    success(content: unknown, duration?: number, onClose?: () => void) {
        return show('success', content, duration, onClose);
    },
    warning(content: unknown, duration?: number, onClose?: () => void) {
        return show('warning', content, duration, onClose);
    },
    info(content: unknown, duration?: number, onClose?: () => void) {
        return show('information', content, duration, onClose);
    },
    error(content: unknown, duration?: number, onClose?: () => void) {
        const fingerprint = textOf(content);
        const now = Date.now();
        if (
            fingerprint
            && lastErrorToast?.fingerprint === fingerprint
            && now - lastErrorToast.shownAt < ERROR_DEDUPE_WINDOW_MS
        ) {
            return '';
        }
        if (fingerprint) lastErrorToast = { fingerprint, shownAt: now };
        return show('error', content, duration, onClose);
    },
    loading(content: unknown, duration = 0) {
        const id = show('pending', content, duration);
        return () => {
            if (id) hideNotification(id);
        };
    },
};
