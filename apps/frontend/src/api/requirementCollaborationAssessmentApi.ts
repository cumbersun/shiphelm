import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { request } from '@/utils/request';

export type CollaborationAssessmentStatus =
    | 'waiting_quality_review' | 'waiting_ai' | 'pending_confirmation' | 'confirmed'
    | 'failed' | 'invalidated' | 'deleted';
export type TsNotificationForm = 'none' | 'group_message' | 'announcement' | 'help_center_doc' | 'special_training';
export type GatePayContractChange = 'not_involved' | 'l0' | 'l1' | 'l2';
export type BinaryDecision = 'yes' | 'no';
export interface CollaborationDecisionItem<T> { value: T; tagCode: string | null; }
export interface CollaborationDecisions {
    promotion: CollaborationDecisionItem<BinaryDecision>;
    tsNotificationForms: { values: TsNotificationForm[]; tagCodes: string[] };
    seoAcceptance: CollaborationDecisionItem<BinaryDecision>;
    riskAcceptance: CollaborationDecisionItem<BinaryDecision>;
    securityAcceptance: CollaborationDecisionItem<BinaryDecision | 'pending'>;
    gatepayContractChange: CollaborationDecisionItem<GatePayContractChange>;
}
export interface CollaborationDecisionReason { reason: string; evidence: Array<{ ruleId: string; quote?: string }> }
export interface RequirementInteractionPolicy {
    isControlledBusinessLine: boolean;
    disabledTagCodes: string[];
    hiddenDecisionCodes: string[];
}

export interface CollaborationAssessmentDetail {
    workItemId: string; requirementId: string; status: CollaborationAssessmentStatus;
    qualityReview: { status: string; workItemId: string };
    source: { artifactId: string; artifactChecksum: string; contentHash: string; completionVersion: string };
    currentCycle: { cycleId: string; roundId: string; roundNo: number; aiStatus: string } | null;
    decisions: CollaborationDecisions | null;
    aiPrediction: { decisions: CollaborationDecisions; reasons: Record<string, CollaborationDecisionReason> } | null;
    confirmation: { confirmedBy: { userId: string; userName: string }; confirmedAt: string; sourceArtifactId: string; sourceArtifactChecksum: string; sourceContentHash: string } | null;
    permissions: { canConfirm: boolean; canEdit: boolean; canRetry: boolean; canManualConfirm: boolean };
    error: { code: string; message: string; retryable: boolean } | null;
    interactionPolicy: RequirementInteractionPolicy;
}
export interface CollaborationMutationGuard { cycleId: string; roundId: string; sourceArtifactId: string; sourceArtifactChecksum: string; sourceContentHash: string; }
export interface CollaborationConfirmInput extends CollaborationMutationGuard { decisions: { promotion: BinaryDecision; tsNotificationForms: TsNotificationForm[]; seoAcceptance: BinaryDecision; riskAcceptance: BinaryDecision; securityAcceptance: BinaryDecision; gatepayContractChange: GatePayContractChange; }; }
export const collaborationAssessmentQueryKey = (workItemId: string) => ['collaboration-assessment', workItemId] as const;

export function useCollaborationAssessmentQuery(workItemId: string, enabled = true) {
    return useQuery({
        queryKey: collaborationAssessmentQueryKey(workItemId),
        queryFn: async () => (await request.get<CollaborationAssessmentDetail>(`/api/collaboration-assessment-work-items/${encodeURIComponent(workItemId)}`, { skipErrorToast: true })).data,
        enabled: enabled && Boolean(workItemId),
        refetchInterval: (query) => query.state.data?.status === 'waiting_ai' ? 15_000 : false,
    });
}

function useCollaborationMutation<T>(workItemId: string, path: string) {
    const queryClient = useQueryClient();
    return useMutation<T, unknown, CollaborationMutationGuard>({
        mutationFn: async (input) => (await request.post<T>(`/api/collaboration-assessment-work-items/${encodeURIComponent(workItemId)}/${path}`, input, { skipErrorToast: true })).data,
        onSuccess: async (data) => {
            queryClient.setQueryData(collaborationAssessmentQueryKey(workItemId), data);
            await Promise.all([
                queryClient.invalidateQueries({ queryKey: collaborationAssessmentQueryKey(workItemId) }),
                queryClient.invalidateQueries({ queryKey: ['work-item', workItemId] }),
                queryClient.invalidateQueries({ queryKey: ['work-items'] }),
            ]);
        },
    });
}
export function useRetryCollaborationAssessmentMutation(workItemId: string) { return useCollaborationMutation<CollaborationAssessmentDetail>(workItemId, 'retry'); }
export function useConfirmCollaborationAssessmentMutation(workItemId: string, manual = false) {
    const queryClient = useQueryClient();
    return useMutation<CollaborationAssessmentDetail, unknown, CollaborationConfirmInput>({
        mutationFn: async (input) => (await request.post<CollaborationAssessmentDetail>(`/api/collaboration-assessment-work-items/${encodeURIComponent(workItemId)}/${manual ? 'confirm-manually' : 'confirm'}`, input, { skipErrorToast: true })).data,
        onSuccess: async (data) => {
            queryClient.setQueryData(collaborationAssessmentQueryKey(workItemId), data);
            await Promise.all([
                queryClient.invalidateQueries({ queryKey: collaborationAssessmentQueryKey(workItemId) }),
                queryClient.invalidateQueries({ queryKey: ['work-item', workItemId] }),
                queryClient.invalidateQueries({ queryKey: ['work-items'] }),
                queryClient.invalidateQueries({ queryKey: ['requirement'] }),
            ]);
        },
    });
}
