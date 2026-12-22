import { describe, expect, it } from 'vitest';
import type { WorkItem } from '@/types/requirementWorkflow';
import {
    buildRequirementReviewFlowNodes,
    filterWorkItemsForFlowSelection,
    getRequirementReviewFlowNodeId,
    getRequirementReviewTypeForFlowNodeId,
    mergeRequirementAndReviewWorkItems,
    resolveWorkItemFlowNodeId,
    shouldBlockPDReviewFlowTarget,
    REQUIREMENT_INFO_REVIEW,
    REQUIREMENT_QUALITY_REVIEW,
} from './requirementReviewFlow';

function reviewItem(
    id: string,
    reviewType: string,
    status: string,
    overrides: Partial<WorkItem> = {},
): WorkItem {
    return {
        id,
        requirementId: 'req-1',
        requirementNodeId: 'node-1',
        nodeTitle: '节点',
        workItemType: 'review',
        title: id,
        assigneeName: '用户',
        status,
        review: {
            reviewType,
            systemManaged: true,
            displayInFlow: true,
            flowPosition: 'AFTER_PARENT_NODE',
            blocksNextNode: reviewType === REQUIREMENT_INFO_REVIEW,
        },
        ...overrides,
    };
}

describe('buildRequirementReviewFlowNodes', () => {
    it('does not create placeholder nodes when the backend returns no review work items', () => {
        expect(buildRequirementReviewFlowNodes([])).toEqual([]);
    });

    it('aggregates multiple work items of the same review type into one active node', () => {
        const nodes = buildRequirementReviewFlowNodes([
            reviewItem('info-1', REQUIREMENT_INFO_REVIEW, 'completed'),
            reviewItem('info-2', REQUIREMENT_INFO_REVIEW, 'in_progress'),
        ]);

        expect(nodes).toEqual([expect.objectContaining({
            id: '__requirement_info_review__',
            anchorNodeCode: 'start_1',
            status: 'active',
        })]);
    });

    it('marks a review node done only when all matching work items are completed', () => {
        const nodes = buildRequirementReviewFlowNodes([
            reviewItem('quality-1', REQUIREMENT_QUALITY_REVIEW, 'completed'),
            reviewItem('quality-2', REQUIREMENT_QUALITY_REVIEW, 'completed'),
        ]);

        expect(nodes[0]).toEqual(expect.objectContaining({
            id: '__requirement_quality_review__',
            anchorNodeCode: 'research_1',
            status: 'done',
        }));
    });

    it('projects a completed review node back to active while its real anchor node is rolled back', () => {
        const items = [
            reviewItem('quality-1', REQUIREMENT_QUALITY_REVIEW, 'completed'),
            reviewItem('quality-2', REQUIREMENT_QUALITY_REVIEW, 'completed'),
        ];

        expect(buildRequirementReviewFlowNodes(items, { research_1: 'active' })[0])
            .toEqual(expect.objectContaining({ status: 'active' }));
        expect(buildRequirementReviewFlowNodes(items, { research_1: 'done' })[0])
            .toEqual(expect.objectContaining({ status: 'done' }));
    });

    it('keeps quality review done while an ordinary UI task leaves design active', () => {
        const items = [
            reviewItem('quality-1', REQUIREMENT_QUALITY_REVIEW, 'completed'),
            reviewItem('pd-design', REQUIREMENT_QUALITY_REVIEW, 'completed', {
                workItemType: 'requirement',
                nodeCode: 'research_1',
            }),
            reviewItem('ui-design', REQUIREMENT_QUALITY_REVIEW, 'pending', {
                workItemType: 'requirement',
                nodeCode: 'research_1',
            }),
        ];

        expect(buildRequirementReviewFlowNodes(items, { research_1: 'active' })[0])
            .toEqual(expect.objectContaining({ status: 'done' }));
    });

    it('ignores review work items explicitly hidden from the flow', () => {
        const hidden = reviewItem('info-1', REQUIREMENT_INFO_REVIEW, 'in_progress');
        hidden.review = { ...hidden.review!, displayInFlow: false };
        expect(buildRequirementReviewFlowNodes([hidden])).toEqual([]);
    });
});

describe('review flow selection', () => {
    it('maps each review type to its virtual flow node', () => {
        expect(getRequirementReviewFlowNodeId(REQUIREMENT_INFO_REVIEW)).toBe('__requirement_info_review__');
        expect(getRequirementReviewFlowNodeId(REQUIREMENT_QUALITY_REVIEW)).toBe('__requirement_quality_review__');
        expect(getRequirementReviewTypeForFlowNodeId('__requirement_info_review__')).toBe(REQUIREMENT_INFO_REVIEW);
    });

    it('restores a review task to its virtual review node instead of its ordinary parent node', () => {
        const review = reviewItem('review', REQUIREMENT_INFO_REVIEW, 'pending', {
            nodeCode: 'start_1',
        });
        const ordinary = reviewItem('ordinary', REQUIREMENT_INFO_REVIEW, 'pending', {
            workItemType: 'requirement',
            nodeCode: 'start_1',
        });

        expect(resolveWorkItemFlowNodeId(review)).toBe('__requirement_info_review__');
        expect(resolveWorkItemFlowNodeId(ordinary)).toBe('start_1');
    });

    it('keeps review work items out of an ordinary node even when they share its node code', () => {
        const ordinary = reviewItem('ordinary', REQUIREMENT_INFO_REVIEW, 'pending', {
            workItemType: 'requirement',
            nodeCode: 'start_1',
        });
        const review = reviewItem('review', REQUIREMENT_INFO_REVIEW, 'pending', {
            nodeCode: 'start_1',
        });

        expect(filterWorkItemsForFlowSelection([ordinary, review], 'start_1').map((item) => item.id))
            .toEqual(['ordinary']);
    });

    it('shows all work items matching the selected review type only', () => {
        const infoOne = reviewItem('info-1', REQUIREMENT_INFO_REVIEW, 'pending');
        const infoTwo = reviewItem('info-2', REQUIREMENT_INFO_REVIEW, 'in_progress');
        const quality = reviewItem('quality', REQUIREMENT_QUALITY_REVIEW, 'pending');
        const ordinary = reviewItem('ordinary', REQUIREMENT_INFO_REVIEW, 'pending', {
            workItemType: 'requirement',
        });

        expect(filterWorkItemsForFlowSelection(
            [infoOne, infoTwo, quality, ordinary],
            '__requirement_info_review__',
            REQUIREMENT_INFO_REVIEW,
        ).map((item) => item.id)).toEqual(['info-1', 'info-2']);
    });

    it('blocks only PD from opening solution design or quality review before information review completes', () => {
        expect(shouldBlockPDReviewFlowTarget(true, 'active', { nodeCode: 'research_1' })).toBe(true);
        expect(shouldBlockPDReviewFlowTarget(true, 'pending', {
            reviewType: REQUIREMENT_QUALITY_REVIEW,
        })).toBe(true);
        expect(shouldBlockPDReviewFlowTarget(false, 'active', { nodeCode: 'research_1' })).toBe(false);
        expect(shouldBlockPDReviewFlowTarget(true, 'done', { nodeCode: 'research_1' })).toBe(false);
        expect(shouldBlockPDReviewFlowTarget(true, undefined, { nodeCode: 'research_1' })).toBe(false);
        expect(shouldBlockPDReviewFlowTarget(true, 'active', { nodeCode: 'start_1' })).toBe(false);
    });
});

describe('mergeRequirementAndReviewWorkItems', () => {
    it('keeps planned-start ascending order and places unscheduled work items last', () => {
        const normal = reviewItem('normal', REQUIREMENT_INFO_REVIEW, 'pending', {
            workItemType: 'requirement',
            plannedStartAt: '2026-08-20',
        });
        const scheduledReview = reviewItem('review-scheduled', REQUIREMENT_INFO_REVIEW, 'pending', {
            plannedStartAt: '2026-08-18',
        });
        const unscheduledReview = reviewItem('review-unscheduled', REQUIREMENT_QUALITY_REVIEW, 'pending');

        expect(mergeRequirementAndReviewWorkItems(
            [normal],
            [scheduledReview, unscheduledReview],
        ).map((item) => item.id)).toEqual([
            'review-scheduled',
            'normal',
            'review-unscheduled',
        ]);
    });
});
