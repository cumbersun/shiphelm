import { useEffect, useMemo, useState } from 'react';

interface Result { conversationId: string; stepId: string; result: string }
interface ReadState { results: Record<string, string>; unread: Record<string, boolean> }
const empty = (): ReadState => ({ results: {}, unread: {} });

export function advanceResultReads(previous: ReadState, results: Result[], viewedStepId?: string): ReadState {
    const next = { results: { ...previous.results }, unread: { ...previous.unread } };
    for (const item of results) {
        const known = next.results[item.conversationId];
        // First observation establishes a baseline, not a historical notification.
        if (known === undefined || item.result > known) {
            next.results[item.conversationId] = item.result;
            if (known !== undefined && item.result) next.unread[item.stepId] = true;
        }
    }
    if (viewedStepId) delete next.unread[viewedStepId];
    return next;
}

export function useWorkflowUnread(scope: string, results: Result[], viewedStepId?: string) {
    const key = `workflow-result-reads:v1:${scope}`;
    const store = useMemo(() => {
        let state = empty();
        try {
            const saved = JSON.parse(localStorage.getItem(key) ?? 'null');
            if (saved?.results && saved?.unread && typeof saved.results === 'object' && typeof saved.unread === 'object') state = saved;
        } catch { /* Storage can be unavailable; in-memory read tracking still works. */ }
        return { state };
    }, [key]);
    const [, render] = useState(0);
    const signature = JSON.stringify(results);
    useEffect(() => {
        const next = advanceResultReads(store.state, JSON.parse(signature), viewedStepId);
        if (JSON.stringify(next) === JSON.stringify(store.state)) return;
        store.state = next;
        try { localStorage.setItem(key, JSON.stringify(next)); } catch { /* In-memory fallback. */ }
        render(value => value + 1);
    }, [key, store, signature, viewedStepId]);
    return (stepId: string) => stepId !== viewedStepId && !!store.state.unread[stepId];
}
