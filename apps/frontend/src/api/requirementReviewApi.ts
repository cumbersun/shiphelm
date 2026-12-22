import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { request } from '@/utils/request';
import { scheduleActivityTimelineRefresh } from '@/api/activityApi';
import { invalidateRequirementCollectionQueries } from './requirementApi';

export type RequirementReviewPriority = 'P0' | 'P1' | 'P2' | 'P3';
export type RequirementReviewComplexity = 'L1' | 'L2' | 'L3' | 'L4';
export type RequirementReviewClientType = 'web' | 'APP' | 'H5' | 'BE';

export interface RequirementInfoReviewValues {
    title: string;
    description: string;
    priority: RequirementReviewPriority | string;
    complexity: RequirementReviewComplexity | string;
    requirementType: string;
    clientTypes: string[];
    sites: string[];
    projectId: string;
    iterationId: string;
    initiatingBusinessId: string;
    leadBusinessId: string;
    collaborationBusinessIds: string[];
    actualProposer: string;
    followerUserIds: string[];
    relatedVersionsText: string;
    feedbackTicketsText: string;
    internalRelatedRequirementsText: string;
    externalRelatedRequirementsText: string;
    testCaseSetsText: string;
    testPlansText: string;
}

export interface RequirementReviewNamedValue {
    id: string;
    name: string;
}

export interface RequirementInfoReviewContextFields {
    project: RequirementReviewNamedValue | null;
    iteration: RequirementReviewNamedValue | null;
    initiatingBusiness: RequirementReviewNamedValue | null;
    leadBusiness: RequirementReviewNamedValue | null;
    proposer: RequirementReviewNamedValue | null;
    owner: RequirementReviewNamedValue | null;
    businessLines: RequirementReviewNamedValue[];
    followers: RequirementReviewNamedValue[];
    versions: RequirementReviewNamedValue[];
    relatedRequirements: RequirementReviewNamedValue[];
    feedbackTickets: RequirementReviewNamedValue[];
    testCaseSets: RequirementReviewNamedValue[];
    testPlans: RequirementReviewNamedValue[];
}

export interface RequirementInfoReviewSourceSnapshot {
    editableFields: RequirementInfoReviewValues;
    contextFields: RequirementInfoReviewContextFields;
    capturedAt: string;
}

export interface RequirementInfoReviewAISuggestion {
    values: Pick<
        RequirementInfoReviewValues,
        'title' | 'description' | 'priority' | 'complexity' | 'requirementType' | 'clientTypes'
    >;
    reasons: Record<string, string>;
    signals: string[];
}

export interface RequirementInfoReviewConfirmation {
    confirmedValues: RequirementInfoReviewValues;
    confirmedBy: {
        userId: string;
        userName: string;
    };
    confirmedAt: string;
}

export interface RequirementInfoReviewError {
    code: string;
    message: string;
    retryable: boolean;
}

export interface RequirementInfoReviewCurrentRound {
    requirementId?: string;
    roundId: string;
    roundNo: number;
    status: string;
    manualFallback: boolean;
    manualReview?: boolean;
    currentAttemptNo?: number;
    attempts?: Array<{
        attemptNo: number;
        status: string;
        startedAt: string | null;
    }>;
}

export type RequirementInfoReviewContent = Pick<RequirementInfoReviewValues, 'title' | 'description'>;

export interface RequirementInfoReviewFields {
    requirementType: string | null;
    complexity: string | null;
    clientTypes: string[] | null;
}

export interface RequirementInfoReviewDetail {
    latestInfoFields?: RequirementInfoReviewFields;
    latestContent?: RequirementInfoReviewContent;
    latestSites?: string[];
    workItemId: string;
    reviewType: string;
    taskStatus: string;
    reviewStatus: string;
    aiStatus: string;
    currentRound: RequirementInfoReviewCurrentRound | null;
    sourceSnapshot: RequirementInfoReviewSourceSnapshot | null;
    aiSuggestion: RequirementInfoReviewAISuggestion | null;
    confirmation: RequirementInfoReviewConfirmation | null;
    error: RequirementInfoReviewError | null;
    optimisticAttemptStartedAt?: string | null;
    permissions: {
        canRetry: boolean;
        canConfirm: boolean;
    };
}

export interface ConfirmRequirementInfoReviewInput {
    expectedContent?: RequirementInfoReviewContent;
    expectedSites?: string[];
    expectedInfoFields?: RequirementInfoReviewFields;
    roundId: string;
    values: RequirementInfoReviewValues;
}

function shouldPollRequirementInfoReview(detail: RequirementInfoReviewDetail | undefined): boolean {
    if (!detail) return false;
    return ['pending', 'queued', 'running'].includes(detail.aiStatus)
        || ['running', 'confirming'].includes(detail.reviewStatus);
}

export function requirementInfoReviewQueryKey(workItemId: string) {
    return ['requirement-info-review', workItemId] as const;
}

export function useRequirementInfoReviewQuery(workItemId: string, enabled = true, requirementId?: string) {
    return useQuery({
        queryKey: requirementInfoReviewQueryKey(workItemId),
        meta: { requirementId },
        refetchOnMount: 'always',
        queryFn: async ({ signal }) => {
            const { data } = await request.get<RequirementInfoReviewDetail>(
                `/api/review-work-items/${encodeURIComponent(workItemId)}`,
                { skipErrorToast: true, signal },
            );
            return data;
        },
        enabled: Boolean(workItemId) && enabled,
        refetchInterval: (query) => (
            shouldPollRequirementInfoReview(query.state.data) ? 3000 : false
        ),
    });
}

export function useRetryRequirementInfoReviewMutation(workItemId: string) {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async (roundId?: string) => {
            const { data } = await request.post(
                `/api/review-work-items/${encodeURIComponent(workItemId)}/retry`,
                roundId ? { roundId } : {},
                { skipErrorToast: true },
            );
            return data;
        },
        onMutate: async () => {
            const queryKey = requirementInfoReviewQueryKey(workItemId);
            await queryClient.cancelQueries({ queryKey });
            const previousDetail = queryClient.getQueryData<RequirementInfoReviewDetail>(queryKey);
            if (previousDetail) {
                queryClient.setQueryData<RequirementInfoReviewDetail>(queryKey, {
                    ...previousDetail,
                    reviewStatus: 'running',
                    aiStatus: 'queued',
                    error: null,
                    optimisticAttemptStartedAt: new Date().toISOString(),
                    permissions: {
                        ...previousDetail.permissions,
                        canRetry: false,
                        canConfirm: false,
                    },
                });
            }
            return { previousDetail };
        },
        onError: async (_error, _roundId, context) => {
            const queryKey = requirementInfoReviewQueryKey(workItemId);
            if (context?.previousDetail) {
                queryClient.setQueryData<RequirementInfoReviewDetail>(queryKey, context.previousDetail);
            }
            await queryClient.invalidateQueries({ queryKey });
        },
    });
}

export function useConfirmRequirementInfoReviewMutation(workItemId: string, requirementId: string) {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async (input: ConfirmRequirementInfoReviewInput) => {
            const { data } = await request.post<RequirementInfoReviewConfirmation>(
                `/api/review-work-items/${encodeURIComponent(workItemId)}/confirm`,
                input,
                { skipErrorToast: true },
            );
            return data;
        },
        onSuccess: async () => {
            invalidateRequirementCollectionQueries(queryClient);
            scheduleActivityTimelineRefresh(queryClient, 'requirement', requirementId);
            await Promise.all([
                queryClient.invalidateQueries({ queryKey: requirementInfoReviewQueryKey(workItemId) }),
                queryClient.invalidateQueries({ queryKey: ['work-item', workItemId] }),
                queryClient.invalidateQueries({ queryKey: ['work-items'] }),
                queryClient.invalidateQueries({ queryKey: ['requirement', requirementId] }),
            ]);
        },
    });
}
