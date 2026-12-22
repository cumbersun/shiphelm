import { Navigate, useSearchParams } from 'react-router-dom';
import { buildRequirementDetailFullPagePath, buildRequirementWorkItemExecutionPath } from '../requirement-lifecycle/requirementDetailPreview';

// Public navigation contract. Actual pages retain authentication and authorization.
export const REQUIREMENT_ENTRY_PATH = '/open/requirement';
export function resolveRequirementEntry(params: URLSearchParams): string | null {
    const keys = ['requirementId', 'workItemId', 'stepId', 'instanceId'] as const;
    for (const key of keys) {
        const value = params.get(key);
        if (params.getAll(key).length > 1 || (value !== null && !/^[A-Za-z0-9_-]{1,128}$/.test(value))) return null;
    }
    const requirementId = params.get('requirementId');
    const workItemId = params.get('workItemId');
    const stepId = params.get('stepId');
    const instanceId = params.get('instanceId');
    if (!requirementId || (!workItemId && (stepId || instanceId))) return null;
    if (!workItemId) return buildRequirementDetailFullPagePath(requirementId);
    return buildRequirementWorkItemExecutionPath(requirementId, workItemId, {
        searchParams: { task_tab: 'workflow', workflow_step: stepId, workflow_instance: instanceId },
    });
}

export function RequirementEntry() {
    const [params] = useSearchParams();
    const target = resolveRequirementEntry(params);
    if (!target) return <div role="alert" className="p-6 text-sm">链接不完整或无效，请从 Codrive 或 Cosignal 重新打开。</div>;
    return <Navigate to={target} replace />;
}
