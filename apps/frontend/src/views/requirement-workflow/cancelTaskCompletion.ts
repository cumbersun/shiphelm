import { request } from '@/utils/request';
import type { TaskWorkflow } from './runtimeApi';

/** Resolve on click; the task PATCH still checks the Workflow under its lock. */
export async function taskStatusAfterCancellingCompletion(taskId: string): Promise<'pending' | 'in_progress'> {
    const { data } = await request.get<TaskWorkflow>(`/api/work-items/${taskId}/workflow`, { skipErrorToast: true });
    if (data.instance?.status === 'COMPLETED') {
        throw new Error('Workflow 已完成，请在 Workflow 中重新处理节点');
    }
    return data.publication || data.access?.hasWorkflow ? 'in_progress' : 'pending';
}
