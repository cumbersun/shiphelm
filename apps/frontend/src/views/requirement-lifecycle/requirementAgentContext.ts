import type {
    AgentContextMember,
    AgentContextNode,
    PageEntity,
} from '@/api/codriveAgentTypes';
import type { Requirement, WorkflowCardState } from '@/types/requirementWorkflow';
import { buildAgentRoleSnapshot } from '../codrive-agent/context/agentRoleSnapshot';

export interface RequirementAgentNodeContext {
    currentNode?: AgentContextNode;
    nodes: AgentContextNode[];
}

export interface RequirementAgentEntityInput {
    requirementId: string;
    title: string;
    updatedAt: Requirement['updatedAt'];
    spaceId?: string | null;
    currentUserRole?: string;
    currentUserRoles?: readonly string[];
    phases: Requirement['phases'];
    members: AgentContextMember[];
    focusedNodeId?: string | null;
}

function normalizeAgentNode(card: WorkflowCardState): AgentContextNode {
    return {
        id: card.requirementNodeId ?? card.nodeId ?? card.id ?? card.cardId,
        node_code: card.nodeCode ?? card.cardId ?? card.id,
        title: card.title,
        status: card.status,
        category: card.series,
        assignee_user_id: card.assigneeUserId,
        participant_user_ids: card.participantUserIds,
    };
}

function numericOrder(value: number | undefined): number {
    return typeof value === 'number' && Number.isFinite(value)
        ? value
        : Number.MAX_SAFE_INTEGER;
}

function matchesNodeId(card: WorkflowCardState, nodeId: string): boolean {
    return [
        card.requirementNodeId,
        card.nodeId,
        card.id,
        card.cardId,
        card.nodeCode,
    ].some((value) => String(value ?? '').trim() === nodeId);
}

export function buildRequirementAgentNodeContext(
    phases: Requirement['phases'],
    focusedNodeId?: string | null,
): RequirementAgentNodeContext {
    const cards = [...(phases ?? [])]
        .sort((left, right) => numericOrder(left.phaseOrder) - numericOrder(right.phaseOrder))
        .flatMap((phase) => [...(phase.cards ?? [])]
            .sort((left, right) => numericOrder(left.sortOrder) - numericOrder(right.sortOrder)));
    const normalizedFocusedNodeId = focusedNodeId?.trim() ?? '';
    const currentCard = (normalizedFocusedNodeId
        ? cards.find((card) => matchesNodeId(card, normalizedFocusedNodeId))
        : undefined)
        ?? cards.find((card) => card.status === 'active')
        ?? cards.find((card) => card.status !== 'done' && card.status !== 'skipped');

    return {
        ...(currentCard ? { currentNode: normalizeAgentNode(currentCard) } : {}),
        nodes: cards.map(normalizeAgentNode),
    };
}

export function buildRequirementAgentEntity(
    input: RequirementAgentEntityInput,
): PageEntity {
    const { currentNode, nodes } = buildRequirementAgentNodeContext(
        input.phases,
        input.focusedNodeId,
    );
    const spaceId = input.spaceId?.trim();
    const platformRoleSnapshot = buildAgentRoleSnapshot(input.currentUserRoles);

    return {
        type: 'requirement_detail',
        id: input.requirementId,
        ...(spaceId ? { space_id: spaceId } : {}),
        title: input.title,
        version: String(input.updatedAt ?? ''),
        current_user_role: input.currentUserRole,
        ...(platformRoleSnapshot.current_user_roles
            ? { current_user_roles: platformRoleSnapshot.current_user_roles }
            : {}),
        ...(currentNode ? { current_node: currentNode } : {}),
        nodes,
        members: input.members,
    };
}
