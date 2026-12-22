import { createContext, useContext } from 'react';
import type { TaskWorkflow } from './runtimeApi';

export const WORKFLOW_ACCESS_DENIED = '仅当前任务经办人可以访问 Workflow 工作台';
export function isWorkflowAccessDenied(error: unknown): boolean {
    const value = error as { httpStatus?: number; status?: number; code?: unknown; data?: { error_code?: string } } | undefined;
    return value?.httpStatus === 403 || value?.status === 403 || value?.code === 403 || value?.data?.error_code === 'FORBIDDEN';
}
export function workflowAccessReason(data?: TaskWorkflow, error?: unknown, assigneeId?: string, userId?: string): string | undefined {
    if (isWorkflowAccessDenied(error)) return error instanceof Error ? error.message : WORKFLOW_ACCESS_DENIED;
    if (data?.access) return data.access.allowed ? undefined : data.access.reason || WORKFLOW_ACCESS_DENIED;
    if ((data?.publication || data?.access?.hasWorkflow) && userId && assigneeId !== userId) return WORKFLOW_ACCESS_DENIED;
    return undefined;
}

// Workflow-only permission, shared with nested controls. Ordinary task rules stay unchanged.
export const WorkflowAccessContext = createContext<boolean | undefined>(undefined);
export function useWorkflowAssignee(assigneeId?: string, userId?: string) {
    const allowed = useContext(WorkflowAccessContext);
    return allowed ?? Boolean(userId && assigneeId === userId);
}
