import { useEffect, useRef } from 'react';
import { isWorkflowAccessDenied, workflowAccessReason } from './workflowAccess';
import { useQuery } from '@tanstack/react-query';
import { request } from '@/utils/request';
import type { WorkflowNode } from '../workflow/workflowTypes';

export type FormValue = string | number | boolean | string[];
export interface RuntimeField { fieldKey: string; label: string; formType: string; required: boolean; exclusiveOption?: string; optionsSource?: string; options?: { value: string; displayName: string; avatarUrl?: string; disabled?: boolean }[] }
export interface RuntimeStep { inputSnapshot?: { upstreamMaterials?: MaterialRef[]; aiEnabled?: Record<string, boolean> }; id: string; nodeKey: string; stepOrder: number; status: 'LOCKED' | 'READY' | 'CONFIRMED'; inputRevision: number; stateVersion: number }
export interface RuntimeInstance { id: string; currentStepId: string | null; status: string; stateVersion: number; steps: RuntimeStep[] }
export type RuntimeNode = Pick<WorkflowNode, 'id' | 'name'> & Partial<Pick<WorkflowNode, 'description' | 'type' | 'nodeCategory' | 'outputs' | 'conversationPolicy'>> & { stepGate?: { affectDownstream?: boolean; allowEmptyDocuments?: boolean; classifyDocuments?: boolean } };
export interface ConfiguredForm { id: string; title: string; fields: RuntimeField[]; values: Record<string, FormValue> }
export interface TaskWorkflow { configuredForms?: ConfiguredForm[]; taskStatus?: string; access?: { hasWorkflow: boolean; allowed: boolean; reason: string }; history?: { id: string; roundNo: number; version: number; status: string }[]; update?: { publication: { id: string; workflowId?: string; version: number }; processed: boolean; running: boolean; changes: { node: string; field: string; before: string; after: string }[] } | null; workItemId: string; publication: { id: string; workflowId?: string; version: number; graph: { nodes: RuntimeNode[] } } | null; instance: RuntimeInstance | null }
export interface WorkflowNodeConfig { description?: string; conversationPolicy?: { allowMultiple: boolean }; type?: string; checkInstruction?: string; outputs?: { id: string; type: string; name: string; required?: boolean; instructions?: string; usage?: 'REFERENCE' | 'DELIVERABLE'; delivery?: string; presentation?: string }[]; name: string; instruction?: string; agentId?: string; skillIds?: string[]; capabilities?: { skills?: { skillId: string; name?: string }[]; agents?: { id: string; name: string; sourceAgentId?: string; capabilities?: { skills?: { skillId: string; name?: string }[] } }[] }; outputSchema: { title: string; description?: string }; stepGate: { actionLabel?: string; affectDownstream?: boolean; allowEmptyDocuments?: boolean; classifyDocuments?: boolean } }
export interface StepDetail { requirementFormValues?: Record<string, FormValue> | null; manualFormValues?: Record<string, FormValue> | null; currentFormValues?: Record<string, FormValue> | null; executionStatus?: string; readOnly?: boolean; isFinalStep?: boolean; availableDocuments?: ReviewDocument[]; reviewDocuments?: ReviewDocument[]; upstreamDocuments?: DocumentMaterial[]; aiAvailable?: boolean; aiProjection?: { runId?: string; status: string; error?: string | null; issues?: { outputId?: string; outputName?: string; message: string; repairable: boolean }[]; savedOutputIds?: string[]; repairState?: string; repairMessage?: string }; instanceVersion: number; step: RuntimeStep; initialized: boolean; config: WorkflowNodeConfig; resolvedFormSchema: RuntimeField[] | null; outputs: { structuredMaterials?: DocumentMaterial[]; excludedFromNext?: boolean; structuredData?: Record<string, unknown>; id?: string; outputId?: string; materials?: DocumentMaterial[]; materialVersion?: number; fieldSources?: Record<string, { kind: string; suggestionVersion?: number; value?: FormValue }>; aiSuggestions?: Record<string, { value: FormValue; reason?: string }>; suggestionVersion?: number; sourceRunId?: string; baseValues?: Record<string, FormValue>; draftVersion: number; draftValues: Record<string, FormValue> }[] }
export interface ConfirmRequest { idempotencyKey: string; expectedInstanceVersion: number; expectedStepVersion: number; expectedInputRevision: number; draftVersion: number }
export const taskWorkflowKey = (taskId: string) => ['task-workflow', taskId] as const;
export function useTaskWorkflow(taskId?: string, owner?: { assigneeId?: string; userId?: string }) {
    const blocked = (data: TaskWorkflow | undefined, error: unknown) => Boolean(workflowAccessReason(data, error, owner?.assigneeId, owner?.userId));
    const query = useQuery({
        queryKey: taskWorkflowKey(taskId || ''),
        enabled: query => Boolean(taskId) && !blocked(query.state.data, query.state.error),
        queryFn: async () => (await request.get<TaskWorkflow>(`/api/work-items/${taskId}/workflow`, { skipErrorToast: true })).data,
        retry: false,
        refetchOnWindowFocus: query => !blocked(query.state.data, query.state.error),
        refetchOnReconnect: query => !blocked(query.state.data, query.state.error),
        refetchInterval: query => blocked(query.state.data, query.state.error) ? false : 5000,
    });
    const previousOwner = useRef<{ taskId?: string; assigneeId?: string; userId?: string }>({});
    // Revalidate assignment changes in either direction. A denial response itself
    // must not cause another request, and stale props cannot override server access.
    useEffect(() => {
        const previous = previousOwner.current;
        previousOwner.current = { taskId, assigneeId: owner?.assigneeId, userId: owner?.userId };
        const changed = previous.taskId === taskId && (previous.assigneeId !== owner?.assigneeId || previous.userId !== owner?.userId);
        const deniedOwnerEntry = previous.taskId !== taskId && owner?.userId && owner.assigneeId === owner.userId
            && (query.data?.access?.allowed === false || isWorkflowAccessDenied(query.error));
        if (taskId && owner?.userId && (changed || deniedOwnerEntry)) void query.refetch({ cancelRefetch: false });
    }, [taskId, owner?.assigneeId, owner?.userId]);
    return query;
}

export const stepURL = (instanceId: string, stepId: string) => `/api/workflow-instances/${instanceId}/steps/${stepId}`;

export interface MaterialRef { outputRecordId: string; materialId: string; contentVersion: string }
export interface BrowserDocument { id: string; name: string; size: number; sha256: string }
export interface GatewayDocument extends BrowserDocument { gatewayId: string; workspaceRef: string; path: string }
export interface DocumentMaterial extends MaterialRef { url?: string; metadata?: Record<string, string | number | boolean | null>; display?: { detailFields: { field: string; label: string }[] }; entryIndex?: number; excludedFromNext?: boolean; revision?: number; supersededBy?: string; referenced?: boolean; externalResearch?: { outputId: string; sourceMaterialId: string; title: string; mime: string; size: number; sha256: string; gatewayId: string; workspaceRef: string; relativePath: string }; sourceType: 'EXTERNAL_RESEARCH' | 'EXTERNAL_LINK' | 'RUN_INLINE' | 'LOCAL_FILE' | 'REQUIREMENT_ARTIFACT' | 'BROWSER_FILE' | 'GATEWAY_FILE'; gatewayFile?: GatewayDocument; browserFile?: BrowserDocument; manualArtifact?: { id: string; requirementId: string; kind: 'FILE' | 'LINK'; fileName: string; title: string; url?: string; version: string }; localFileRef?: { relativePath: string; evidence: { kind: 'reply_link' } }; artifactId?: string; publishedArtifactId?: string; gatewayId?: string; workspaceRef?: string; conversationId?: string; filePath?: string; sourceRunId: string; outputId: string; type: 'FILE' | 'TEXT' | 'MARKDOWN' | 'HTML' | 'JSON'; title: string; selected: boolean }
export interface DocumentConfirmRequest { skipEmptyDocuments?: boolean; idempotencyKey: string; expectedInstanceVersion: number; expectedStepVersion: number; expectedInputRevision: number; materialVersions: Record<string, number> }

export interface ReviewDocument extends DocumentMaterial { usage?: 'REFERENCE' | 'DELIVERABLE'; category?: string; sourceStepId: string; sourceStepName: string; version: number; confirmed: boolean }
