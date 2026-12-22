import { buildRequirementWorkItemExecutionPath } from './requirementDetailPreview';

export type TaskRemindIntent = 'open' | 'complete';

export function taskRemindPath(input: {
    requirementId: string;
    workItemId: string;
    spaceId?: string;
    cardId?: string;
    urgeId?: string;
    intent: TaskRemindIntent;
}): string {
    const spaceId = input.spaceId?.trim();
    const cardId = input.cardId?.trim();
    const urgeId = input.urgeId?.trim();
    if (input.intent === 'open') {
        return buildRequirementWorkItemExecutionPath(input.requirementId, input.workItemId, {
            searchParams: { spaceId, cardId, urge: urgeId },
        });
    }
    const params = new URLSearchParams();
    if (spaceId) params.set('spaceId', spaceId);
    if (cardId) params.set('cardId', cardId);
    params.set('workItemId', input.workItemId);
    if (urgeId) params.set('urge', urgeId);
    params.set('intent', 'complete');
    return `/project-space/requirements/${encodeURIComponent(input.requirementId)}?${params.toString()}`;
}

export type TaskRemindIntentAction = 'ignore' | 'open' | 'confirm' | 'focus';

/** 飞书和工作台回到需求详情后的动作。会直接改完成状态的任务只定位，不自动完成。 */
export function resolveTaskRemindIntent(input: {
    intent: string | null;
    found: boolean;
    status?: string;
    completesWithoutConfirm: boolean;
}): TaskRemindIntentAction {
    if (!input.found || (input.intent !== 'open' && input.intent !== 'complete')) return 'ignore';
    if (input.status === 'completed') return 'focus';
    if (input.intent === 'open') return 'open';
    if (input.completesWithoutConfirm) return 'focus';
    return 'confirm';
}
