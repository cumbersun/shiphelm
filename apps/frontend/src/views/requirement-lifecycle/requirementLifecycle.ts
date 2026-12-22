/**
 * 需求生命周期域纯函数（无 React 依赖）
 * 来源：FEAT-aff9-requirement-lifecycle（需求生命周期域）
 */

import type {
    Requirement,
    WorkItem,
    WorkflowCardState,
} from '@/types/requirementWorkflow';

export interface WorkItemExecuteState {
    canExecute: boolean;
    reason: string;
}

/** 当前用户对某个子任务是否可执行（本地工具 / 去执行 入口共用）。 */
export function resolveWorkItemExecuteState(
    item: WorkItem,
    currentUserId?: string,
): WorkItemExecuteState {
    if (typeof item.canExecute === 'boolean') {
        return {
            canExecute: item.canExecute,
            reason:
                item.executeDisabledReason ||
                (item.canExecute ? '' : '当前工作项不可执行'),
        };
    }
    if (item.status === 'completed') return { canExecute: false, reason: '工作项已完成' };
    if (item.status === 'skipped') return { canExecute: false, reason: '工作项已跳过' };
    if (!currentUserId) return { canExecute: false, reason: '当前用户未登录' };
    if (item.assigneeUserId && item.assigneeUserId !== currentUserId) {
        return { canExecute: false, reason: '非本人任务，无法执行' };
    }
    if (!item.assigneeUserId) return { canExecute: false, reason: '未分配负责人' };
    return { canExecute: true, reason: '' };
}

export function isCardTerminal(state: WorkflowCardState): boolean {
    return state.status === 'done' || state.status === 'skipped';
}

/** 全部卡片为已完成或已跳过 → 可点击「需求完成」 */
export function isAllCardsDoneOrSkipped(cards: Record<string, WorkflowCardState>): boolean {
    if (!cards || Object.keys(cards).length === 0) return false;
    for (const s of Object.values(cards)) {
        if (!s || !isCardTerminal(s)) return false;
    }
    return true;
}

export function canShowRequirementComplete(req: Requirement): boolean {
    if (isRequirementFrozen(req) || req.regionalFlow) return false;
    return isAllCardsDoneOrSkipped(req.cards);
}

/** 终止或已完成后冻结卡片操作 */
export function isRequirementFrozen(req: Requirement): boolean {
    return req.status === 'terminated' || req.status === 'completed' || req.status === 'suspended';
}

/** 已终止需求：禁止编辑基本信息、成员、描述等 */
export function isRequirementTerminated(req: Pick<Requirement, 'status'>): boolean {
    return req.status === 'terminated';
}

export function canEditCardDetail(req: Requirement, cardState: WorkflowCardState): boolean {
    if (isRequirementFrozen(req)) return false;
    return cardState.status === 'pending' || cardState.status === 'active';
}
