import { IconSearch } from '@/ui/icons';
import { useEffect, useMemo, useRef, useState } from 'react';
import {
    applyEdgeChanges,
    Background,
    BackgroundVariant,
    Controls,
    Handle,
    MarkerType,
    Position,
    ReactFlow,
    useNodesState,
    type Connection,
    type Edge,
    type NodeProps,
    type ReactFlowInstance,
} from '@xyflow/react';
import { IconRobot as Bot, IconPlayerStop as CircleStop, IconGitBranch as GitBranch, IconGripVertical as GripVertical, IconPlayerPlay as Play, IconTrash as Trash2, IconUserCheck as UserCheck } from '@/ui/icons';

import { buildCanvasGraph, replaceWorkflowConnection, WORKFLOW_END_NODE_ID, WORKFLOW_START_NODE_ID } from './workflowGraph';
import type { WorkflowFlowNode } from './workflowGraph';
import type { WorkflowEdge, WorkflowNode, WorkflowPosition } from './workflowTypes';
import { hasWorkflowFormOutput } from './workflowOutputs';

import '@xyflow/react/dist/style.css';

interface WorkflowCanvasProps {
    nodes: WorkflowNode[];
    edges: WorkflowEdge[];
    selectedNodeId?: string;
    onSelectNode: (nodeId: string) => void;
    onClearSelection: () => void;
    onChangeEdges: (edges: WorkflowEdge[]) => void;
    onChangeNodePosition: (nodeId: string, position: WorkflowPosition) => void;
    layoutVersion: number;
}

const NODE_ICONS = {
    agent: Bot,
    condition: GitBranch,
    'human-check': UserCheck,
    'competitive-research': IconSearch,
};

function WorkflowGraphNode({ data, selected }: NodeProps<WorkflowFlowNode>) {
    const node = data.workflowNode!;
    const Icon = NODE_ICONS[node.type];

    return (
        <div
            data-testid={`workflow-node-${node.type}`}
            className={`workflow-canvas-node${selected ? ' workflow-canvas-node--selected' : ''}`}
        >
            <Handle type="target" position={Position.Top} className="workflow-flow-handle" />
            <GripVertical className="workflow-node-drag-handle" size={14} aria-hidden />
            <span className={`workflow-node-icon workflow-node-icon--${node.type}`}><Icon size={18} aria-hidden /></span>
            <span className="workflow-node-copy"><strong>{node.name}</strong><small>{node.description}</small>{node.type === 'agent' ? <small>{node.nodeCategory === 'REVIEW' ? '审查节点' : !node.nodeCategory && hasWorkflowFormOutput(node) ? '待分类节点' : '执行节点'} · {node.capabilities?.skills.length ?? 0} 个 Skills · {node.capabilities?.agents.length ?? 0} 个 Agents</small> : null}</span>
            {node.type === 'condition' ? (
                <>
                    <span className="workflow-branch-label workflow-branch-label--matched">满足</span>
                    <Handle id="matched" type="source" position={Position.Bottom} className="workflow-flow-handle workflow-flow-handle--matched" style={{ left: '34%' }} />
                    <span className="workflow-branch-label workflow-branch-label--fallback">否则</span>
                    <Handle id="fallback" type="source" position={Position.Bottom} className="workflow-flow-handle workflow-flow-handle--fallback" style={{ left: '66%' }} />
                </>
            ) : <Handle type="source" position={Position.Bottom} className="workflow-flow-handle" />}
        </div>
    );
}

function WorkflowSystemNode({ data }: NodeProps<WorkflowFlowNode>) {
    const start = data.boundary === 'start';
    const Icon = start ? Play : CircleStop;
    return (
        <div className={`workflow-system-node workflow-system-node--${start ? 'start' : 'end'}`} data-testid={`workflow-node-${start ? 'start' : 'end'}`}>
            {!start ? <Handle type="target" position={Position.Top} className="workflow-flow-handle" /> : null}
            <Icon size={16} aria-hidden />
            <strong>{start ? '开始' : '结束'}</strong>
            {start ? <Handle type="source" position={Position.Bottom} className="workflow-flow-handle" /> : null}
        </div>
    );
}

const NODE_TYPES = {
    agent: WorkflowGraphNode,
    condition: WorkflowGraphNode,
    'human-check': WorkflowGraphNode,
    'competitive-research': WorkflowGraphNode,
    system: WorkflowSystemNode,
};

export function WorkflowCanvas({ nodes, edges, selectedNodeId, onSelectNode, onClearSelection, onChangeEdges, onChangeNodePosition, layoutVersion }: WorkflowCanvasProps) {
    const [flowNodes, setFlowNodes, onNodesChange] = useNodesState<WorkflowFlowNode>([]);
    const flowInstance = useRef<ReactFlowInstance<WorkflowFlowNode, Edge> | null>(null);
    const reconnectingEdgeId = useRef<string>();
    const [selectedEdgeId, setSelectedEdgeId] = useState<string>();

    useEffect(() => {
        setFlowNodes(buildCanvasGraph(nodes, edges).nodes.map((node) => {
            if (node.data.workflowNode) return { ...node, selected: node.id === selectedNodeId };
            return node;
        }));
    }, [edges, nodes, selectedNodeId, setFlowNodes]);

    useEffect(() => {
        if (layoutVersion === 0) return;
        const frame = window.requestAnimationFrame(() => {
            void flowInstance.current?.fitView({ padding: 0.28, maxZoom: 1, duration: 240 });
        });
        return () => window.cancelAnimationFrame(frame);
    }, [layoutVersion]);

    const validConnection = useMemo(() => (connection: Connection | Edge) =>
        replaceWorkflowConnection(connection, edges, reconnectingEdgeId.current) !== null,
    [edges]);

    const connect = (connection: Connection) => {
        const next = replaceWorkflowConnection(connection, edges);
        if (next) onChangeEdges(next);
    };

    const reconnect = (oldEdge: Edge, connection: Connection) => {
        const next = replaceWorkflowConnection(connection, edges, oldEdge.id);
        if (next) onChangeEdges(next);
    };

    const selectedEdge = edges.find((edge) => edge.id === selectedEdgeId);
    const canvasEdges: Edge[] = buildCanvasGraph(nodes, edges).edges.map((edge) => ({
        ...edge,
        type: 'smoothstep',
        markerEnd: { type: MarkerType.ArrowClosed },
        selected: edge.id === selectedEdgeId,
        deletable: edge.source !== WORKFLOW_START_NODE_ID && edge.source !== WORKFLOW_END_NODE_ID && edge.target !== WORKFLOW_START_NODE_ID && edge.target !== WORKFLOW_END_NODE_ID,
        reconnectable: edge.source !== WORKFLOW_START_NODE_ID && edge.source !== WORKFLOW_END_NODE_ID && edge.target !== WORKFLOW_START_NODE_ID && edge.target !== WORKFLOW_END_NODE_ID ? 'target' : false,
    }));

    return (
        <div className="workflow-flow-canvas">
            <ReactFlow
                nodes={flowNodes}
                edges={canvasEdges}
                nodeTypes={NODE_TYPES}
                onInit={(instance) => { flowInstance.current = instance; }}
                onNodesChange={onNodesChange}
                onEdgesChange={(changes) => {
                    const removals = changes.filter((change) => change.type === 'remove');
                    if (!removals.length) return;
                    const next = applyEdgeChanges(removals, canvasEdges).filter((edge) => edge.source !== WORKFLOW_START_NODE_ID && edge.source !== WORKFLOW_END_NODE_ID && edge.target !== WORKFLOW_START_NODE_ID && edge.target !== WORKFLOW_END_NODE_ID);
                    setSelectedEdgeId(undefined);
                    onChangeEdges(next.map(({ id, source, sourceHandle, target, targetHandle }) => ({ id, source, sourceHandle, target, targetHandle })));
                }}
                onPaneClick={() => { setSelectedEdgeId(undefined); onClearSelection(); }}
                onNodeClick={(_event, node) => { setSelectedEdgeId(undefined); if (node.id !== WORKFLOW_START_NODE_ID && node.id !== WORKFLOW_END_NODE_ID) onSelectNode(node.id); }}
                onEdgeClick={(_event, edge) => { if (edges.some((item) => item.id === edge.id)) { setSelectedEdgeId(edge.id); onClearSelection(); } }}
                onNodeDragStop={(_event, node) => { if (node.id !== WORKFLOW_START_NODE_ID && node.id !== WORKFLOW_END_NODE_ID) onChangeNodePosition(node.id, node.position); }}
                onConnect={connect}
                onReconnect={reconnect}
                onReconnectStart={(_event, edge) => { reconnectingEdgeId.current = edge.id; }}
                onReconnectEnd={() => { reconnectingEdgeId.current = undefined; }}
                isValidConnection={validConnection}
                fitView
                fitViewOptions={{ padding: 0.28, maxZoom: 1 }}
                minZoom={0.45}
                maxZoom={1.5}
                defaultEdgeOptions={{ type: 'smoothstep', markerEnd: { type: MarkerType.ArrowClosed } }}
                aria-label="Workflow 编排画布"
            >
                <Background variant={BackgroundVariant.Dots} gap={20} size={1} />
                <Controls position="bottom-left" showInteractive={false} />
            </ReactFlow>
            {selectedEdge ? <button type="button" className="workflow-edge-delete" onClick={() => { onChangeEdges(edges.filter((edge) => edge.id !== selectedEdge.id)); setSelectedEdgeId(undefined); }}><Trash2 size={14} aria-hidden />删除连线</button> : null}
            <p className="workflow-system-boundary">开始与结束节点由系统维护 · 本期仅支持串行流程，请按执行顺序连接节点</p>
        </div>
    );
}
