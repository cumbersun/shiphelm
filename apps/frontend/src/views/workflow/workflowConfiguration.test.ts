import { describe, expect, it } from 'vitest';

import { normalizeWorkflowGraphConfiguration, normalizeWorkflowNodeConfiguration, selectWorkflowSkillBindings, toWorkflowConfigurationGraph } from './workflowConfiguration';
import { normalizeFileOutputs } from './workflowOutputs';
import type { WorkflowGraph, WorkflowNode } from './workflowTypes';

function legacyNode(patch: Partial<WorkflowNode> = {}): WorkflowNode {
    return {
        id: 'node-plan', type: 'agent', name: '方案设计', description: '原节点说明', position: { x: 10, y: 20 },
        instruction: '原指令', skillIds: ['skill-prd'], outputType: 'MARKDOWN',
        outputs: [{ id: 'prd', type: 'MARKDOWN', name: '需求方案', required: true }],
        stepGate: { mode: 'USER_CONFIRM', actionLabel: '确认方案', action: 'CONFIRM_PLAN' },
        ...patch,
    };
}

describe('Workflow configuration compatibility', () => {
    it('adapts a referenced V1 Agent into an independent member without duplicating its instruction or Skills', () => {
        const original = legacyNode({ agentId: 'library-product', agentVersion: '1.2.0', agentReadOnly: true });
        const before = structuredClone(original);
        const node = normalizeWorkflowNodeConfiguration(original);

        expect(original).toEqual(before);
        expect(node).toMatchObject({ id: original.id, name: original.name, description: original.description, position: original.position, instruction: '', outputs: normalizeFileOutputs(original).outputs, stepGate: original.stepGate });
        expect(node.capabilities?.skills).toEqual([]);
        expect(node.capabilities?.agents).toHaveLength(1);
        expect(node.capabilities?.agents[0]).toMatchObject({ name: original.name, description: original.description, sourceAgentId: 'library-product', sourceAgentVersion: '1.2.0', instruction: '原指令', capabilities: { skills: [{ skillId: 'skill-prd' }] } });
        expect(node).not.toHaveProperty('agentId');
        expect(node).not.toHaveProperty('agentReadOnly');
        expect(node).not.toHaveProperty('skillIds');
        expect(normalizeWorkflowNodeConfiguration(original)).toEqual(node);
    });

    it('keeps an inline legacy node instruction and Skills at node level', () => {
        const node = normalizeWorkflowNodeConfiguration(legacyNode());
        expect(node.instruction).toBe('原指令');
        expect(node.capabilities).toMatchObject({ skills: [{ skillId: 'skill-prd' }], agents: [] });
    });

    it('preserves unclassified legacy form nodes and explicit review classification on round-trip', () => {
        const original = legacyNode({ outputType: 'FORM', outputs: [{ id: 'requirement-form', type: 'FORM', name: '需求信息', required: true }], outputSchema: {
            title: '需求信息', fields: [{ key: 'title', label: '标题', type: 'TEXT', required: true }],
        } });
        const legacyForm = normalizeWorkflowNodeConfiguration(original);
        expect(legacyForm.nodeCategory).toBeUndefined();
        expect(legacyForm.outputSchema).toEqual(original.outputSchema);
        expect(legacyForm.outputs).toEqual(original.outputs);
        expect(normalizeWorkflowNodeConfiguration(legacyNode()).nodeCategory).toBe('EXECUTION');
        expect(original).not.toHaveProperty('nodeCategory');

        const review: WorkflowNode = { ...legacyForm, nodeCategory: 'REVIEW', outputTypes: ['FORM'] };
        const graph = toWorkflowConfigurationGraph([review], []);
        expect(graph.nodes[0]).toEqual(review);
        expect(normalizeWorkflowGraphConfiguration(JSON.parse(JSON.stringify(graph)))).toEqual(graph);
    });

    it('deep-copies existing V2 config, preserves stable IDs and keeps different layers isolated', () => {
        const node = normalizeWorkflowNodeConfiguration(legacyNode({ agentId: 'source' }));
        node.capabilities!.skills = [{ id: 'node-skill', skillId: 'skill-prd' }];
        const graph: WorkflowGraph = { schemaVersion: 2, nodes: [node], edges: [] };
        const copy = normalizeWorkflowGraphConfiguration(graph);
        expect(copy).toEqual(graph);
        copy.nodes[0].capabilities!.agents[0].instruction = '修改成员';
        copy.nodes[0].capabilities!.agents[0].capabilities.skills.length = 0;
        expect(graph.nodes[0].capabilities!.agents[0].instruction).toBe('原指令');
        expect(graph.nodes[0].capabilities!.agents[0].capabilities.skills).toHaveLength(1);
        expect(copy.nodes[0].capabilities!.skills).toEqual([{ id: 'node-skill', skillId: 'skill-prd' }]);
    });

    it('upgrades a mixed-node graph without losing edges, outputs, field AI settings or review configuration', () => {
        const original: WorkflowGraph = {
            nodes: [legacyNode({ outputType: 'FORM', outputs: [{ id: 'form', type: 'FORM', name: '字段', required: true }], outputSchema: { title: '字段', fields: [{ key: 'title', label: '标题', type: 'TEXT', required: true, aiSuggestions: false }] } }), { id: 'check', type: 'human-check', name: '检查', description: '', position: { x: 10, y: 60 }, reviewer: 'CURRENT_OWNER', checkInstruction: '检查说明', timeout: '48H', timeoutAction: 'REMIND_AND_PAUSE' }],
            edges: [{ id: 'edge', source: 'node-plan', target: 'check' }],
        };
        const next = toWorkflowConfigurationGraph(original.nodes, original.edges);
        expect(next.schemaVersion).toBe(2);
        expect(next.edges).toEqual(original.edges);
        expect(next.nodes[1]).toEqual(original.nodes[1]);
        expect(next.nodes[0].outputSchema).toEqual(original.nodes[0].outputSchema);
        expect(next.nodes[0].outputs).toEqual(normalizeFileOutputs(original.nodes[0]).outputs);
        expect(next.nodes[0].stepGate).toEqual(original.nodes[0].stepGate);
        expect(JSON.parse(JSON.stringify(next))).toEqual(next);
    });

    it('avoids generated legacy IDs colliding with existing graph objects', () => {
        const first = normalizeWorkflowNodeConfiguration(legacyNode({ agentId: 'source' }));
        const occupied = first.capabilities!.agents[0].id;
        const graph = normalizeWorkflowGraphConfiguration({ nodes: [legacyNode({ agentId: 'source' }), { id: occupied, type: 'condition', name: '判断', description: '', position: { x: 0, y: 0 } }], edges: [] });
        const ids = [...graph.nodes.map((n) => n.id), graph.nodes[0].capabilities!.agents[0].id, ...graph.nodes[0].capabilities!.agents[0].capabilities.skills.map((s) => s.id)];
        expect(new Set(ids).size).toBe(ids.length);
        expect(normalizeWorkflowGraphConfiguration({ nodes: [legacyNode({ agentId: 'source' }), { id: occupied, type: 'condition', name: '判断', description: '', position: { x: 0, y: 0 } }], edges: [] })).toEqual(graph);
    });

    it('retains Skill binding identity on reorder and creates independent bindings for newly selected assets', () => {
        const bindings = [{ id: 'binding-a', skillId: 'a' }, { id: 'binding-b', skillId: 'b' }];
        const selected = selectWorkflowSkillBindings(bindings, ['b', 'c'], () => 'binding-c');
        expect(selected).toEqual([{ id: 'binding-b', skillId: 'b' }, { id: 'binding-c', skillId: 'c' }]);
        expect(bindings).toHaveLength(2);
    });
});


it.each(['agent', 'human-check'] as const)('preserves %s conversation policy through serialization and isolated copying', (type) => {
    const original = legacyNode({ type, conversationPolicy: { allowMultiple: true } });
    const graph = toWorkflowConfigurationGraph([original], []);
    const restored = normalizeWorkflowGraphConfiguration(JSON.parse(JSON.stringify(graph)));
    expect(restored.nodes[0].conversationPolicy?.allowMultiple).toBe(true);
    restored.nodes[0].conversationPolicy!.allowMultiple = false;
    expect(original.conversationPolicy?.allowMultiple).toBe(true);
    expect(normalizeWorkflowNodeConfiguration(legacyNode({ type })).conversationPolicy?.allowMultiple ?? false).toBe(false);
});

it.each(['TEXT', 'MARKDOWN', 'HTML'] as const)('editor serializes %s as FILE with stable identity and rules', (type) => {
    const original = legacyNode({ outputs: [{ id: 'original-id', name: '文档', type, instructions: '主方案输出 md，可生成 html', required: true }] });
    const graph = toWorkflowConfigurationGraph([original], []);
    expect(graph.nodes[0]).toMatchObject({ outputType: 'FILE', outputTypes: ['FILE'], outputs: [{ id: 'original-id', name: '文档', type: 'FILE', delivery: 'MATERIALS', instructions: '主方案输出 md，可生成 html', required: true }] });
    expect(original.outputs?.[0].type).toBe(type);
});

it('file migration leaves human checks, forms and JSON protocols unchanged', () => {
    const human = { ...legacyNode(), type: 'human-check' as const, outputs: undefined, outputType: undefined };
    expect(normalizeFileOutputs(human)).toBe(human);
    for (const type of ['FORM', 'JSON'] as const) {
        const node = legacyNode({ outputs: [{ id: 'stable', type, name: '原配置', required: true }] });
        expect(normalizeFileOutputs(node)).toBe(node);
    }
});

it('normalizes an existing FILE declaration delivery without dropping format constraints', () => {
    const node = legacyNode({ outputs: [{ id: 'file', type: 'FILE', name: '文件', required: true, delivery: 'INLINE', fileConfig: { format: 'PDF' } }] });
    expect(normalizeFileOutputs(node).outputs?.[0]).toEqual({ ...node.outputs![0], delivery: 'MATERIALS' });
});
