import type { MulticaBinding } from '@/api/multicaApi';
import type { WorkItem } from '@/types/requirementWorkflow';

export interface WorkItemRequirementStageDisplay {
    issueIdentifier: string;
    issueTitle: string;
    issueURL: string;
    workspaceName: string;
    agentName: string;
}

function normalize(value: unknown): string {
    return String(value ?? '').trim();
}

export function resolveWorkItemRequirementStage(
    workItem: WorkItem,
    binding: MulticaBinding,
): WorkItemRequirementStageDisplay {
    const workItemTitle = normalize(workItem.title) || normalize(workItem.nodeTitle) || '未命名任务';

    return resolveMulticaBindingDisplay(`[Codrive] ${workItemTitle} - 需求测试`, binding);
}

export function resolveMulticaBindingDisplay(issueTitle: string, binding: MulticaBinding): WorkItemRequirementStageDisplay {
    return {
        issueIdentifier: normalize(binding.remote_identifier)
            || normalize(binding.remote_issue_id)
            || 'Multica Issue',
        issueTitle,
        issueURL: normalize(binding.remote_issue_url),
        workspaceName: normalize(binding.metadata?.workspace?.name)
            || normalize(binding.workspace_slug)
            || normalize(binding.workspace_id)
            || '未知空间',
        agentName: normalize(binding.metadata?.agent?.name)
            || normalize(binding.agent_id)
            || '未知 Agent',
    };
}
