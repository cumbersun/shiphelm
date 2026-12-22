export function extractApiErrorMessage(data: unknown, fallback: string): string {
    if (!data || typeof data !== 'object') return fallback;
    const payload = data as { message?: unknown; error?: unknown };
    if (typeof payload.message === 'string' && payload.message.trim()) {
        return payload.message;
    }
    if (payload.error && typeof payload.error === 'object') {
        const nestedMessage = (payload.error as { message?: unknown }).message;
        if (typeof nestedMessage === 'string' && nestedMessage.trim()) {
            return nestedMessage;
        }
    }
    return fallback;
}
