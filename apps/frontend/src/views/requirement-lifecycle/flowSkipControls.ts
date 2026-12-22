import type { WorkItem, WorkflowCardState } from '@/types/requirementWorkflow';

export type FlowSkipCardStatus = 'pending' | 'active' | 'done' | 'skipped' | string;

export type FlowSkipCardState = {
    canSkip?: boolean;
    status?: FlowSkipCardStatus;
};

export type FlowSkipPhaseCard = {
    id: string;
    title: string;
};

export type FlowSkipControlCard = {
    id: string;
    title: string;
    status: FlowSkipCardStatus;
};

type FlowSkipPhase<TCard extends FlowSkipPhaseCard> = readonly [
    string,
    {
        cards: readonly TCard[];
        [key: string]: unknown;
    },
];

export function collectSkippableFlowCards<TCard extends FlowSkipPhaseCard>(
    phases: readonly FlowSkipPhase<TCard>[],
    cardStates: Record<string, FlowSkipCardState> | undefined,
): FlowSkipControlCard[] {
    if (!cardStates) return [];
    return phases.flatMap(([, phase]) =>
        phase.cards
            .filter((card) => cardStates[card.id]?.canSkip === true)
            .map((card) => ({
                id: card.id,
                title: card.title,
                status: cardStates[card.id]?.status ?? 'pending',
            })),
    );
}

export function filterSkippedFlowCards<TPhase extends FlowSkipPhase<FlowSkipPhaseCard>>(
    phases: readonly TPhase[],
    cardStates: Record<string, FlowSkipCardState> | undefined,
    groupSkippedCardIds?: readonly string[],
): TPhase[] {
    if (!cardStates) return [...phases];
    return phases
        .map(([name, phase]) => [
            name,
            {
                ...phase,
                cards: phase.cards.filter((card) => !groupSkippedCardIds?.includes(card.id)
                    && !(cardStates[card.id]?.canSkip && cardStates[card.id]?.status === 'skipped')),
            },
        ] as unknown as TPhase)
        .filter(([, phase]) => phase.cards.length > 0);
}

export function filterSkippedStageTasks<T extends Pick<WorkItem, 'requirementNodeId' | 'nodeCode' | 'extra'>>(
    items: readonly T[],
    cards: Record<string, Pick<WorkflowCardState, 'id' | 'cardId' | 'nodeCode' | 'nodeId' | 'requirementNodeId' | 'status'>> | undefined,
    hiddenCardIds: readonly string[] = [],
): T[] {
    const groupHidden = new Set(hiddenCardIds);
    const hiddenByIdentity = new Map<string, boolean>(hiddenCardIds.map(id => [id, true]));
    for (const [key, card] of Object.entries(cards ?? {})) {
        const identities = [key, card.id, card.cardId, card.nodeCode, card.nodeId, card.requirementNodeId];
        const hidden = card.status === 'skipped' || identities.some(id => Boolean(id && groupHidden.has(id)));
        for (const id of identities) {
            if (id) hiddenByIdentity.set(id, hidden);
        }
    }
    return items.filter(item => {
        const cardId = item.extra?.cardId;
        const hidden = hiddenByIdentity.get(item.requirementNodeId?.trim() ?? '')
            ?? hiddenByIdentity.get(item.nodeCode?.trim() ?? '')
            ?? (typeof cardId === 'string' ? hiddenByIdentity.get(cardId.trim()) : undefined);
        return !hidden;
    });
}
