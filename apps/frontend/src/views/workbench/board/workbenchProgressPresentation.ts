import type { BoardCard } from '@/api/workbenchApi';

export function workbenchCardProgress(card: BoardCard) {
    if (card.status === 'completed') return undefined;
    if (card.kind !== 'bug') return card.taskProgress;
    const progress = card.bugProgress;
    return progress?.calculationState === 'REMOVED' ? undefined : progress;
}
