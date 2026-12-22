import { createMissionExecution } from '@/api/taskMissionApi';
import { LocalToolsHeaderButton } from '@/views/requirement-lifecycle/work-item-execution-v5/LocalToolsHeaderButton';
import { missionExecutionDisabledReason, type IndependentTask, type TaskContext } from './taskManagementModel';

export function MissionLocalToolsButton({ task, context, busy }: { task: IndependentTask; context: TaskContext; busy: boolean }) {
    const disabledReason = missionExecutionDisabledReason(task, context, busy);
    return <LocalToolsHeaderButton
        key={task.id}
        requirementId=""
        disabledReason={disabledReason}
        launchPrompt={`临时任务：${task.title}\n任务 ID：${task.id}\n\n${task.description || '暂无描述'}`}
        executionTarget={{ id: task.id, create: input => createMissionExecution(task.id, input) }}
    />;
}
