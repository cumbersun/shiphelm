import { describe, expect, it } from 'vitest';

import type { WorkflowEdge, WorkflowNode } from './workflowTypes';
import { validateWorkflowForPublish, workflowPublishErrorMessage } from './workflowValidation';
import { createAbeeWorkflow } from './workflowScenario';

function node(overrides: Partial<WorkflowNode>): WorkflowNode {
    return {
        id: 'node-1', type: 'condition', name: '条件判断', description: '', position: { x: 0, y: 0 },
        conditionSource: 'UPSTREAM_OUTPUT', conditionInstruction: '结果为真', ...overrides,
    };
}

describe('workflow publish validation', () => {
    it.each(['agent', 'condition', 'human-check'] as const)('identifies an empty %s node name independently of Workflow metadata', (type) => {
        for (const name of ['', '   ']) {
            expect(validateWorkflowForPublish([node({ type, name, instruction: '执行' })], [])).toBe('请完善节点“未命名节点”：请填写节点名称');
        }
    });

    it('publishes V2 configuration with empty instructions and no execution-role requirements', () => {
        const configured = node({ type: 'agent', instruction: '', capabilities: { skills: [], agents: [{ id: 'member', name: '分析', description: '', instruction: '', capabilities: { skills: [] } }] } });
        expect(validateWorkflowForPublish([configured], [])).toBeNull();
        expect(validateWorkflowForPublish([{ ...configured, capabilities: { skills: [], agents: [] } }], [])).toBeNull();
    });

    it('validates member names, nested Skill references and graph-wide config IDs before publishing', () => {
        const configured = node({ type: 'agent', instruction: '', capabilities: { skills: [{ id: 'node-skill', skillId: 'search' }], agents: [{ id: 'member', name: '分析', description: '', capabilities: { skills: [{ id: 'member-skill', skillId: 'prd' }] } }] } });
        const blankName = structuredClone(configured);
        blankName.capabilities!.agents[0].name = ' ';
        expect(validateWorkflowForPublish([blankName], [])).toContain('Agent 名称');
        const missingSkill = structuredClone(configured);
        missingSkill.capabilities!.agents[0].capabilities.skills[0].skillId = '';
        expect(validateWorkflowForPublish([missingSkill], [])).toContain('Skill');
        const duplicate = structuredClone(configured);
        duplicate.capabilities!.agents[0].capabilities.skills[0].id = duplicate.id;
        expect(validateWorkflowForPublish([duplicate], [])).toContain('ID');
    });

    it.each(['四步流程', '调整步骤顺序', '调整合法动作', '调整产物组合', '调整上下文规则', '调整终态规则'])('带场景来源元数据的%s按通用规则发布', (change) => {
        const graph = createAbeeWorkflow();
        if (change === '四步流程') {
            graph.nodes.pop();
            graph.edges.pop();
        }
        if (change === '调整步骤顺序') {
            [graph.nodes[1], graph.nodes[2]] = [graph.nodes[2], graph.nodes[1]];
            graph.edges = graph.nodes.slice(1).map((item, index) => ({ id: `edge-${index}`, source: graph.nodes[index].id, target: item.id }));
        }
        if (change === '调整合法动作') graph.nodes[0].stepGate!.action = 'COMPLETE_TASK';
        if (change === '调整产物组合') graph.nodes[3].outputs!.pop();
        if (change === '调整上下文规则') graph.nodes[1].outputs![0].contextConfig!.requireVerifiedForCitation = false;
        if (change === '调整终态规则') graph.nodes[4].outputs![0].reviewConfig!.allowEmptyFinalSelection = false;
        expect(validateWorkflowForPublish(graph.nodes, graph.edges)).toBeNull();
    });

    it.each(['断连', '字段目录变更', '手动字段开启建议', '非法产物标识', '非法动作'])('场景来源元数据不绕过通用校验：%s', (change) => {
        const graph = createAbeeWorkflow();
        if (change === '断连') graph.edges.pop();
        if (change === '字段目录变更') graph.nodes[0].outputSchema!.fields.pop();
        if (change === '手动字段开启建议') graph.nodes[0].outputSchema!.fields.find(field => field.aiReview === false)!.aiSuggestions = true;
        if (change === '非法产物标识') graph.nodes[2].outputs![0].id = 'INVALID ID';
        if (change === '非法动作') Object.assign(graph.nodes[0].stepGate!, { action: 'AUTO_COMPLETE' });
        expect(validateWorkflowForPublish(graph.nodes, graph.edges)).not.toBeNull();
    });

    it('删减模板步骤后保留表单、独立字段 AI 开关及人工确认配置', () => {
        const graph = createAbeeWorkflow();
        graph.nodes.pop(); graph.edges.pop();
        const schema = graph.nodes[0].outputSchema!;
        schema.aiSuggestions = true;
        schema.fields.find(field => field.key === 'title')!.aiSuggestions = false;
        schema.fields.find(field => field.key === 'priority')!.aiSuggestions = true;
        expect(validateWorkflowForPublish(graph.nodes, graph.edges)).toBeNull();
        expect(schema.fields).toHaveLength(12);
        expect(graph.nodes[3].outputSchema!.fields).toHaveLength(6);
        expect(schema.fields.find(field => field.key === 'title')!.aiSuggestions).toBe(false);
        expect(schema.fields.find(field => field.key === 'priority')!.aiSuggestions).toBe(true);
        expect(schema.fields.find(field => field.key === 'actualProposer')!.aiReview).toBe(false);
        expect(schema.submitMode).toBe('USER_CONFIRM');
    });

    it('validates multiple output types and falls back to legacy single output', () => {
        const agent = node({ type: 'agent', instruction: '执行', outputType: 'TEXT' });
        expect(validateWorkflowForPublish([agent], [])).toBeNull();
        expect(validateWorkflowForPublish([{ ...agent, outputTypes: ['JSON', 'HTML'] }], [])).toBeNull();
        expect(validateWorkflowForPublish([{ ...agent, outputTypes: [] }], [])).toContain('请至少选择一种产物类型');
        expect(validateWorkflowForPublish([{ ...agent, outputTypes: ['TEXT', 'TEXT'] }], [])).toContain('输出类型不正确');
        expect(validateWorkflowForPublish([{ ...agent, outputTypes: ['TEXT', 'FORM'] }], [])).toContain('表单标题');
    });

    it('publishes review forms and execution nodes with multiple artifact types', () => {
        const review = node({ type: 'agent', name: '需求审查', nodeCategory: 'REVIEW', instruction: '核对需求', outputType: 'FORM', outputTypes: ['FORM'],
            outputs: [{ id: 'review_form', type: 'FORM', name: '审查字段', required: true }],
            outputSchema: { title: '审查字段', fields: [{ key: 'title', label: '标题', type: 'TEXT', required: true }] },
        });
        expect(validateWorkflowForPublish([review], [])).toBeNull();
        const execution: WorkflowNode = { ...review, nodeCategory: 'EXECUTION', outputType: 'TEXT', outputTypes: ['TEXT', 'MARKDOWN'], outputSchema: undefined, outputs: [{ id: 'note', type: 'TEXT', name: '说明', required: true }, { id: 'report', type: 'MARKDOWN', name: '报告', required: true }] };
        expect(validateWorkflowForPublish([execution], [])).toBeNull();
        const legacy = { ...review }; delete legacy.nodeCategory;
        expect(validateWorkflowForPublish([legacy], [])).toBeNull();
    });

    it('rejects form artifacts on explicitly classified execution nodes', () => {
        const execution = node({ type: 'agent', nodeCategory: 'EXECUTION', instruction: '生成分析', outputType: 'TEXT', outputTypes: ['TEXT'] });
        const patches: Partial<WorkflowNode>[] = [
            { outputType: 'FORM' },
            { outputTypes: ['TEXT', 'FORM'] },
            { outputs: [{ id: 'form', type: 'FORM', name: '字段表单', required: true }] },
        ];
        for (const patch of patches) expect(validateWorkflowForPublish([{ ...execution, ...patch }], [])).toContain('执行节点不支持字段表单产物');
    });

    it('publishes independently configured file and link rows and surfaces their configuration errors', () => {
        const execution = node({ type: 'agent', nodeCategory: 'EXECUTION', instruction: '生成交付材料', outputType: 'FILE', outputTypes: ['FILE', 'LINK'], outputs: [
            { id: 'document', type: 'FILE', name: '需求说明', required: true, fileConfig: { format: 'DOCX', fileNameRule: '需求说明_{编号}.docx' } },
            { id: 'preview', type: 'LINK', name: '原型预览', required: false, linkConfig: { purpose: '在线原型', addressRule: '团队成员可访问' } },
        ] });
        expect(validateWorkflowForPublish([execution], [])).toBeNull();
        const badFile = structuredClone(execution);
        Object.assign(badFile.outputs![0].fileConfig!, { format: 'EXE' });
        expect(validateWorkflowForPublish([badFile], [])).toBeTruthy();
        const badLink = structuredClone(execution);
        badLink.outputs![1].linkConfig!.addressRule = '字'.repeat(1001);
        expect(validateWorkflowForPublish([badLink], [])).toBeTruthy();
        const review = { ...execution, nodeCategory: 'REVIEW' as const };
        expect(validateWorkflowForPublish([review], [])).toContain('审查节点只能使用字段表单产物');
    });

    it('rejects unsupported node categories and review artifact combinations before publishing', () => {
        const review = node({ type: 'agent', name: '需求审查', nodeCategory: 'REVIEW', instruction: '核对需求', outputType: 'FORM', outputTypes: ['FORM'],
            outputs: [{ id: 'review_form', type: 'FORM', name: '审查字段', required: true }],
            outputSchema: { title: '审查字段', fields: [{ key: 'title', label: '标题', type: 'TEXT', required: true }] },
        });
        expect(validateWorkflowForPublish([Object.assign({}, review, { nodeCategory: 'UNKNOWN' })], [])).toContain('节点类型不正确');
        for (const patch of [
            { outputTypes: ['FORM', 'MARKDOWN'] },
            { outputType: 'TEXT' },
            { outputTypes: [] },
            { outputs: [...review.outputs!, { id: 'report', type: 'MARKDOWN', name: '报告', required: true }] },
        ]) {
            expect(validateWorkflowForPublish([Object.assign({}, review, patch)], [])).toContain('审查节点只能使用字段表单产物');
        }
        for (const type of ['condition', 'human-check'] as const) {
            expect(validateWorkflowForPublish([{ ...review, type }], [])).toContain('节点类型不正确');
        }
    });
    it('ordinary forms accept independent field switches and reject invalid or manual-only AI settings', () => {
        const agent = node({ type: 'agent', instruction: '执行', outputType: 'FORM', outputSchema: {
            title: '字段表单', aiSuggestions: false, fields: [{ key: 'title', label: '名称', type: 'TEXT', required: true, aiReview: true, aiSuggestions: true }],
        } });
        expect(validateWorkflowForPublish([agent], [])).toBeNull();
        for (const invalid of ['false', 0, null]) {
            const copy = structuredClone(agent);
            Object.assign(copy.outputSchema!.fields[0], { aiSuggestions: invalid });
            expect(validateWorkflowForPublish([copy], [])).toContain('字段 AI 建议开关须为布尔值');
        }
        const invalidGlobal = structuredClone(agent); Object.assign(invalidGlobal.outputSchema!, { aiSuggestions: 'true' });
        expect(validateWorkflowForPublish([invalidGlobal], [])).toContain('表单 AI 建议开关须为布尔值');
        const manual = structuredClone(agent); manual.outputSchema!.fields[0].aiReview = false;
        expect(validateWorkflowForPublish([manual], [])).toContain('手动填写字段不能开启 AI 建议');
        manual.outputSchema!.fields[0].aiSuggestions = false;
        expect(validateWorkflowForPublish([manual], [])).toBeNull();
    });
    it('rejects parallel ordinary-node branches for this release', () => {
        const agent = (id: string): WorkflowNode => node({ id, type: 'agent', name: id, instruction: '执行', outputType: 'TEXT' });
        const nodes = [agent('agent-1'), agent('agent-2'), agent('agent-3'), agent('agent-4')];
        const edges: WorkflowEdge[] = [
            { id: 'e1', source: 'agent-1', target: 'agent-2' },
            { id: 'e2', source: 'agent-1', target: 'agent-3' },
            { id: 'e3', source: 'agent-2', target: 'agent-4' },
            { id: 'e4', source: 'agent-3', target: 'agent-4' },
        ];

        expect(validateWorkflowForPublish(nodes, edges)).toBe('本期仅支持串行流程，请将节点按顺序连接');
    });
    it('blocks a condition node without both branch connections', () => {
        const nodes = [node({}), node({ id: 'next-1', type: 'agent', name: '执行' })];
        const edges: WorkflowEdge[] = [{ id: 'edge-1', source: 'node-1', sourceHandle: 'matched', target: 'next-1' }];

        expect(validateWorkflowForPublish(nodes, edges)).toBe('本期仅支持串行流程，请将节点按顺序连接');
    });

    it('blocks a human check without its instruction and identifies the node', () => {
        const nodes = [node({ id: 'check-1', type: 'human-check', name: '人工 Check', conditionSource: undefined, conditionInstruction: undefined, reviewer: 'CURRENT_OWNER', timeout: '48H', timeoutAction: 'REMIND_AND_PAUSE' })];

        expect(validateWorkflowForPublish(nodes, [])).toBe('请完善节点“人工 Check”：请配置检查指令');
    });

    it('requires a selected member for specified-user review', () => {
        const check = node({ id: 'check-1', type: 'human-check', name: '人工 Check', reviewer: 'SPECIFIED_USER', checkInstruction: '检查结果', timeout: '48H', timeoutAction: 'REMIND_AND_PAUSE' });
        expect(validateWorkflowForPublish([check], [])).toBe('人工检查仅支持当前任务负责人');
        expect(validateWorkflowForPublish([{ ...check, reviewerUserId: 'user-2' }], [])).toBe('人工检查仅支持当前任务负责人');
    });

    it('leaves referenced Agent availability to the publish API', () => {
        const nodes = [node({ id: 'agent-1', type: 'agent', name: 'Agent 执行', conditionSource: undefined, conditionInstruction: undefined, agentId: 'missing-agent', instruction: '执行', outputType: 'TEXT' })];

        expect(validateWorkflowForPublish(nodes, [])).toBeNull();
    });

    it('identifies an Agent with a blank instruction before opening publish', () => {
        const nodes = [node({ id: 'agent-1', type: 'agent', name: 'Agent · 质量测试', instruction: '   ', outputType: 'TEXT' })];

        expect(validateWorkflowForPublish(nodes, [])).toBe('请完善节点“Agent · 质量测试”：请在“指令”中填写执行要求');
    });

    it('turns the backend missing-instruction response into an actionable node hint', () => {
        const nodes = [node({ id: 'agent-1', type: 'agent', name: 'Agent · 质量测试' })];

        expect(workflowPublishErrorMessage('agent node must configure instruction: node "agent-1" field "instruction"', nodes)).toBe('请完善节点“Agent · 质量测试”：请在“指令”中填写执行要求');
        expect(workflowPublishErrorMessage('agent node must configure instruction: node "missing" field "instruction"', nodes)).toBe('Agent 节点缺少指令，请返回编辑器补充后重试');
        expect(workflowPublishErrorMessage('所选流程节点不可用', nodes)).toBe('所选流程节点不可用');
        expect(workflowPublishErrorMessage('workflow binding target is invalid or unavailable', nodes)).toBe('所选流程或节点已不可用，请重新选择当前可用的流程节点后发布');
    });
});
