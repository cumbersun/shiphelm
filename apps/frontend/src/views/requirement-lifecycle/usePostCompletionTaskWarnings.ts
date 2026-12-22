import { useMemo } from 'react';
import { useQueries } from '@tanstack/react-query';
import { fetchCardDetail } from '@/api/requirementApi';
import type { WorkItem, WorkflowCardState } from '@/types/requirementWorkflow';
import { resolveSelectedRequirementNodeId } from './taskManagementDraft';

function timestamp(value: string | number | null | undefined): number | null {
    if (value == null || value === '') return null;
    const numeric = Number(value);
    const time = Number.isFinite(numeric)
        ? numeric < 1e12 ? numeric * 1000 : numeric
        : Date.parse(String(value));
    return Number.isFinite(time) && time > 0 ? time : null;
}

/** Derives a display hint from existing node details; never changes node lifecycle state. */
export function usePostCompletionTaskWarnings(
    requirementId: string | undefined,
    cards: Record<string, WorkflowCardState>,
    items: WorkItem[],
): Record<string, WorkflowCardState> {
    const candidates = useMemo(() => {
        if (!requirementId) return [];
        const unfinishedByNode = new Map<string, WorkItem[]>();
        for (const item of items) {
            if (item.requirementId !== requirementId || item.workItemType !== 'requirement'
                || (item.status !== 'pending' && item.status !== 'in_progress')) continue;
            const tasks = unfinishedByNode.get(item.requirementNodeId) ?? [];
            tasks.push(item);
            unfinishedByNode.set(item.requirementNodeId, tasks);
        }
        return Object.entries(cards).flatMap(([key, card]) => {
            const nodeId = resolveSelectedRequirementNodeId(card);
            const tasks = unfinishedByNode.get(nodeId);
            return card.status === 'done' && !card.isReview && tasks?.length
                ? [{ key, nodeId, cardId: card.nodeCode || card.cardId || key, tasks }]
                : [];
        });
    }, [requirementId, cards, items]);
    const details = useQueries({
        queries: candidates.map(({ cardId }) => ({
            queryKey: ['requirement', requirementId, 'card', cardId],
            queryFn: () => fetchCardDetail(requirementId!, cardId, { skipErrorToast: true }),
            retry: false,
        })),
    });
    const marked = new Set<string>();
    candidates.forEach((candidate, index) => {
        // Selecting a node refetches this shared query. Keep its last confirmed data
        // during background refreshes (including failures), until new data replaces it.
        const detail = details[index].data;
        if (!detail || detail.id !== candidate.nodeId
            || detail.requirementId !== requirementId || detail.status !== 'done') return;
        const completedAt = timestamp(detail.completedAt);
        if (completedAt !== null && candidate.tasks.some((task) => {
            const createdAt = timestamp(task.createdAt);
            return createdAt !== null && createdAt > completedAt;
        })) marked.add(candidate.key);
    });
    return Object.fromEntries(Object.entries(cards).map(([key, card]) => [
        key, { ...card, hasPostCompletionTasks: marked.has(key) },
    ]));
}
