import type { FeedbackActionInput, FeedbackAttachmentModule, FeedbackDraftInput } from '@/api/feedbackApi';

export type FeedbackWriteInput = { kind: 'action'; input: FeedbackActionInput } | { kind: 'save'; input: FeedbackDraftInput }
    | { kind: 'delete'; expectedVersion: number }
    | { kind: 'link'; input: { targetType: 'requirement' | 'bug'; targetId: string; expectedVersion: number } }
    | { kind: 'unlink'; linkId: string; expectedVersion: number }
    | { kind: 'unbind'; attachmentId: string; expectedVersion: number }
    | { kind: 'bind'; input: { storageObjectId: string; moduleKey: FeedbackAttachmentModule; fileName: string; expectedVersion: number } };
export type FeedbackWriteAttempt = { key: string; request: FeedbackWriteInput };
const attemptKey = (userId: string, id: string) => `feedback-pending-write:${encodeURIComponent(userId)}:${encodeURIComponent(id)}`;

export function readFeedbackWriteAttempt(userId: string, id: string): FeedbackWriteAttempt | null {
    try {
        const parsed = JSON.parse(sessionStorage.getItem(attemptKey(userId, id)) ?? 'null') as FeedbackWriteAttempt | null;
        if (!parsed?.key || !parsed.request || !['action', 'save', 'link', 'unlink', 'bind', 'unbind', 'delete'].includes(parsed.request.kind)) return null;
        return parsed;
    } catch { return null; }
}
export function rememberFeedbackWriteAttempt(userId: string, id: string, attempt: FeedbackWriteAttempt | null): void {
    try {
        const key = attemptKey(userId, id);
        if (attempt) sessionStorage.setItem(key, JSON.stringify(attempt));
        else sessionStorage.removeItem(key);
    } catch { /* The mounted panel still retains the same operation for retry. */ }
}

export function feedbackWriteFailureStatus(error: unknown): number | undefined {
    if (!error || typeof error !== 'object') return undefined;
    const value = error as { status?: number; response?: { status?: number } };
    return value.response?.status ?? value.status;
}

export function feedbackWriteFailureCode(error: unknown): string {
    if (!error || typeof error !== 'object') return '';
    const value = error as { apiCode?: string; response?: { data?: { errorCode?: string; code?: unknown } } };
    const code = value.apiCode ?? value.response?.data?.errorCode ?? value.response?.data?.code;
    return typeof code === 'string' ? code : '';
}
