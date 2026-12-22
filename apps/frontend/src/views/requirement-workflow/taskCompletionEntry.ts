import { request } from '@/utils/request';
import { workflowAccessReason } from './workflowAccess';
import type { TaskWorkflow } from './runtimeApi';

export const WORKFLOW_COMPLETION_TASK_PARAM = 'workflowCompletionTask';
export const WORKFLOW_COMPLETION_NOTICE = '此任务需在 Workflow 中确认最后一步后完成，请继续处理当前步骤。';
export interface TaskEntryOptions { workflowCompletion?: boolean }

/** Resolve the current binding before any ordinary completion or finalization. */
export async function requiresWorkflowCompletion(taskId: string): Promise<boolean> {
    const { data } = await request.get<TaskWorkflow>(`/api/work-items/${taskId}/workflow`, { skipErrorToast: true });
    const reason = workflowAccessReason(data);
    if (reason) throw new Error(reason);
    return Boolean(data.publication || data.access?.hasWorkflow);
}
