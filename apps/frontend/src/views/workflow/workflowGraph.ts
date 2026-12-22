import type { Edge, Node } from '@xyflow/react';

import type { WorkflowNode, WorkflowNodeType } from './workflowTypes';

export interface WorkflowCanvasNodeData extends Record<string, unknown> {
    workflowNode?: WorkflowNode;
    boundary?: 'start' | 'end';
}

export type WorkflowFlowNode = Node<WorkflowCanvasNodeData, WorkflowNodeType | 'system'>;
export const WORKFLOW_START_NODE_ID = '__workflow_start__';
export const WORKFLOW_END_NODE_ID = '__workflow_end__';

export interface WorkflowConnection {
    source: string | null;
    sourceHandle?: string | null;
    target: string | null;
    targetHandle?: string | null;
}

export function buildCanvasGraph(nodes: WorkflowNode[], edges: WorkflowEdge[]) {
    const roots = nodes.filter((node) => !edges.some((edge) => edge.target === node.id));
    const terminals = nodes.filter((node) => !edges.some((edge) => edge.source === node.id));
    const minY = nodes.length > 0 ? Math.min(...nodes.map((node) => node.position.y)) : 80;
    const maxY = nodes.length > 0 ? Math.max(...nodes.map((node) => node.position.y)) : 80;
    const centerX = nodes.length > 0 ? nodes.reduce((total, node) => total + node.position.x, 0) / nodes.length : 160;
    const systemNodes: WorkflowFlowNode[] = [
        { id: WORKFLOW_START_NODE_ID, type: 'system', position: { x: centerX + 110, y: minY - 100 }, data: { boundary: 'start' }, draggable: false, selectable: false, deletable: false },
        { id: WORKFLOW_END_NODE_ID, type: 'system', position: { x: centerX + 110, y: maxY + 160 }, data: { boundary: 'end' }, draggable: false, selectable: false, deletable: false },
    ];
    const boundaryEdges: Edge[] = nodes.length === 0
        ? [{ id: 'system-start-end', source: WORKFLOW_START_NODE_ID, target: WORKFLOW_END_NODE_ID, type: 'smoothstep' }]
        : [
            ...roots.map((node) => ({ id: `system-start-${node.id}`, source: WORKFLOW_START_NODE_ID, target: node.id, type: 'smoothstep' })),
            ...terminals.map((node) => ({ id: `system-${node.id}-end`, source: node.id, target: WORKFLOW_END_NODE_ID, type: 'smoothstep' })),
        ];

    return {
        nodes: [systemNodes[0], ...nodes.map((node, index) => createFlowNode(node, index, false)), systemNodes[1]],
        edges: [...edges, ...boundaryEdges],
    };
}
export type WorkflowEdge = Pick<Edge, 'id' | 'source' | 'sourceHandle' | 'target' | 'targetHandle'>;

const LAYOUT_NODE_WIDTH = 300;
const LAYOUT_HORIZONTAL_GAP = 72;
const LAYOUT_VERTICAL_GAP = 180;
const LAYOUT_CENTER_X = 570;
const LAYOUT_START_Y = 120;

export function layoutWorkflowNodes(nodes: WorkflowNode[], edges: WorkflowEdge[]) {
    if (nodes.length === 0) return nodes;

    const nodeIds = new Set(nodes.map((node) => node.id));
    const nodeOrder = new Map(nodes.map((node, index) => [node.id, index]));
    const validEdges = edges.filter((edge) => nodeIds.has(edge.source) && nodeIds.has(edge.target) && edge.source !== edge.target);
    const indegree = new Map(nodes.map((node) => [node.id, 0]));
    const outgoing = new Map(nodes.map((node) => [node.id, [] as WorkflowEdge[]]));
    const incomingBranch = new Map<string, string | null | undefined>();

    validEdges.forEach((edge) => {
        indegree.set(edge.target, (indegree.get(edge.target) ?? 0) + 1);
        outgoing.get(edge.source)?.push(edge);
        if (!incomingBranch.has(edge.target)) incomingBranch.set(edge.target, edge.sourceHandle);
    });

    const depth = new Map(nodes.map((node) => [node.id, 0]));
    const queue = nodes.filter((node) => indegree.get(node.id) === 0).map((node) => node.id);
    const visited = new Set<string>();

    while (queue.length > 0) {
        const source = queue.shift()!;
        visited.add(source);
        for (const edge of outgoing.get(source) ?? []) {
            depth.set(edge.target, Math.max(depth.get(edge.target) ?? 0, (depth.get(source) ?? 0) + 1));
            const nextIndegree = (indegree.get(edge.target) ?? 0) - 1;
            indegree.set(edge.target, nextIndegree);
            if (nextIndegree === 0) queue.push(edge.target);
        }
    }

    // Cycles are rejected by the editor, but legacy or malformed drafts must still remain visible.
    let fallbackDepth = Math.max(0, ...depth.values());
    nodes.forEach((node) => {
        if (visited.has(node.id)) return;
        fallbackDepth += 1;
        depth.set(node.id, fallbackDepth);
    });

    const layers = new Map<number, WorkflowNode[]>();
    nodes.forEach((node) => {
        const level = depth.get(node.id) ?? 0;
        layers.set(level, [...(layers.get(level) ?? []), node]);
    });

    const branchPriority = (node: WorkflowNode) => {
        const branch = incomingBranch.get(node.id);
        if (branch === 'matched') return 0;
        if (branch === 'fallback') return 2;
        return 1;
    };
    const positions = new Map<string, WorkflowNode['position']>();
    [...layers.entries()].sort(([a], [b]) => a - b).forEach(([level, layer]) => {
        layer.sort((a, b) => branchPriority(a) - branchPriority(b) || (nodeOrder.get(a.id) ?? 0) - (nodeOrder.get(b.id) ?? 0));
        const totalWidth = layer.length * LAYOUT_NODE_WIDTH + Math.max(0, layer.length - 1) * LAYOUT_HORIZONTAL_GAP;
        const startX = LAYOUT_CENTER_X - totalWidth / 2;
        layer.forEach((node, index) => {
            positions.set(node.id, {
                x: startX + index * (LAYOUT_NODE_WIDTH + LAYOUT_HORIZONTAL_GAP),
                y: LAYOUT_START_Y + level * LAYOUT_VERTICAL_GAP,
            });
        });
    });

    return nodes.map((node) => ({ ...node, position: positions.get(node.id) ?? node.position }));
}

export function createFlowNode(
    node: WorkflowNode,
    index: number,
    selected: boolean,
    position = node.position ?? { x: 160, y: 72 + index * 140 },
): WorkflowFlowNode {
    return {
        id: node.id,
        type: node.type,
        position,
        data: { workflowNode: node },
        selected,
        deletable: false,
    };
}

export function createAutoEdge(existingNodeIds: string[], newNodeId: string): Edge | null {
    const source = existingNodeIds[existingNodeIds.length - 1];
    if (!source) return null;

    return {
        id: `${source}-${newNodeId}`,
        source,
        target: newNodeId,
        type: 'smoothstep',
    };
}

function hasPath(from: string, to: string, edges: WorkflowEdge[]) {
    const pending = [from];
    const visited = new Set<string>();

    while (pending.length > 0) {
        const current = pending.pop();
        if (!current || visited.has(current)) continue;
        if (current === to) return true;
        visited.add(current);
        edges.filter((edge) => edge.source === current).forEach((edge) => pending.push(edge.target));
    }

    return false;
}

export function isValidWorkflowConnection(connection: WorkflowConnection, edges: WorkflowEdge[]) {
    const { source, sourceHandle, target, targetHandle } = connection;
    if (!source || !target || source === target) return false;
    if (source === WORKFLOW_START_NODE_ID || source === WORKFLOW_END_NODE_ID || target === WORKFLOW_START_NODE_ID || target === WORKFLOW_END_NODE_ID) return false;

    const duplicate = edges.some((edge) => (
        edge.source === source
        && edge.target === target
        && (edge.sourceHandle ?? null) === (sourceHandle ?? null)
        && (edge.targetHandle ?? null) === (targetHandle ?? null)
    ));
    if (duplicate) return false;

    return !hasPath(target, source, edges);
}

export function replaceWorkflowConnection(connection: WorkflowConnection, edges: WorkflowEdge[], reconnectEdgeId?: string) {
    const replaced = reconnectEdgeId
        ? edges.find((edge) => edge.id === reconnectEdgeId)
        : connection.sourceHandle
            ? edges.find((edge) => edge.source === connection.source && edge.sourceHandle === connection.sourceHandle)
            : undefined;
    if (reconnectEdgeId && !replaced) return null;
    const remaining = replaced ? edges.filter((edge) => edge.id !== replaced.id) : edges;
    if (!isValidWorkflowConnection(connection, remaining)) return null;
    if (connection.sourceHandle && remaining.some((edge) => edge.source === connection.source && edge.sourceHandle === connection.sourceHandle)) return null;
    const { source, target, sourceHandle, targetHandle } = connection;
    if (!source || !target) return null;
    return [...remaining, {
        id: `${source}-${sourceHandle || 'default'}-${target}`,
        source,
        sourceHandle,
        target,
        targetHandle,
    }];
}
