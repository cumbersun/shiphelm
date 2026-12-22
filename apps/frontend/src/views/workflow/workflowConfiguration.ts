import type { WorkflowEdge, WorkflowGraph, WorkflowNode, WorkflowSkillBinding } from './workflowTypes';
import { hasWorkflowFormOutput, normalizeFileOutputs } from './workflowOutputs';

function reserveId(base: string, occupied: Set<string>) {
    let id = base;
    let suffix = 1;
    while (occupied.has(id)) id = `${base}:${suffix++}`;
    occupied.add(id);
    return id;
}

/** 将旧配置适配为编辑视图；调用方仍保留原 graph 以支持仅保存元信息。 */
export function normalizeWorkflowNodeConfiguration(node: WorkflowNode, occupied = new Set([node.id])): WorkflowNode {
    const copy = structuredClone(node.type === 'agent' ? normalizeFileOutputs(node) : node);
    if (copy.type !== 'agent') return copy;
    if (!copy.nodeCategory && !hasWorkflowFormOutput(copy)) copy.nodeCategory = 'EXECUTION';
    const { agentId, agentVersion, agentScopeType: _scope, agentReadOnly: _readOnly, skillIds, ...configuration } = copy;
    if (configuration.capabilities) return configuration;

    const skills = (skillIds ?? []).map((skillId, index) => ({
        id: reserveId(`config:${node.id}:skill:${index}`, occupied),
        skillId,
    }));
    if (!agentId) return { ...configuration, capabilities: { skills, agents: [] } };
    return {
        ...configuration,
        instruction: '',
        capabilities: {
            skills: [],
            agents: [{
                id: reserveId(`config:${node.id}:agent`, occupied),
                name: node.name,
                description: node.description,
                instruction: node.instruction,
                sourceAgentId: agentId,
                ...(agentVersion ? { sourceAgentVersion: agentVersion } : {}),
                capabilities: { skills },
            }],
        },
    };
}

export function normalizeWorkflowGraphConfiguration(graph: WorkflowGraph): WorkflowGraph {
    const occupied = new Set(graph.nodes.map((node) => node.id));
    graph.nodes.forEach((node) => {
        node.capabilities?.skills.forEach((binding) => occupied.add(binding.id));
        node.capabilities?.agents.forEach((agent) => {
            occupied.add(agent.id);
            agent.capabilities.skills.forEach((binding) => occupied.add(binding.id));
        });
    });
    return {
        schemaVersion: 2,
        nodes: graph.nodes.map((node) => normalizeWorkflowNodeConfiguration(node, occupied)),
        edges: structuredClone(graph.edges),
    };
}

export function toWorkflowConfigurationGraph(nodes: WorkflowNode[], edges: WorkflowEdge[]): WorkflowGraph {
    return normalizeWorkflowGraphConfiguration({ nodes, edges });
}

export function selectWorkflowSkillBindings(
    current: WorkflowSkillBinding[],
    skillIds: string[],
    createId = () => `skill-${crypto.randomUUID()}`,
): WorkflowSkillBinding[] {
    const existing = new Map(current.map((binding) => [binding.skillId, binding]));
    return skillIds.map((skillId) => ({ ...(existing.get(skillId) ?? { id: createId(), skillId }) }));
}
