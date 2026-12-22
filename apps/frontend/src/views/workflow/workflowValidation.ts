import type { WorkflowEdge, WorkflowNode, WorkflowOutputSchema, WorkflowSkillBinding } from './workflowTypes';

import { validateScenarioForm } from './workflowScenario';

import { hasWorkflowFormOutput, validateWorkflowOutputs } from './workflowOutputs';

const VALID_OUTPUT_TYPES = new Set(['TEXT', 'MARKDOWN', 'JSON', 'HTML', 'FILE', 'LINK', 'FORM']);
const VALID_FORM_FIELD_TYPES = new Set(['TEXT', 'TEXTAREA', 'SINGLE_SELECT', 'MULTI_SELECT', 'NUMBER', 'DATE', 'BOOLEAN']);

function nodeError(node: WorkflowNode, message: string) {
    return `请完善节点“${node.name.trim() || '未命名节点'}”：${message}`;
}

function validateCapabilities(node: WorkflowNode, configIds: Set<string>) {
    if (!node.capabilities) return null;
    const claimId = (id: string) => {
        if (!id?.trim() || configIds.has(id)) return false;
        configIds.add(id);
        return true;
    };
    const validateSkills = (skills: WorkflowSkillBinding[]) => {
        if (!Array.isArray(skills)) return nodeError(node, '能力配置缺少 Skills 列表');
        for (const binding of skills) {
            if (!claimId(binding.id)) return nodeError(node, '能力配置 ID 为空或重复');
            if (!binding.skillId?.trim()) return nodeError(node, '请选择有效的 Skill');
        }
        return null;
    };
    const skillError = validateSkills(node.capabilities.skills);
    if (skillError) return skillError;
    if (!Array.isArray(node.capabilities.agents)) return nodeError(node, '能力配置缺少 Agents 列表');
    for (const agent of node.capabilities.agents) {
        if (!claimId(agent.id)) return nodeError(node, 'Agent 配置 ID 为空或重复');
        if (!agent.name?.trim()) return nodeError(node, '请填写 Agent 名称');
        if (agent.sourceAgentVersion && !agent.sourceAgentId?.trim()) return nodeError(node, 'Agent 来源版本缺少来源 Agent');
        if (!agent.capabilities) return nodeError(node, 'Agent 缺少能力配置');
        const agentSkillsError = validateSkills(agent.capabilities.skills);
        if (agentSkillsError) return agentSkillsError;
    }
    return null;
}

function validateOutputSchema(node: WorkflowNode, schema?: WorkflowOutputSchema) {
    if (!(node.outputTypes ?? [node.outputType || 'TEXT']).includes('FORM')) return null;
    if (!schema || !schema.title?.trim()) return nodeError(node, '请配置表单标题');
    if (schema.mode === 'ENTITY_FIELDS' && (!['REQUIREMENT', 'BUG', 'WORK_ITEM', 'MISSION'].includes(schema.targetType || '') || schema.submitMode !== 'USER_CONFIRM')) return nodeError(node, '请选择有效对象并使用用户确认提交');
    const profileError = validateScenarioForm(schema);
    if (profileError) return nodeError(node, profileError);
    if (schema.fields.length > 30) return nodeError(node, '表单字段不能超过 30 个');
    if (new Set(schema.fields.map((field) => field.key)).size !== schema.fields.length) return nodeError(node, '表单字段不能重复');
    if (schema.fields.length === 0) return nodeError(node, '请至少配置一个表单字段');
    for (const field of schema.fields) {
        if (!field.key.trim() || !/^[a-z][A-Za-z0-9_]{0,127}$/.test(field.key.trim())) return nodeError(node, `表单字段 Key“${field.key}”格式不正确`);
        if (!field.label.trim()) return nodeError(node, '请配置表单字段名称');
        if (!VALID_FORM_FIELD_TYPES.has(field.type)) return nodeError(node, '表单字段类型不正确');
        if ((field.type === 'SINGLE_SELECT' || field.type === 'MULTI_SELECT') && !(field.options ?? []).length && !field.optionsSource) return nodeError(node, `字段“${field.label}”请配置选项`);
    }
    return null;
}

export function validateWorkflowForPublish(nodes: WorkflowNode[], edges: WorkflowEdge[]) {
    if (!nodes.length) return '请先添加至少一个业务节点';

    const nodeIds = new Set(nodes.map((node) => node.id));
    if (nodeIds.size !== nodes.length || nodes.some((node) => !node.id.trim())) return '节点 ID 为空或重复';
    const configIds = new Set(nodeIds);
    const incoming = new Map(nodes.map((node) => [node.id, 0]));
    const outgoing = new Map(nodes.map((node) => [node.id, [] as string[]]));
    const conditionBranches = new Map<string, Set<string>>();
    const edgeKeys = new Set<string>();

    for (const edge of edges) {
        if (!nodeIds.has(edge.source) || !nodeIds.has(edge.target) || edge.source === edge.target) return '请检查流程连线：存在无效连线';
        const key = `${edge.source}\u0000${edge.sourceHandle ?? ''}\u0000${edge.target}\u0000${edge.targetHandle ?? ''}`;
        if (edgeKeys.has(key)) return '请检查流程连线：存在重复连线';
        edgeKeys.add(key);
        const source = nodes.find((node) => node.id === edge.source)!;
        if (source.type === 'condition') {
            if (edge.sourceHandle !== 'matched' && edge.sourceHandle !== 'fallback') return nodeError(source, '出口分支未配置');
            const branches = conditionBranches.get(source.id) ?? new Set<string>();
            if (branches.has(edge.sourceHandle)) return nodeError(source, `“${edge.sourceHandle === 'matched' ? '满足' : '否则'}”分支存在重复连线`);
            branches.add(edge.sourceHandle);
            conditionBranches.set(source.id, branches);
        } else if (edge.sourceHandle) {
            return nodeError(source, '普通节点不能配置条件分支出口');
        }
        incoming.set(edge.target, (incoming.get(edge.target) ?? 0) + 1);
        outgoing.get(edge.source)?.push(edge.target);
    }

    const serialUnsupported = nodes.some(n => n.type === 'condition' || (incoming.get(n.id) || 0) > 1 || (outgoing.get(n.id)?.length || 0) > 1);
    const roots = nodes.filter((node) => incoming.get(node.id) === 0);
    if (roots.length !== 1) return '请检查流程连线：节点必须连接成一条完整流程';
    const queue = roots.map((node) => node.id);
    let visited = 0;
    while (queue.length) {
        const nodeId = queue.shift()!;
        visited += 1;
        for (const target of outgoing.get(nodeId) ?? []) {
            const nextIncoming = (incoming.get(target) ?? 0) - 1;
            incoming.set(target, nextIncoming);
            if (nextIncoming === 0) queue.push(target);
        }
    }
    if (visited !== nodes.length) return '请检查流程连线：存在未接入流程或循环连线';

    for (const node of nodes) {
        if (!node.name.trim()) return nodeError(node, '请填写节点名称');
        if (node.nodeCategory !== undefined) {
            if (node.type !== 'agent' || !['REVIEW', 'EXECUTION'].includes(node.nodeCategory)) return nodeError(node, '节点类型不正确');
            if (node.nodeCategory === 'REVIEW') {
                const outputTypes = node.outputTypes ?? [node.outputType];
                if (outputTypes.length !== 1 || outputTypes[0] !== 'FORM' || (node.outputType !== undefined && node.outputType !== 'FORM') || node.outputs?.some((output) => output.type !== 'FORM')) return nodeError(node, '审查节点只能使用字段表单产物');
            }
            if (node.nodeCategory === 'EXECUTION' && hasWorkflowFormOutput(node)) return nodeError(node, '执行节点不支持字段表单产物');
        }
        if (node.type === 'agent') {
            const capabilitiesError = validateCapabilities(node, configIds);
            if (capabilitiesError) return capabilitiesError;
            if (!node.capabilities && !node.instruction?.trim()) return nodeError(node, '请在“指令”中填写执行要求');
            const outputTypes = node.outputTypes ?? [node.outputType || 'TEXT'];
            if (!outputTypes.length) return nodeError(node, '请至少选择一种产物类型');
            if (outputTypes.some((type) => !VALID_OUTPUT_TYPES.has(type)) || new Set(outputTypes).size !== outputTypes.length) return nodeError(node, '输出类型不正确');
            const declarationError = validateWorkflowOutputs(node);
            if (declarationError) return nodeError(node, declarationError);
            const outputError = validateOutputSchema(node, node.outputSchema);
            if (outputError) return outputError;
        }
        if (node.type === 'competitive-research') {
            if (node.capabilities || node.agentId || node.skillIds?.length) return nodeError(node, '竞品调研不配置 AI 会话能力');
            if (node.outputs?.length !== 2 || !node.outputs.some(o => o.id === 'report') || !node.outputs.some(o => o.id === 'evidence-images') || node.outputs.some(o => o.type !== 'FILE')) return nodeError(node, '请保留竞品报告和证据图片两个文件产物');
            const issue = validateWorkflowOutputs(node);
            if (issue) return nodeError(node, issue);
        }
        if (node.type === 'condition') return '本期仅支持串行流程，请将节点按顺序连接';
        if (node.type === 'human-check') {
            if (!node.reviewer?.trim()) return nodeError(node, '请配置检查人');
            if (!['CURRENT_OWNER', 'WORKFLOW_STARTER', 'SPECIFIED_USER'].includes(node.reviewer)) return nodeError(node, '检查人类型不正确');
            if (node.reviewer !== 'CURRENT_OWNER') return '人工检查仅支持当前任务负责人';
            if (!node.checkInstruction?.trim()) return nodeError(node, '请配置检查指令');
            if (!node.timeout?.trim() || !node.timeoutAction?.trim()) return nodeError(node, '请配置超时处理');
        }
    }
    if (serialUnsupported) return '本期仅支持串行流程，请将节点按顺序连接';
    return null;
}

export function workflowPublishErrorMessage(message: string, nodes: WorkflowNode[]) {
    if (message.includes('workflow binding target is invalid or unavailable')) return '所选流程或节点已不可用，请重新选择当前可用的流程节点后发布';
    const missingInstruction = /^agent node must configure instruction: node "([^"]+)" field "instruction"$/.exec(message);
    if (!missingInstruction) return message;
    const node = nodes.find((item) => item.id === missingInstruction[1]);
    return node ? nodeError(node, '请在“指令”中填写执行要求') : 'Agent 节点缺少指令，请返回编辑器补充后重试';
}
