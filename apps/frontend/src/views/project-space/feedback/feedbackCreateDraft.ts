import type { FeedbackCreateInput } from '@/api/feedbackApi';
export type FeedbackCreateAttempt = { key: string; fingerprint: string };
const keyFor = (userId: string, spaceId: string) => `feedback-create-pending:${encodeURIComponent(userId)}:${encodeURIComponent(spaceId)}`;
export async function feedbackCreateFingerprint(input: FeedbackCreateInput): Promise<string> {
    const canonical = JSON.stringify(input, (_key, value) => value && typeof value === 'object' && !Array.isArray(value)
        ? Object.fromEntries(Object.keys(value).sort().map(key => [key, value[key]])) : value);
    const digest = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(canonical));
    return Array.from(new Uint8Array(digest), byte => byte.toString(16).padStart(2, '0')).join('');
}
export function readFeedbackCreateAttempt(userId: string, spaceId: string): FeedbackCreateAttempt | null {
    const key = keyFor(userId, spaceId);
    try {
        const raw = sessionStorage.getItem(key);
        if (raw === null) return null;
        const attempt = JSON.parse(raw) as Partial<FeedbackCreateAttempt> | null;
        if (typeof attempt?.key === 'string' && attempt.key && typeof attempt.fingerprint === 'string' && /^[a-f0-9]{64}$/.test(attempt.fingerprint)) return { key: attempt.key, fingerprint: attempt.fingerprint };
    } catch { /* Older or invalid data must not restore a form. */ }
    try { sessionStorage.removeItem(key); } catch { /* Storage can be unavailable. */ }
    return null;
}
export function rememberFeedbackCreateAttempt(userId: string, spaceId: string, attempt: FeedbackCreateAttempt): void {
    try { sessionStorage.setItem(keyFor(userId, spaceId), JSON.stringify(attempt)); } catch { /* The mounted form retains the retry key. */ }
}
export function clearFeedbackCreateAttempt(userId: string, spaceId: string, attempt: FeedbackCreateAttempt): void {
    try { if (readFeedbackCreateAttempt(userId, spaceId)?.key === attempt.key) sessionStorage.removeItem(keyFor(userId, spaceId)); } catch { /* Storage can be unavailable. */ }
}
