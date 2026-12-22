import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { createAbeeWorkflow, createScenarioForm, getScenarioVersion, SCENARIO_CATALOG, SCENARIO_PROFILES, upgradeScenarioForm, validateScenarioForm } from './workflowScenario';
import type { WorkflowOutputSchema } from './workflowTypes';
import { validateWorkflowForPublish } from './workflowValidation';
import { selectWorkflowOutputs, validateWorkflowOutputs, workflowOutputExample } from './workflowOutputs';

describe('Abee 配置合约', () => {
    it('提供可发布的五步配置、完整 12/6 字段、明确动作和互斥规则', () => {
        const graph = createAbeeWorkflow();
        expect(validateWorkflowForPublish(graph.nodes, graph.edges)).toBeNull();
        expect(graph.nodes.map(node => node.scenarioStep)).toEqual(['BASIC_INFO', 'CONTEXT', 'PLAN', 'COLLABORATION', 'REVIEW']);
        expect(graph.edges).toEqual(graph.nodes.slice(1).map((node, index) => ({ id: `abee_edge_${index + 1}`, source: graph.nodes[index].id, target: node.id })));
        expect(graph.nodes.every(node => node.type === 'agent' && node.stepGate?.mode === 'USER_CONFIRM')).toBe(true);
        expect(graph.nodes.map(node => node.stepGate?.action)).toEqual(['SAVE_BASIC_INFO', 'CONFIRM_CONTEXT', 'CONFIRM_PLAN', 'SUBMIT_REVIEW_MATERIALS', 'COMPLETE_TASK']);
        expect(graph.nodes.map(node => node.outputs?.map(output => [output.id, output.type, output.presentation, output.delivery ?? 'INLINE', output.required]))).toEqual([
            [['basic_info', 'FORM', 'FORM', 'INLINE', true]],
            [['context', 'JSON', 'CONTEXT_LIST', 'MATERIALS', true]],
            [['prd', 'MARKDOWN', 'DOCUMENT', 'MATERIALS', true], ['prototype', 'HTML', 'DOCUMENT', 'MATERIALS', false]],
            [['collaboration', 'FORM', 'FORM', 'INLINE', true], ['collaboration_notes', 'MARKDOWN', 'DOCUMENT', 'MATERIALS', false], ['review_pack', 'MARKDOWN', 'DOCUMENT', 'MATERIALS', true]],
            [['review_materials', 'JSON', 'REVIEW_MATERIALS', 'MATERIALS', false]],
        ]);
        expect(graph.nodes[0].outputSchema?.profile).toBe('ABEE_BASIC_INFO');
        expect(graph.nodes[3].outputSchema?.profile).toBe('ABEE_COLLABORATION');
        expect(graph.nodes[0].outputSchema?.fields).toHaveLength(12);
        expect(graph.nodes[3].outputSchema?.fields).toHaveLength(6);
        expect(graph.nodes[0].outputSchema?.fields.filter(field => field.aiReview)).toHaveLength(6);
        expect(graph.nodes[3].outputSchema?.fields.find(field => field.key === 'tsNotificationForms')).toMatchObject({ type: 'MULTI_SELECT', exclusiveOption: 'none' });
        expect(graph.nodes[3].outputs?.filter(output => output.type === 'MARKDOWN').map(output => output.id)).toEqual(['collaboration_notes', 'review_pack']);
        expect(graph.nodes[1].outputs?.[0].contextConfig).toEqual({ categories: ['BUSINESS_RULE', 'HISTORICAL_REQUIREMENT', 'PRODUCT_DOCUMENT'], requireReason: true, allowExclude: true, requireVerifiedForCitation: true });
        expect(graph.nodes[4].outputs?.[0].reviewConfig).toEqual({ sources: ['GENERATED', 'CONTEXT'], finalSelection: 'USER_SELECT', allowEmptyFinalSelection: true });
    });
    it('复制配置不共享嵌套对象，类型切换保留同格式独立声明', () => {
        const graph = createAbeeWorkflow(), next = createAbeeWorkflow();
        graph.nodes[0].outputSchema!.fields[0].label = '修改';
        expect(next.nodes[0].outputSchema?.fields[0].label).toBe('需求名称');
        expect(SCENARIO_PROFILES.ABEE_BASIC_INFO.fields[0].label).toBe('需求名称');
        expect(selectWorkflowOutputs(next.nodes[3], ['MARKDOWN'])).toHaveLength(2);
        expect(selectWorkflowOutputs(next.nodes[3], ['MARKDOWN', 'HTML'])).toHaveLength(3);
        expect(workflowOutputExample(next.nodes[3]).results.map(result => result.outputId)).toEqual(['collaboration', 'collaboration_notes', 'review_pack']);
    });
    it('字段建议可独立配置，保留共享目录的只读能力与全部业务字段元数据', () => {
        const graph = createAbeeWorkflow(), schema = graph.nodes[0].outputSchema!;
        schema.aiSuggestions = false;
        schema.fields = schema.fields.map(field => ({ ...field, aiSuggestions: field.key === 'title' }));
        expect(validateScenarioForm(schema)).toBeNull();
        expect(validateWorkflowForPublish(graph.nodes, graph.edges)).toBeNull();
        expect(SCENARIO_PROFILES.ABEE_BASIC_INFO.fields.every(field => field.aiSuggestions === undefined)).toBe(true);
        expect(schema.fields.find(field => field.key === 'actualProposer')!.aiReview).toBe(false);
    });
    it.each(['label', 'type', 'options', 'aiReview', 'optionsSource', 'targetField', 'required', 'extra'])('AI 开关例外不允许改变共享字段的 %s', (key) => {
        const schema = createAbeeWorkflow().nodes[0].outputSchema!;
        const field = schema.fields.find(field => field.key === 'priority')!;
        field.aiSuggestions = false;
        Object.assign(field, { [key]: key === 'options' ? ['P9'] : key === 'aiReview' || key === 'required' ? false : '被修改的元数据' });
        expect(validateScenarioForm(schema)).toBe('场景字段定义须与共享目录一致');
    });
    it.each(['false', 1, null])('非布尔的字段建议配置 %s 被拒绝', (flag) => {
        const schema = createAbeeWorkflow().nodes[0].outputSchema!;
        Object.assign(schema.fields[0], { aiSuggestions: flag });
        expect(validateScenarioForm(schema)).toBe('字段 AI 建议开关须为布尔值');
    });
    it('手动填写字段不能显式启用，不能通过改写能力标记变为可启用', () => {
        const schema = createAbeeWorkflow().nodes[0].outputSchema!;
        const field = schema.fields.find(field => field.key === 'actualProposer')!;
        field.aiSuggestions = true;
        expect(validateScenarioForm(schema)).toBe('手动填写字段不能开启 AI 建议');
        field.aiReview = true;
        expect(validateScenarioForm(schema)).toBe('场景字段定义须与共享目录一致');
    });
    it('多个文档使用独立 ID，同一节点表单仍限制为一份', () => {
        const node = createAbeeWorkflow().nodes[3];
        expect(validateWorkflowOutputs(node)).toBeNull();
        node.outputs!.push({ ...node.outputs![0], id: 'form_2' });
        expect(validateWorkflowOutputs(node)).not.toBeNull();
    });
});

it('restored field metadata does not depend on JSON property order', () => {
    const graph = createAbeeWorkflow();
    for (const node of graph.nodes) if (node.outputSchema) node.outputSchema.fields = node.outputSchema.fields.map(field => Object.fromEntries(Object.entries(field).reverse()) as typeof field);
    expect(validateWorkflowForPublish(graph.nodes, graph.edges)).toBeNull();
});

describe('场景字段目录版本', () => {
    const original = SCENARIO_CATALOG.ABEE_COLLABORATION;
    beforeEach(() => {
        const schema = structuredClone(SCENARIO_PROFILES.ABEE_COLLABORATION);
        schema.fields.push({ key: 'collaborationNote', label: '补充协作说明', type: 'TEXTAREA', required: false, aiReview: true });
        SCENARIO_CATALOG.ABEE_COLLABORATION = {
            ...structuredClone(original), latestVersion: 2,
            versions: { ...structuredClone(original.versions), '2': { schema, requiredFieldKeys: original.versions['1'].requiredFieldKeys } },
        };
    });
    afterEach(() => { SCENARIO_CATALOG.ABEE_COLLABORATION = original; });

    it('目录扩展不改变旧六项，无版本配置仍使用 v1 且不回填', () => {
        const schema = structuredClone(SCENARIO_PROFILES.ABEE_COLLABORATION);
        const before = structuredClone(schema);
        expect(getScenarioVersion('ABEE_COLLABORATION')).toBe(SCENARIO_CATALOG.ABEE_COLLABORATION.versions['1']);
        expect(validateScenarioForm(schema)).toBeNull();
        expect(schema).toEqual(before);
        expect(schema.profileVersion).toBeUndefined();
        expect(schema.fields).toHaveLength(6);
        expect(SCENARIO_PROFILES.ABEE_COLLABORATION.fields).toHaveLength(6);
    });

    it('新建选 latest 并固定版本，默认不自动加入可选字段，显式 v1 保持六项', () => {
        const latest = createScenarioForm('ABEE_COLLABORATION');
        expect(latest.profileVersion).toBe(2);
        expect(latest.fields).toHaveLength(6);
        expect(latest.fields.every(field => field.aiSuggestions === true)).toBe(true);
        expect(validateScenarioForm(latest)).toBeNull();
        expect(createScenarioForm('ABEE_COLLABORATION', 1).profileVersion).toBe(1);
        expect(createAbeeWorkflow().nodes[3].outputSchema?.profileVersion).toBe(2);
        latest.fields[0].options!.push('changed');
        expect(getScenarioVersion('ABEE_COLLABORATION', 2)!.schema.fields[0].options).toEqual(['yes', 'no']);
    });

    it('升级保留标题说明、顺序、开关和有效 AI 配置，只补当前版本必需字段', () => {
        const legacy = structuredClone(SCENARIO_PROFILES.ABEE_COLLABORATION);
        legacy.title = '自定义标题'; legacy.description = '自定义说明'; legacy.aiSuggestions = false;
        legacy.fields.reverse(); legacy.fields[1].aiSuggestions = true;
        const before = structuredClone(legacy);
        const upgraded = upgradeScenarioForm(legacy, 2);
        expect(upgraded).toMatchObject({ title: '自定义标题', description: '自定义说明', aiSuggestions: false, profileVersion: 2 });
        expect(upgraded.fields.map(field => field.key)).toEqual(legacy.fields.map(field => field.key));
        expect(upgraded.fields[1].aiSuggestions).toBe(true);
        expect(upgraded.fields[0].aiSuggestions).toBe(false);
        expect(upgraded.fields.some(field => field.key === 'collaborationNote')).toBe(false);
        expect(legacy).toEqual(before);
        expect(validateScenarioForm(upgraded)).toBeNull();

        const v2 = SCENARIO_CATALOG.ABEE_COLLABORATION.versions['2'];
        v2.requiredFieldKeys = [...v2.requiredFieldKeys, 'collaborationNote'];
        expect(upgradeScenarioForm(legacy, 2).fields[6]).toMatchObject({ key: 'collaborationNote', aiSuggestions: true });
    });

    it('升级使用新目录定义，去除不支持字段并关闭新版本禁止的 AI 建议', () => {
        const legacy = createScenarioForm('ABEE_COLLABORATION', 1);
        const v2 = SCENARIO_CATALOG.ABEE_COLLABORATION.versions['2'];
        v2.schema.fields = v2.schema.fields.filter(field => field.key !== 'gatepayContractChange');
        v2.requiredFieldKeys = v2.requiredFieldKeys.filter(key => key !== 'gatepayContractChange');
        v2.schema.fields[0].aiReview = false;
        const upgraded = upgradeScenarioForm(legacy, 2);
        expect(upgraded.fields).toHaveLength(5);
        expect(upgraded.fields[0]).toMatchObject({ key: 'promotion', aiReview: false, aiSuggestions: false });
        expect(validateScenarioForm(upgraded)).toBeNull();
        expect(legacy.fields).toHaveLength(6);
    });

    it('当前版本可选字段可加可删，必需字段、目录元数据和重复字段受约束', () => {
        const schema = createScenarioForm('ABEE_COLLABORATION');
        const optional = structuredClone(getScenarioVersion('ABEE_COLLABORATION', 2)!.schema.fields[6]);
        schema.fields.push({ ...optional, aiSuggestions: false });
        expect(validateScenarioForm(schema)).toBeNull();
        schema.fields.pop();
        expect(validateScenarioForm(schema)).toBeNull();
        schema.fields.push({ ...optional, label: '改写目录元数据' });
        expect(validateScenarioForm(schema)).toBe('场景字段定义须与共享目录一致');
        schema.fields.pop();
        schema.fields.push({ ...schema.fields[0] });
        expect(validateScenarioForm(schema)).toBe('场景表单字段不能重复');
        schema.fields = schema.fields.filter(field => field.key !== 'promotion');
        expect(validateScenarioForm(schema)).toBe('场景表单须保留全部约定字段');
    });

    it.each([0, -1, 1.5, 99, NaN, Infinity, null, '1'])('未知或非法场景版本 %s 不回退', (version) => {
        const schema = structuredClone(SCENARIO_PROFILES.ABEE_COLLABORATION);
        Object.assign(schema, { profileVersion: version });
        expect(getScenarioVersion('ABEE_COLLABORATION', version as number)).toBeUndefined();
        expect(validateScenarioForm(schema)).toBe('场景字段目录版本不可用');
        expect(() => createScenarioForm('ABEE_COLLABORATION', version as number)).toThrow('场景字段目录版本不可用');
        expect(() => upgradeScenarioForm(schema, version as number)).toThrow('场景字段目录版本不可用');
    });

    it('业务字段表单不能携带场景版本', () => {
        const schema: WorkflowOutputSchema = { mode: 'ENTITY_FIELDS', profileVersion: 1, targetType: 'REQUIREMENT', title: '业务字段', fields: [] };
        expect(validateScenarioForm(schema)).toBe('仅场景表单可以配置场景版本');
    });
});
