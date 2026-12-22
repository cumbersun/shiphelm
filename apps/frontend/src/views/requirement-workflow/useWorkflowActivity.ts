import { useEffect, useMemo, useState } from 'react';
import { useQueries } from '@tanstack/react-query';
import { conversationAPI, get, type Conversation } from '../local-conversation/api';
import type { HistoryPage } from '../local-conversation/session';
import { createActivitySnapshotReader, summarizeStepActivity, type ActivitySnapshot, type WorkflowActivity } from './workflowActivity';
import { useWorkflowUnread } from './useWorkflowUnread';

export function useWorkflowActivity(rows: Conversation[], scope: string, listSynchronized: boolean, listUpdatedAt = Date.now(), viewedStepId?: string) {
    const [online, setOnline] = useState(() => navigator.onLine);
    const [now, setNow] = useState(Date.now);
    const [connectionEpoch, setConnectionEpoch] = useState(0);
    useEffect(() => {
        const update = () => { setOnline(navigator.onLine); setNow(Date.now()); if (navigator.onLine) setConnectionEpoch(Date.now()); };
        window.addEventListener('online', update);
        window.addEventListener('offline', update);
        const timer = window.setInterval(() => setNow(Date.now()), 1000);
        return () => { window.clearInterval(timer); window.removeEventListener('online', update); window.removeEventListener('offline', update); };
    }, []);
    const active = rows.filter(row => row.status === 'active');
    const readers = useMemo(() => new Map<string, ReturnType<typeof createActivitySnapshotReader>>(), [scope]);
    for (const id of readers.keys()) if (!active.some(row => row.id === id)) readers.delete(id);
    const queries = useQueries({ queries: active.map(row => {
        if (!readers.has(row.id)) readers.set(row.id, createActivitySnapshotReader({ sync: conversationAPI.sync!, history: id => get<HistoryPage>(`/conversations/${id}/history?limit=1`), events: conversationAPI.events }));
        const read = readers.get(row.id)!;
        return {
            queryKey: ['workflow-conversation-activity', scope, row.id, row.updated_at, row.pending_count, connectionEpoch],
            queryFn: () => read(row.id),
            enabled: online && listSynchronized,
            // Settled conversations refresh only when the task list reports a change.
            refetchInterval: (query: { state: { data?: ActivitySnapshot } }) => row.pending_count || !query.state.data || ['running', 'approval', 'queued', 'unknown'].includes(query.state.data.state) ? 3000 : false,
            retry: false,
            staleTime: Infinity,
        };
    }) });
    const states: Record<string, WorkflowActivity> = {};
    active.forEach((row, index) => {
        const query = queries[index];
        const unsettled = !!row.pending_count || ['running', 'approval', 'queued', 'unknown'].includes(query.data?.state ?? 'unknown');
        const stale = unsettled && now - query.dataUpdatedAt > 10000;
        states[row.id] = query.isError || !query.dataUpdatedAt || stale ? 'unknown' : query.data?.state ?? 'unknown';
    });
    const unread = useWorkflowUnread(scope, active.flatMap((row, index) => {
        const query = queries[index];
        return row.workflow_step_id && query.data && !query.isError ? [{ conversationId: row.id, stepId: row.workflow_step_id, result: query.data.result }] : [];
    }), viewedStepId);
    return (stepId: string) => ({ ...summarizeStepActivity(rows.filter(row => row.workflow_step_id === stepId), states, online && listSynchronized && now - listUpdatedAt <= 10000), unread: unread(stepId) });
}
