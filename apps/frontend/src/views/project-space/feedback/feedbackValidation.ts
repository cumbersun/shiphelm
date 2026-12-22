import { showNotification } from '@gate/gate-ui';

/** Keep field-level messages actionable without exposing API field paths. */
export function feedbackValidationMessage(failure: unknown, fallback: string): string {
    if (failure && typeof failure === 'object' && 'fieldErrors' in failure) {
        const messages = Object.values((failure as { fieldErrors?: Record<string, string> }).fieldErrors ?? {}).filter(Boolean);
        if (messages.length) return [...new Set(messages)].join('；');
    }
    return failure instanceof Error ? failure.message : fallback;
}

export function notifyFeedbackValidation(message: string): void {
    showNotification({ type: 'error', position: 'top-center', message, autoClose: 6000 });
}
