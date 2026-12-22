import { describe, expect, it } from 'vitest';

import { buildCanvasGraph, createAutoEdge, createFlowNode, isValidWorkflowConnection, layoutWorkflowNodes, replaceWorkflowConnection } from './workflowGraph';

describe('workflow graph rules', () => {
    it('makes the whole node card draggable instead of requiring a tiny drag handle', () => {
        const node = createFlowNode({
            id: 'agent-1',
            type: 'agent',
            name: 'Agent 执行',
            description: '执行任务',
            position: { x: 160, y: 72 },
        }, 0, true);

        expect(node.dragHandle).toBeUndefined();
        expect(node.draggable).not.toBe(false);
    });

    it('connects a newly added node to the previous node', () => {
        expect(createAutoEdge(['agent-1', 'condition-2'], 'human-check-3')).toMatchObject({
            source: 'condition-2',
            target: 'human-check-3',
        });
    });

    it('does not create an edge for the first node', () => {
        expect(createAutoEdge([], 'agent-1')).toBeNull();
    });

    it('rejects duplicate edges, self loops and cycles', () => {
        const edges = [
            { id: 'agent-1-condition-2', source: 'agent-1', target: 'condition-2' },
            { id: 'condition-2-human-check-3', source: 'condition-2', target: 'human-check-3' },
        ];

        expect(isValidWorkflowConnection({ source: 'agent-1', target: 'condition-2' }, edges)).toBe(false);
        expect(isValidWorkflowConnection({ source: 'agent-1', target: 'agent-1' }, edges)).toBe(false);
        expect(isValidWorkflowConnection({ source: 'human-check-3', target: 'agent-1' }, edges)).toBe(false);
        expect(isValidWorkflowConnection({ source: 'agent-1', target: 'human-check-3' }, edges)).toBe(true);
    });

    it('replaces the occupied fallback branch without changing the matched branch', () => {
        const edges = [
            { id: 'matched', source: 'condition-1', sourceHandle: 'matched', target: 'agent-1' },
            { id: 'fallback', source: 'condition-1', sourceHandle: 'fallback', target: 'agent-2' },
        ];

        expect(replaceWorkflowConnection({ source: 'condition-1', sourceHandle: 'fallback', target: 'agent-3' }, edges)).toEqual([
            edges[0],
            expect.objectContaining({ source: 'condition-1', sourceHandle: 'fallback', target: 'agent-3' }),
        ]);
        expect(replaceWorkflowConnection({ source: 'condition-1', sourceHandle: 'fallback', target: 'agent-3' }, edges, 'fallback')).toEqual([
            edges[0],
            expect.objectContaining({ source: 'condition-1', sourceHandle: 'fallback', target: 'agent-3' }),
        ]);
    });

    it('adds parallel connections from ordinary nodes without replacing existing branches', () => {
        const first = replaceWorkflowConnection({ source: 'agent-1', target: 'agent-2' }, []);
        expect(first).not.toBeNull();
        const parallel = replaceWorkflowConnection({ source: 'agent-1', target: 'human-3' }, first!);
        expect(parallel).toEqual([
            expect.objectContaining({ source: 'agent-1', target: 'agent-2' }),
            expect.objectContaining({ source: 'agent-1', target: 'human-3' }),
        ]);
        expect(replaceWorkflowConnection({ source: 'agent-1', target: 'human-3' }, parallel!)).toBeNull();
    });

    it('rejects invalid branch reconnections and keeps the original graph unchanged', () => {
        const edges = [
            { id: 'upstream', source: 'agent-0', target: 'condition-1' },
            { id: 'matched', source: 'condition-1', sourceHandle: 'matched', target: 'agent-1' },
            { id: 'fallback', source: 'condition-1', sourceHandle: 'fallback', target: 'agent-2' },
        ];

        expect(replaceWorkflowConnection({ source: 'condition-1', sourceHandle: 'fallback', target: 'agent-0' }, edges, 'fallback')).toBeNull();
        expect(replaceWorkflowConnection({ source: 'condition-1', sourceHandle: 'matched', target: 'agent-3' }, edges, 'fallback')).toBeNull();
        expect(replaceWorkflowConnection({ source: 'condition-1', sourceHandle: 'fallback', target: 'agent-3' }, edges, 'missing')).toBeNull();
        expect(edges[2].target).toBe('agent-2');
    });

    it('renders explicit start and end boundaries around the saved business topology', () => {
        const graph = buildCanvasGraph([
            { id: 'agent-1', type: 'agent', name: 'Agent', description: '', position: { x: 160, y: 80 } },
            { id: 'condition-2', type: 'condition', name: '判断', description: '', position: { x: 160, y: 240 } },
            { id: 'human-3', type: 'human-check', name: '人工', description: '', position: { x: 420, y: 400 } },
        ], [
            { id: 'one', source: 'agent-1', target: 'condition-2' },
            { id: 'two', source: 'condition-2', sourceHandle: 'matched', target: 'human-3' },
        ]);

        expect(graph.nodes.map((node) => node.id)).toEqual(['__workflow_start__', 'agent-1', 'condition-2', 'human-3', '__workflow_end__']);
        expect(graph.edges).toEqual(expect.arrayContaining([
            expect.objectContaining({ source: '__workflow_start__', target: 'agent-1' }),
            expect.objectContaining({ source: 'human-3', target: '__workflow_end__' }),
        ]));
    });

    it('connects start directly to end for an empty workflow', () => {
        expect(buildCanvasGraph([], []).edges).toEqual([
            expect.objectContaining({ source: '__workflow_start__', target: '__workflow_end__' }),
        ]);
    });

    it('lays out workflow levels vertically and spreads condition branches horizontally', () => {
        const nodes = [
            { id: 'agent-1', type: 'agent' as const, name: 'Agent', description: '', position: { x: 720, y: 420 } },
            { id: 'condition-2', type: 'condition' as const, name: '判断', description: '', position: { x: 80, y: 80 } },
            { id: 'matched-3', type: 'human-check' as const, name: '通过', description: '', position: { x: 120, y: 620 } },
            { id: 'fallback-4', type: 'agent' as const, name: '回退', description: '', position: { x: 840, y: 120 } },
        ];
        const laidOut = layoutWorkflowNodes(nodes, [
            { id: 'one', source: 'agent-1', target: 'condition-2' },
            { id: 'two', source: 'condition-2', sourceHandle: 'matched', target: 'matched-3' },
            { id: 'three', source: 'condition-2', sourceHandle: 'fallback', target: 'fallback-4' },
        ]);
        const positions = Object.fromEntries(laidOut.map((node) => [node.id, node.position]));

        expect(positions['agent-1'].y).toBeLessThan(positions['condition-2'].y);
        expect(positions['condition-2'].y).toBeLessThan(positions['matched-3'].y);
        expect(positions['matched-3'].y).toBe(positions['fallback-4'].y);
        expect(positions['matched-3'].x).not.toBe(positions['fallback-4'].x);
        expect(laidOut.map(({ id, name, type }) => ({ id, name, type }))).toEqual(nodes.map(({ id, name, type }) => ({ id, name, type })));
    });

    it('keeps disconnected and cyclic nodes visible in deterministic fallback levels', () => {
        const nodes = [
            { id: 'one', type: 'agent' as const, name: 'One', description: '', position: { x: 0, y: 0 } },
            { id: 'two', type: 'agent' as const, name: 'Two', description: '', position: { x: 0, y: 0 } },
            { id: 'three', type: 'agent' as const, name: 'Three', description: '', position: { x: 0, y: 0 } },
        ];
        const laidOut = layoutWorkflowNodes(nodes, [
            { id: 'cycle-a', source: 'one', target: 'two' },
            { id: 'cycle-b', source: 'two', target: 'one' },
        ]);

        expect(laidOut).toHaveLength(3);
        expect(new Set(laidOut.map((node) => `${node.position.x}:${node.position.y}`)).size).toBe(3);
    });
});
