// A lost response is not a rejection. Read the receipt before offering a retry;
// all retries retain the same client_request_id until acceptance is confirmed.
export function uncertainSend(error: unknown) {
    const e = error as { httpStatus?: number; status?: number } | undefined;
    const status = e?.httpStatus ?? e?.status;
    return !status || status === 408 || status >= 500;
}
export async function submitWithReceipt<T>(submit: () => Promise<T>, lookup: () => Promise<T | undefined>, checking: () => void, retry = false): Promise<T> {
    if (retry) {
        checking();
        const accepted = await lookup();
        if (accepted) return accepted;
    }
    try { return await submit(); }
    catch (error) {
        if (uncertainSend(error)) {
            checking();
            try { const accepted = await lookup(); if (accepted) return accepted; } catch { /* Preserve the unresolved identity and draft. */ }
        }
        throw error;
    }
}
