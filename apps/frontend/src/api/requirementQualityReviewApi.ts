import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { request } from '@/utils/request';

export type QualityReviewStatus =
    | 'waiting_source'
    | 'waiting_ai'
    | 'pending_actions'
    | 'passed'
    | 'failed'
    | 'invalidated'
    | 'deleted';
export type QualityFindingStatus = 'pending' | 'confirmed' | 'not_applicable' | 'withdrawn_false_positive';
export type QualityWriteMode = 'structured_patch' | 'manual_decision' | 'no_write';
export type QualityPatchAction = 'replace' | 'insert_before' | 'insert_after' | 'delete';

export interface QualityArtifactRef {
    artifactId: string;
    storageObjectId?: string;
    checksum: string;
    contentHash?: string;
    format: string;
    mimeType?: string;
    fileName: string;
    sizeBytes?: number;
}

export interface QualityLocation {
    kind: 'exact' | 'section' | 'insert_after';
    headingPath: string[];
    blockId: string | null;
    lineStart: number | null;
    lineEnd: number | null;
    quote: string | null;
    occurrence: number | null;
    confidence: 'high' | 'medium' | 'low';
}

export interface QualityPatchChange {
    changeId: string;
    action: QualityPatchAction;
    locationIndex: number;
    expectedTargetText: string;
    newContent: string | null;
    contentFormat: string;
    changeSummary: string;
}

export interface QualityManualItem {
    itemId: string;
    instruction: string;
    locationIndex: number;
}

export interface QualityRebasedLocation {
    locationIndex: number;
    location: QualityLocation;
}

export interface QualityLocationOverrideInput {
    findingId: string;
    locations: QualityRebasedLocation[];
}

export interface QualityWorkingLocationOverride extends QualityLocationOverrideInput {
    roundId: string;
    artifactId: string;
    checksum: string;
    updatedAt: string;
}

export interface QualityFinding {
    id: string;
    title: string;
    severity: 'veto' | 'block_development' | 'improvement';
    deduction: number;
    role: string;
    standards: Array<{ section: string; label: string }>;
    tags: string[];
    status: QualityFindingStatus;
    statusNote: string | null;
    locationLabel: string;
    locations: QualityLocation[];
    excerpt: string;
    suggestion: string;
    rationale: string;
    writePlan: {
        planId: string;
        mode: QualityWriteMode;
        riskLevel: string;
        reason: string;
        sourceGuard: {
            snapshotId: string | null;
            contentHash: string | null;
            sourceVersion: string | null;
        };
        manualItems?: QualityManualItem[] | null;
        changes: QualityPatchChange[];
    };
}

export interface QualityAIResult {
    schemaVersion: string;
    reviewState: 'completed' | 'insufficient_material' | 'awaiting_classification';
    meta: {
        taskId: string;
        roundNo: number;
        reviewedAt: string;
        skillVersion: string;
        standardVersion: string;
        environment: string;
        owner: string | null;
    };
    source: {
        sourceId: string;
        title: string;
        sourceType: string;
        objType?: string | null;
        sourceUrl: string | null;
        sourceVersion: string | null;
        snapshotId: string | null;
        contentHash: string | null;
    };
    classification: {
        documentShape: string;
        complexity: string | null;
        requirementTypes: string[];
        scopeSummary: string | null;
    };
    score: null | {
        total: number;
        percentage: number;
        passThreshold: number;
        perspectives: { PD: number; RD: number; QC: number; COMPLIANCE: number | null };
        conclusion: string;
        reviewable: boolean;
        counts: {
            confirmed: number;
            notApplicable: number;
            pending: number;
            withdrawnFalsePositive: number;
            total: number;
        };
        failureReasons: string[];
    };
    findings: QualityFinding[];
    messages: string[];
}

export interface QualityResolution {
    resolutionId: string;
    findingId: string;
    action: 'applied' | 'not_applicable';
    reason?: string;
    changes: QualityPatchChange[] | null;
    artifact?: QualityArtifactRef;
    actorId: string;
    createdAt: string;
}

export interface QualityRoundSummary {
    roundId: string;
    roundNo: number;
    reviewState: string;
    percentage: number | null;
    reviewable: boolean;
    passed: boolean;
    createdAt: string;
}
export interface QualityLarkContext {
    objType: string;
    sourceUrl: string;
    documentId: string;
    locateUrl?: string;
    embeddable: boolean;
    writeSupported: boolean;
}

export interface QualityLarkAuthStatus {
    configured: boolean;
    authorized: boolean;
    objType: string;
    documentId: string;
    sourceUrl: string;
    expiresAt: string | null;
}

export interface QualityReviewCandidate {
    artifactId: string;
    title: string;
    fileName: string;
    kind: 'md' | 'link' | string;
    format: string;
    category: string;
}

export interface QualityReviewDetail {
    collaborationWorkItemId?: string;
    workItemId: string;
    reviewType: 'REQUIREMENT_QUALITY_REVIEW';
    taskStatus: string;
    sourceWorkItem: {
        workItemId: string;
        title: string;
        assigneeUserId: string;
        status: string;
        completionVersion: string;
    };
    unitId: string;
    status: QualityReviewStatus;
    autoPassReason?: string;
    cycleId: string;
    cycleNo: number;
    currentRoundId: string;
    currentRoundNo: number;
    currentAttemptStartedAt: string | null;
    sourceArtifact: QualityArtifactRef | null;
    workingArtifact: QualityArtifactRef | null;
    availableArtifacts: QualityArtifactRef[];
    workingLocationOverrides: QualityWorkingLocationOverride[];
    review: QualityAIResult | null;
    resolutions: QualityResolution[];
    roundSummaries: QualityRoundSummary[];
    needsArtifactSelection?: boolean;
    candidates?: QualityReviewCandidate[];
    error: null | { code: string; message: string; retryable: boolean };
    manualPass: boolean;
    manualPassReason: string;
    manualPassedBy: null | { userId: string; userName: string };
    manualPassedAt: string | null;
    lark: QualityLarkContext | null;
    permissions: {
        canApplyStructured: boolean;
        canEditManual: boolean;
        canMarkNotApplicable: boolean;
        canConfirmAll: boolean;
        canRetry: boolean;
        canConfirmFailure: boolean;
        canConfirmExternalEdit?: boolean;
        canStartArtifactSelection?: boolean;
        larkWriteAuthorized?: boolean;
        canReselect: boolean;
    };
    createdAt: string;
    updatedAt: string;
}


export interface QualityMutationGuard {
    cycleId: string;
    roundId: string;
    expectedArtifactId: string;
    expectedChecksum: string;
}

export interface QualityReselectInput extends QualityMutationGuard { artifactId: string; }

export function useReselectQualityReviewMutation(workItemId: string) {
    return useQualityReviewMutation<QualityReselectInput, QualityReviewDetail>(workItemId, async (input) => {
        const { data } = await request.post<QualityReviewDetail>(
            `/api/quality-review-work-items/${encodeURIComponent(workItemId)}/reselect`, input,
            { skipErrorToast: true },
        );
        return data;
    });
}

export interface ConfirmQualityFailureGuard {
    cycleId: string;
    roundId: string;
}

export interface QualityRoundDetail {
    round: {
        roundId: string;
        unitId: string;
        cycleId: string;
        roundNo: number;
        artifact: QualityArtifactRef;
        aiResult: QualityAIResult;
        resolutions: QualityResolution[];
        createdAt: string;
    };
    preview: string;
}

export const requirementQualityReviewQueryKey = (workItemId: string) => ['requirement-quality-review', workItemId] as const;

export async function fetchRequirementQualityReview(workItemId: string): Promise<QualityReviewDetail> {
    const { data } = await request.get<QualityReviewDetail>(
        `/api/quality-review-work-items/${encodeURIComponent(workItemId)}`,
        { skipErrorToast: true },
    );
    return data;
}

export async function startRequirementQualityReview(workItemId: string, artifactId: string): Promise<QualityReviewDetail> {
    const { data } = await request.post<QualityReviewDetail>(
        `/api/quality-review-work-items/${encodeURIComponent(workItemId)}/start`,
        { artifactId },
        { skipErrorToast: true },
    );
    return data;
}

function shouldPollQualityReview(detail: QualityReviewDetail | undefined): boolean {
    if (!detail) return false;
    return detail.status === 'waiting_ai'
        || (detail.status === 'passed' && detail.taskStatus !== 'completed');
}

export function useRequirementQualityReviewQuery(workItemId: string, enabled = true) {
    return useQuery({
        queryKey: requirementQualityReviewQueryKey(workItemId),
        queryFn: () => fetchRequirementQualityReview(workItemId),
        enabled: enabled && Boolean(workItemId),
        refetchInterval: (query) => (
            shouldPollQualityReview(query.state.data) ? 15_000 : false
        ),
    });
}

export function useQualityRoundQuery(workItemId: string, roundId: string, enabled: boolean) {
    return useQuery({
        queryKey: [...requirementQualityReviewQueryKey(workItemId), 'round', roundId],
        queryFn: async () => {
            const { data } = await request.get<QualityRoundDetail>(
                `/api/quality-review-work-items/${encodeURIComponent(workItemId)}/rounds/${encodeURIComponent(roundId)}`,
                { skipErrorToast: true },
            );
            return data;
        },
        enabled: enabled && Boolean(workItemId) && Boolean(roundId),
        staleTime: Number.POSITIVE_INFINITY,
    });
}

function useQualityReviewMutation<TInput, TOutput>(workItemId: string, mutate: (input: TInput) => Promise<TOutput>) {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: mutate,
        onSuccess: async () => {
            await Promise.all([
                queryClient.invalidateQueries({ queryKey: requirementQualityReviewQueryKey(workItemId) }),
                queryClient.invalidateQueries({ queryKey: ['work-item', workItemId] }),
                queryClient.invalidateQueries({ queryKey: ['work-items'] }),
            ]);
        },
    });
}

export function useApplyQualityFindingMutation(workItemId: string, findingId: string) {
    return useQualityReviewMutation<{ guard: QualityMutationGuard; changes: QualityPatchChange[] }, QualityReviewDetail>(workItemId, async ({ guard, changes }) => {
        const { data } = await request.post<QualityReviewDetail>(
            `/api/quality-review-work-items/${encodeURIComponent(workItemId)}/findings/${encodeURIComponent(findingId)}/apply`,
            { ...guard, changes },
            { skipErrorToast: true },
        );
        return data;
    });
}

export function useSaveManualQualityFindingMutation(workItemId: string, findingId: string) {
    return useQualityReviewMutation<QualityMutationGuard & {
        content: string;
        locationOverrides: QualityLocationOverrideInput[];
    }, QualityReviewDetail>(workItemId, async (input) => {
        const { data } = await request.post<QualityReviewDetail>(
            `/api/quality-review-work-items/${encodeURIComponent(workItemId)}/findings/${encodeURIComponent(findingId)}/manual-edit`,
            input,
            { skipErrorToast: true },
        );
        return data;
    });
}

export function useNotApplicableQualityFindingMutation(workItemId: string, findingId: string) {
    return useQualityReviewMutation<QualityMutationGuard & { reason: string }, QualityReviewDetail>(workItemId, async (input) => {
        const { data } = await request.post<QualityReviewDetail>(
            `/api/quality-review-work-items/${encodeURIComponent(workItemId)}/findings/${encodeURIComponent(findingId)}/not-applicable`,
            input,
            { skipErrorToast: true },
        );
        return data;
    });
}

export function useConfirmExternalQualityFindingMutation(workItemId: string, findingId: string) {
    return useQualityReviewMutation<QualityMutationGuard, QualityReviewDetail>(workItemId, async (guard) => {
        const { data } = await request.post<QualityReviewDetail>(
            `/api/quality-review-work-items/${encodeURIComponent(workItemId)}/findings/${encodeURIComponent(findingId)}/confirm-external-edit`,
            guard,
            { skipErrorToast: true },
        );
        return data;
    });
}

export function useQualityLarkAuthStatusQuery(workItemId: string, enabled = true) {
    return useQuery({
        queryKey: [...requirementQualityReviewQueryKey(workItemId), 'lark-auth'],
        queryFn: async () => {
            const { data } = await request.get<QualityLarkAuthStatus>(
                `/api/quality-review-work-items/${encodeURIComponent(workItemId)}/lark/auth-status`,
                { skipErrorToast: true },
            );
            return data;
        },
        enabled: enabled && Boolean(workItemId),
    });
}

export async function startQualityLarkOAuth(workItemId: string, returnPath?: string): Promise<{ authorizeUrl: string; state: string }> {
    const { data } = await request.post<{ authorizeUrl: string; state: string }>(
        `/api/quality-review-work-items/${encodeURIComponent(workItemId)}/lark/oauth/start`,
        { returnPath: returnPath || `${window.location.pathname}${window.location.search}` },
        { skipErrorToast: true },
    );
    return data;
}

export function useConfirmAllQualityFindingsMutation(workItemId: string) {
    const queryClient = useQueryClient();
    const queryKey = requirementQualityReviewQueryKey(workItemId);
    return useMutation<
        QualityReviewDetail,
        unknown,
        QualityMutationGuard,
        { previous?: QualityReviewDetail }
    >({
        mutationFn: async (guard) => {
            const { data } = await request.post<QualityReviewDetail>(
                `/api/quality-review-work-items/${encodeURIComponent(workItemId)}/confirm-all`, guard,
                { skipErrorToast: true },
            );
            return data;
        },
        onMutate: async () => {
            await queryClient.cancelQueries({ queryKey });
            const previous = queryClient.getQueryData<QualityReviewDetail>(queryKey);
            if (previous) {
                queryClient.setQueryData<QualityReviewDetail>(queryKey, {
                    ...previous,
                    status: 'waiting_ai',
                    error: null,
                    currentAttemptStartedAt: new Date().toISOString(),
                    permissions: {
                        ...previous.permissions,
                        canConfirmAll: false,
                        canRetry: false,
                        canConfirmFailure: false,
                    },
                });
            }
            return { previous };
        },
        onError: (_error, _guard, context) => {
            if (context?.previous) {
                queryClient.setQueryData(queryKey, context.previous);
            }
        },
        onSuccess: (data) => {
            queryClient.setQueryData(queryKey, data);
        },
        onSettled: async () => {
            await Promise.all([
                queryClient.invalidateQueries({ queryKey }),
                queryClient.invalidateQueries({ queryKey: ['work-item', workItemId] }),
                queryClient.invalidateQueries({ queryKey: ['work-items'] }),
            ]);
        },
    });
}

export function useRetryQualityReviewMutation(workItemId: string) {
    const queryClient = useQueryClient();
    const queryKey = requirementQualityReviewQueryKey(workItemId);
    return useMutation<
        QualityReviewDetail,
        unknown,
        QualityMutationGuard,
        { previous?: QualityReviewDetail }
    >({
        mutationFn: async (guard) => {
            const { data } = await request.post<QualityReviewDetail>(
                `/api/quality-review-work-items/${encodeURIComponent(workItemId)}/retry`, guard,
                { skipErrorToast: true },
            );
            return data;
        },
        onMutate: async () => {
            await queryClient.cancelQueries({ queryKey });
            const previous = queryClient.getQueryData<QualityReviewDetail>(queryKey);
            if (previous) {
                queryClient.setQueryData<QualityReviewDetail>(queryKey, {
                    ...previous,
                    status: 'waiting_ai',
                    error: null,
                    currentAttemptStartedAt: new Date().toISOString(),
                    permissions: {
                        ...previous.permissions,
                        canRetry: false,
                        canConfirmFailure: false,
                    },
                });
            }
            return { previous };
        },
        onError: (_error, _guard, context) => {
            if (context?.previous) {
                queryClient.setQueryData(queryKey, context.previous);
            }
        },
        onSuccess: (data) => {
            queryClient.setQueryData(queryKey, data);
        },
        onSettled: async () => {
            await Promise.all([
                queryClient.invalidateQueries({ queryKey }),
                queryClient.invalidateQueries({ queryKey: ['work-item', workItemId] }),
                queryClient.invalidateQueries({ queryKey: ['work-items'] }),
            ]);
        },
    });
}

export function useStartQualityReviewMutation(workItemId: string) {
    const queryClient = useQueryClient();
    const queryKey = requirementQualityReviewQueryKey(workItemId);
    return useMutation<QualityReviewDetail, unknown, { artifactId: string }>({
        mutationFn: async ({ artifactId }) => {
            const { data } = await request.post<QualityReviewDetail>(
                `/api/quality-review-work-items/${encodeURIComponent(workItemId)}/start`,
                { artifactId },
                { skipErrorToast: true },
            );
            return data;
        },
        onSuccess: (data) => {
            queryClient.setQueryData(queryKey, data);
        },
        onSettled: async () => {
            await Promise.all([
                queryClient.invalidateQueries({ queryKey }),
                queryClient.invalidateQueries({ queryKey: ['work-item', workItemId] }),
                queryClient.invalidateQueries({ queryKey: ['work-items'] }),
            ]);
        },
    });
}

export function useConfirmQualityFailureMutation(workItemId: string) {
    const queryClient = useQueryClient();
    const queryKey = requirementQualityReviewQueryKey(workItemId);
    return useMutation<QualityReviewDetail, unknown, ConfirmQualityFailureGuard>({
        mutationFn: async (guard) => {
            const { data } = await request.post<QualityReviewDetail>(
                `/api/quality-review-work-items/${encodeURIComponent(workItemId)}/confirm-failure`,
                guard,
                { skipErrorToast: true },
            );
            return data;
        },
        onSuccess: (data) => {
            queryClient.setQueryData(queryKey, data);
        },
        onSettled: async () => {
            await Promise.all([
                queryClient.invalidateQueries({ queryKey }),
                queryClient.invalidateQueries({ queryKey: ['work-item', workItemId] }),
                queryClient.invalidateQueries({ queryKey: ['work-items'] }),
            ]);
        },
    });
}
