import type { CardLifecycleStatus, RequirementReviewType, WorkItem } from '@/types/requirementWorkflow';

export const REQUIREMENT_INFO_REVIEW = 'REQUIREMENT_INFO_REVIEW';
export const REQUIREMENT_QUALITY_REVIEW = 'REQUIREMENT_QUALITY_REVIEW';

export interface RequirementReviewFlowNode {
    id: string;
    reviewType: RequirementReviewType;
    title: string;
    anchorNodeCode: string;
    status: CardLifecycleStatus;
}

const REVIEW_FLOW_SPECS = [
    {
        reviewType: REQUIREMENT_INFO_REVIEW,
        id: '__requirement_info_review__',
        title: '需求信息审查',
        anchorNodeCode: 'start_1',
    },
    {
        reviewType: REQUIREMENT_QUALITY_REVIEW,
        id: '__requirement_quality_review__',
        title: '需求质量审查',
        anchorNodeCode: 'research_1',
    },
] as const;

export function getRequirementReviewFlowNodeId(
    reviewType: RequirementReviewType | undefined,
): string | undefined {
    if (!reviewType) return undefined;
    return REVIEW_FLOW_SPECS.find((spec) => spec.reviewType === reviewType)?.id;
}

export function getRequirementReviewTypeForFlowNodeId(
    nodeId: string | undefined,
): RequirementReviewType | undefined {
    if (!nodeId) return undefined;
    return REVIEW_FLOW_SPECS.find((spec) => spec.id === nodeId)?.reviewType;
}

export function resolveWorkItemFlowNodeId(item: WorkItem): string {
    if (isReviewWorkItem(item)) {
        const reviewNodeId = getRequirementReviewFlowNodeId(item.review?.reviewType);
        if (reviewNodeId) return reviewNodeId;
    }
    const extraCardId = item.extra?.cardId;
    return item.nodeCode?.trim()
        || (typeof extraCardId === 'string' ? extraCardId.trim() : '')
        || item.requirementNodeId?.trim()
        || '';
}

export function isReviewWorkItem(item: WorkItem): boolean {
    return item.workItemType.trim().toLowerCase() === 'review';
}

function resolveReviewNodeStatus(
    items: WorkItem[],
    anchorNodeStatus?: string,
    anchorHasIncompleteWorkItems = false,
): CardLifecycleStatus {
    if (items.some((item) => item.status === 'in_progress' || item.status === 'running')) {
        return 'active';
    }
    if (items.length > 0 && items.every((item) => item.status === 'completed' || item.status === 'done')) {
        // Review nodes are virtual flow projections. An active anchor with no
        // incomplete ordinary work items represents a rollback/reopen, so keep
        // the review execution intact but project the virtual node as active.
        // If UI or another ordinary task is simply unfinished, the completed
        // review stays done while the real anchor remains active.
        if (anchorNodeStatus?.trim().toLowerCase() === 'active' && !anchorHasIncompleteWorkItems) return 'active';
        return 'done';
    }
    return 'pending';
}

export function buildRequirementReviewFlowNodes(
    items: WorkItem[],
    anchorNodeStatuses: Readonly<Record<string, string | undefined>> = {},
): RequirementReviewFlowNode[] {
    return REVIEW_FLOW_SPECS.flatMap((spec) => {
        const matchingItems = items.filter((item) => (
            isReviewWorkItem(item)
            && item.review?.displayInFlow !== false
            && item.review?.reviewType === spec.reviewType
        ));
        if (matchingItems.length === 0) return [];
        const anchorHasIncompleteWorkItems = items.some((item) => (
            !isReviewWorkItem(item)
            && resolveWorkItemFlowNodeId(item) === spec.anchorNodeCode
            && item.status !== 'completed'
            && item.status !== 'done'
        ));
        return [{
            ...spec,
            status: resolveReviewNodeStatus(
                matchingItems,
                anchorNodeStatuses[spec.anchorNodeCode],
                anchorHasIncompleteWorkItems,
            ),
        }];
    });
}

export function shouldBlockPDReviewFlowTarget(
    isCurrentUserPD: boolean,
    informationReviewStatus: CardLifecycleStatus | undefined,
    target: {
        nodeCode?: string;
        reviewType?: RequirementReviewType;
    },
): boolean {
    if (!isCurrentUserPD) return false;
    if (!informationReviewStatus || informationReviewStatus === 'done') return false;

    return target.nodeCode?.trim().toLowerCase() === 'research_1'
        || target.reviewType === REQUIREMENT_QUALITY_REVIEW;
}

export function filterWorkItemsForFlowSelection(
    items: WorkItem[],
    selectedCardId?: string,
    selectedReviewType?: RequirementReviewType,
): WorkItem[] {
    if (selectedReviewType) {
        return items.filter((item) => (
            isReviewWorkItem(item)
            && item.review?.reviewType === selectedReviewType
        ));
    }
    if (!selectedCardId) return [];
    return items.filter((item) => (
        !isReviewWorkItem(item)
        && (
            item.nodeCode === selectedCardId
            || item.requirementNodeId === selectedCardId
            || item.extra?.cardId === selectedCardId
        )
    ));
}

function plannedStartTimestamp(item: WorkItem): number | null {
    const value = item.plannedStartAt;
    if (value == null || value === '') return null;
    if (typeof value === 'number') return value > 9_999_999_999 ? value : value * 1000;
    if (/^\d+$/.test(value)) {
        const numeric = Number(value);
        return numeric > 9_999_999_999 ? numeric : numeric * 1000;
    }
    const timestamp = new Date(value).getTime();
    return Number.isNaN(timestamp) ? null : timestamp;
}

/** Merge two server-sorted lists while preserving the task panel's planned-start ascending order. */
export function mergeRequirementAndReviewWorkItems(
    requirementItems: WorkItem[],
    reviewItems: WorkItem[],
): WorkItem[] {
    return [...requirementItems, ...reviewItems]
        .map((item, index) => ({ item, index, plannedStartAt: plannedStartTimestamp(item) }))
        .sort((left, right) => {
            if (left.plannedStartAt == null && right.plannedStartAt == null) return left.index - right.index;
            if (left.plannedStartAt == null) return 1;
            if (right.plannedStartAt == null) return -1;
            return left.plannedStartAt - right.plannedStartAt || left.index - right.index;
        })
        .map(({ item }) => item);
}
