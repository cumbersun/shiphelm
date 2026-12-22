import { act, fireEvent, render, screen } from '@testing-library/react';
import type { Connection, Edge, EdgeChange } from '@xyflow/react';
import { describe, expect, it, vi } from 'vitest';

import { WorkflowCanvas } from './WorkflowCanvas';
import type { WorkflowEdge, WorkflowNode } from './workflowTypes';

interface MockFlowProps {
    edges: Edge[];
    isValidConnection: (connection: Connection) => boolean;
    onConnect: (connection: Connection) => void;
    onReconnect: (oldEdge: Edge, connection: Connection) => void;
    onReconnectStart: (event: unknown, edge: Edge) => void;
    onReconnectEnd: () => void;
    onEdgeClick: (event: unknown, edge: Edge) => void;
    onEdgesChange: (changes: EdgeChange[]) => void;
}

const flowMock = vi.hoisted(() => ({ props: null as MockFlowProps | null }));

vi.mock('@xyflow/react', async (importOriginal) => {
    const actual = await importOriginal<typeof import('@xyflow/react')>();
    return {
        ...actual,
        ReactFlow: (props: MockFlowProps) => {
            flowMock.props = props;
            return <div data-testid="workflow-react-flow" />;
        },
    };
});

const nodes: WorkflowNode[] = [
    { id: 'condition-1', type: 'condition', name: '判断', description: '', position: { x: 0, y: 0 } },
    { id: 'agent-1', type: 'agent', name: '满足', description: '', position: { x: 0, y: 180 } },
    { id: 'agent-2', type: 'agent', name: '否则', description: '', position: { x: 300, y: 180 } },
    { id: 'agent-3', type: 'agent', name: '新目标', description: '', position: { x: 600, y: 180 } },
];
const edges: WorkflowEdge[] = [
    { id: 'matched', source: 'condition-1', sourceHandle: 'matched', target: 'agent-1' },
    { id: 'fallback', source: 'condition-1', sourceHandle: 'fallback', target: 'agent-2' },
];

describe('WorkflowCanvas branch editing', () => {
    it('shows a delete action only for authored edges and removes the selected edge', () => {
        const onChangeEdges = vi.fn();
        render(<WorkflowCanvas nodes={nodes} edges={edges} onChangeEdges={onChangeEdges} onSelectNode={vi.fn()} onClearSelection={vi.fn()} onChangeNodePosition={vi.fn()} layoutVersion={0} />);
        const systemEdge = flowMock.props!.edges.find((edge) => edge.source === '__workflow_start__')!;
        expect(systemEdge.deletable).toBe(false);
        act(() => flowMock.props!.onEdgeClick({}, systemEdge));
        expect(screen.queryByRole('button', { name: '删除连线' })).toBeNull();

        act(() => flowMock.props!.onEdgeClick({}, flowMock.props!.edges.find((edge) => edge.id === 'fallback')!));
        expect(flowMock.props!.edges.find((edge) => edge.id === 'fallback')?.selected).toBe(true);
        fireEvent.click(screen.getByRole('button', { name: '删除连线' }));
        expect(onChangeEdges).toHaveBeenCalledWith([edges[0]]);
        expect(screen.queryByRole('button', { name: '删除连线' })).toBeNull();
    });

    it('handles keyboard removal without treating selection changes as graph edits', () => {
        const onChangeEdges = vi.fn();
        render(<WorkflowCanvas nodes={nodes} edges={edges} onChangeEdges={onChangeEdges} onSelectNode={vi.fn()} onClearSelection={vi.fn()} onChangeNodePosition={vi.fn()} layoutVersion={0} />);
        act(() => flowMock.props!.onEdgeClick({}, flowMock.props!.edges.find((edge) => edge.id === 'matched')!));
        flowMock.props!.onEdgesChange([{ id: 'matched', type: 'select', selected: true }]);
        expect(onChangeEdges).not.toHaveBeenCalled();
        flowMock.props!.onEdgesChange([{ id: 'matched', type: 'remove' }]);
        expect(onChangeEdges).toHaveBeenCalledWith([edges[1]]);
    });

    it('lets users redirect the occupied fallback handle without touching the matched branch', () => {
        const onChangeEdges = vi.fn();
        render(<WorkflowCanvas nodes={nodes} edges={edges} onChangeEdges={onChangeEdges} onSelectNode={vi.fn()} onClearSelection={vi.fn()} onChangeNodePosition={vi.fn()} layoutVersion={0} />);
        const props = flowMock.props!;
        const next: Connection = { source: 'condition-1', sourceHandle: 'fallback', target: 'agent-3', targetHandle: null };

        const branchEdges = props.edges.filter((edge) => edge.source === 'condition-1');
        expect(branchEdges.map((edge) => edge.sourceHandle)).toEqual(['matched', 'fallback']);
        expect(branchEdges.every((edge) => !('label' in edge))).toBe(true);
        expect(props.edges.find((edge) => edge.id === 'fallback')?.reconnectable).toBe('target');
        expect(props.isValidConnection(next)).toBe(true);
        props.onConnect(next);
        expect(onChangeEdges).toHaveBeenCalledWith([
            edges[0],
            expect.objectContaining({ source: 'condition-1', sourceHandle: 'fallback', target: 'agent-3' }),
        ]);

        props.onReconnectStart({}, props.edges.find((edge) => edge.id === 'fallback')!);
        expect(props.isValidConnection(next)).toBe(true);
        props.onReconnect(props.edges.find((edge) => edge.id === 'fallback')!, next);
        expect(onChangeEdges).toHaveBeenLastCalledWith([
            edges[0],
            expect.objectContaining({ source: 'condition-1', sourceHandle: 'fallback', target: 'agent-3' }),
        ]);
        props.onReconnectEnd();
    });
});
