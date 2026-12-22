import type { WorkItem } from '@/types/requirementWorkflow';

export type WorkItemInteractionType = 'delivery' | 'default' | 'review' | 'release';

export function getNodeTaskCreationType(node?: {
    title?: string;
    defaultTaskRules?: Array<Pick<WorkItem, 'taskKind' | 'taskSubType'>> | null;
}): WorkItemInteractionType {
    const rule = node?.defaultTaskRules?.[0];
    if (rule) return rule.taskKind === 'operation' ? rule.taskSubType ?? 'default' : 'delivery';
    return getWorkItemInteractionType({ nodeTitle: node?.title ?? '' });
}

export function getWorkItemInteractionType(item: Pick<WorkItem, 'taskKind' | 'taskSubType' | 'nodeTitle'>): 'delivery' | 'default' | 'review' | 'release' {
    if (item.taskKind === 'operation' && item.taskSubType === 'default') return 'default';
    if (item.taskKind === 'operation' && (item.taskSubType === 'review' || item.taskSubType === 'release')) return item.taskSubType;
    if (item.taskKind) return 'delivery';
    // 未返回新类型的旧工作项保留原发布节点交互。
    return ['需求发布', '生产发布'].includes(item.nodeTitle?.trim() ?? '') ? 'release' : 'delivery';
}
