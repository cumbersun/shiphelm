// Keep unresolved creates across drawer remounts in the same browser session.
// This is request metadata; it never becomes part of the requirement form/body.
export function feedbackRequirementAttemptScope(actorId: string, feedbackId: string) {
    return `aicp.feedback-requirement-attempt.v1.${encodeURIComponent(actorId)}.${encodeURIComponent(feedbackId)}`;
}

export function readFeedbackRequirementAttempts(scope: string): Record<string, string> {
    try {
        const stored: unknown = JSON.parse(window.sessionStorage.getItem(scope) ?? '{}');
        if (!stored || typeof stored !== 'object' || Array.isArray(stored)) return {};
        return Object.fromEntries(Object.entries(stored).filter(([, key]) => (
            typeof key === 'string' && /^[0-9a-f-]{36}$/i.test(key)
        )));
    } catch {
        return {};
    }
}

export function writeFeedbackRequirementAttempts(scope: string, attempts: Record<string, string>) {
    try {
        if (Object.keys(attempts).length) window.sessionStorage.setItem(scope, JSON.stringify(attempts));
        else window.sessionStorage.removeItem(scope);
    } catch {
        // The mutation hook retains a fallback for this mounted form.
    }
}
