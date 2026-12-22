import type { FeedbackBugCreateInput } from '@/api/feedbackApi';

export type FeedbackBugCreateAttempt = { key: string; input: FeedbackBugCreateInput };
const storageKey = (userId: string, feedbackId: string) => `feedback-bug-create:${encodeURIComponent(userId)}:${encodeURIComponent(feedbackId)}`;

export function readFeedbackBugCreateAttempt(userId: string, feedbackId: string): FeedbackBugCreateAttempt | null {
    try {
        const attempt = JSON.parse(sessionStorage.getItem(storageKey(userId, feedbackId)) ?? 'null') as FeedbackBugCreateAttempt | null;
        return attempt?.key && attempt.input?.bug?.title && Number.isSafeInteger(attempt.input.expectedVersion) && attempt.input.expectedVersion > 0 ? attempt : null;
    } catch { return null; }
}

export function rememberFeedbackBugCreateAttempt(userId: string, feedbackId: string, attempt: FeedbackBugCreateAttempt | null): void {
    try { if (attempt) sessionStorage.setItem(storageKey(userId, feedbackId), JSON.stringify(attempt)); else sessionStorage.removeItem(storageKey(userId, feedbackId)); } catch { /* The mounted original form keeps the same attempt. */ }
}
