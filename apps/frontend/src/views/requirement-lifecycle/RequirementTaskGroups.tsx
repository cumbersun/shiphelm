import { Fragment, useId, useState, type ReactNode } from 'react';
import type { WorkItem } from '@/types/requirementWorkflow';
import { CollapsibleSectionBody } from '@/ui/CollapsibleSectionBody';
import { buildRequirementReviewFlowNodes, resolveWorkItemFlowNodeId } from './requirementReviewFlow';
import { resolveSelectedRequirementNodeId } from './taskManagementDraft';

export interface TaskGroupNode {
    id: string;
    title: string;
    cardId?: string;
    nodeCode?: string;
    nodeId?: string;
    requirementNodeId?: string;
}

function TaskGroup({ title, items, renderItem }: {
    title: string; items: WorkItem[]; renderItem: (item: WorkItem) => ReactNode;
}) {
    const [collapsed, setCollapsed] = useState(false);
    const bodyId = useId();
    const completed = items.filter(item => item.status === 'completed' || item.status === 'done').length;
    return <section className="requirement-task-group requirement-collapsible-section">
        <button type="button" className="requirement-task-group-header" aria-expanded={!collapsed}
            aria-label={`${title} 已完成 ${completed}/${items.length}`}
            aria-controls={bodyId} onClick={() => setCollapsed(value => !value)}>
            <svg width="12" height="12" viewBox="0 0 12 12" fill="none" aria-hidden="true">
                <path d="m4 2 4 4-4 4" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
            </svg>
            <span className="requirement-task-group-title">{title}</span>
            <span className="requirement-task-group-count">{completed}/{items.length}</span>
        </button>
        <div id={bodyId}>
            <CollapsibleSectionBody collapsed={collapsed} gapClassName="pt-1">
                <div role="region" aria-label={`${title}任务`} className="flex min-w-0 flex-col gap-2">
                    {items.map(item => <Fragment key={item.id}>{renderItem(item)}</Fragment>)}
                </div>
            </CollapsibleSectionBody>
        </div>
    </section>;
}

export function RequirementTaskGroups({ items, nodes, grouped = true, renderItem }: {
    items: WorkItem[]; nodes: TaskGroupNode[]; grouped?: boolean; renderItem: (item: WorkItem) => ReactNode;
}) {
    if (!grouped) return <>{items.map(item => <Fragment key={item.id}>{renderItem(item)}</Fragment>)}</>;
    // Review work items belong to virtual review nodes, not their ordinary parent node.
    const orderedNodes = [...nodes, ...buildRequirementReviewFlowNodes(items).filter(review => !nodes.some(node => node.id === review.id))];
    const aliases = new Map<string, TaskGroupNode>();
    orderedNodes.forEach(node => {
        [node.id, 'nodeCode' in node ? node.nodeCode : '', 'cardId' in node ? node.cardId : '', resolveSelectedRequirementNodeId(node)]
            .forEach(id => { if (id) aliases.set(id, node); });
    });
    const groups = new Map<string, { id: string; title: string; items: WorkItem[] }>();
    items.forEach(item => {
        const flowId = resolveWorkItemFlowNodeId(item);
        const node = aliases.get(flowId);
        const id = node?.id || flowId || 'unassigned';
        const group = groups.get(id) ?? { id, title: node?.title || item.nodeTitle || '未关联节点', items: [] };
        group.items.push(item);
        groups.set(id, group);
    });
    const order = new Map(orderedNodes.map((node, index) => [node.id, index]));
    return <div className="requirement-task-groups">
        {[...groups.values()].sort((a, b) => (order.get(a.id) ?? Infinity) - (order.get(b.id) ?? Infinity))
            .map(group => <TaskGroup key={group.id} title={group.title} items={group.items} renderItem={renderItem} />)}
    </div>;
}
