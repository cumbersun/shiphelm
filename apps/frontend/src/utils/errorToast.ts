import { appMessage } from './appMessage';

const REQUEST_ERROR_TOAST_SHOWN = '__aicpRequestErrorToastShown';

type ToastAwareError = Error & {
    [REQUEST_ERROR_TOAST_SHOWN]?: boolean;
};

export function markErrorToastShown<T extends Error>(error: T): T {
    Object.defineProperty(error, REQUEST_ERROR_TOAST_SHOWN, {
        value: true,
        configurable: true,
    });
    return error;
}

export function wasErrorToastShown(error: unknown): boolean {
    return Boolean(
        error
        && typeof error === 'object'
        && (error as ToastAwareError)[REQUEST_ERROR_TOAST_SHOWN],
    );
}

export function getErrorMessage(error: unknown, fallback: string): string {
    if (error instanceof Error && error.message) {
        return error.message;
    }
    if (typeof error === 'string' && error.trim()) {
        return error.trim();
    }
    return fallback;
}

export function showErrorToast(
    error: unknown,
    fallback: string,
): string | undefined {
    if (wasErrorToastShown(error)) return undefined;
    return appMessage.error(getErrorMessage(error, fallback));
}
