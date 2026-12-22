import profilesJSON from '../../../../backend/internal/workflowoutput/profiles.json';
import type { WorkflowBusinessAction, WorkflowGraph, WorkflowNode, WorkflowOutputDeclaration, WorkflowOutputSchema, WorkflowScenarioStep } from './workflowTypes';
import { workflowFieldAISuggestionsEnabled } from './workflowFormAISuggestions';

// Shared scenario definitions describe drafts; they are not generic write mappings.
export type WorkflowScenarioProfile = NonNullable<WorkflowOutputSchema['profile']>;
export interface WorkflowScenarioVersion {
    schema: WorkflowOutputSchema;
    requiredFieldKeys: string[];
}
export interface WorkflowScenarioCatalogEntry {
    label: string;
    legacyVersion: number;
    latestVersion: number;
    versions: Record<string, WorkflowScenarioVersion>;
}
export const SCENARIO_CATALOG = profilesJSON as unknown as Record<WorkflowScenarioProfile, WorkflowScenarioCatalogEntry>;
// 兼容旧调用方；始终指向旧配置所属版本，不能随 latestVersion 漂移。
export const SCENARIO_PROFILES = Object.fromEntries(Object.entries(SCENARIO_CATALOG).map(([profile, entry]) => [profile, entry.versions[String(entry.legacyVersion)].schema])) as Record<WorkflowScenarioProfile, WorkflowOutputSchema>;

export function getScenarioVersion(profile: WorkflowScenarioProfile, version?: number): WorkflowScenarioVersion | undefined {
    const entry = SCENARIO_CATALOG[profile];
    const resolved = version === undefined ? entry?.legacyVersion : version;
    return entry && Number.isSafeInteger(resolved) && resolved! > 0 ? entry.versions[String(resolved)] : undefined;
}

export function createScenarioForm(profile: WorkflowScenarioProfile, version?: number): WorkflowOutputSchema {
    const resolved = version === undefined ? SCENARIO_CATALOG[profile]?.latestVersion : version;
    const definition = getScenarioVersion(profile, resolved);
    if (!definition || resolved === undefined) throw new Error('场景字段目录版本不可用');
    const schema = structuredClone(definition.schema);
    schema.profileVersion = resolved;
    schema.fields = schema.fields.filter(field => definition.requiredFieldKeys.includes(field.key)).map(field => ({ ...field, aiSuggestions: workflowFieldAISuggestionsEnabled(schema, field) }));
    return schema;
}

export function upgradeScenarioForm(schema: WorkflowOutputSchema, version: number): WorkflowOutputSchema {
    const definition = schema.profile && getScenarioVersion(schema.profile, version);
    if (schema.mode !== 'SCENARIO_FIELDS' || !definition) throw new Error('场景字段目录版本不可用');
    const next = structuredClone(schema);
    const selected = new Set<string>();
    const fields = schema.fields.flatMap(field => {
        const current = definition.schema.fields.find(item => item.key === field.key);
        if (!current || selected.has(field.key)) return [];
        selected.add(field.key);
        return [{ ...structuredClone(current), aiSuggestions: current.aiReview !== false && workflowFieldAISuggestionsEnabled(schema, field) }];
    });
    for (const key of definition.requiredFieldKeys) {
        if (selected.has(key)) continue;
        const field = definition.schema.fields.find(item => item.key === key);
        if (field) fields.push({ ...structuredClone(field), aiSuggestions: workflowFieldAISuggestionsEnabled(definition.schema, field) });
    }
    return { ...next, profileVersion: version, fields };
}
export const BUSINESS_ACTION_LABELS: Record<WorkflowBusinessAction, string> = {
    CONFIRM_OUTPUTS: '确认产物', SAVE_BASIC_INFO: '保存基本信息并检索上下文', CONFIRM_CONTEXT: '确认上下文并开始 PRD 设计',
    CONFIRM_PLAN: '确认 PRD 并识别协作方', SUBMIT_REVIEW_MATERIALS: '提交最终评审材料', COMPLETE_TASK: '确认材料并完成任务',
};
export const CONTEXT_CATEGORIES = [{ value: 'BUSINESS_RULE', label: '业务规则' }, { value: 'HISTORICAL_REQUIREMENT', label: '历史需求' }, { value: 'PRODUCT_DOCUMENT', label: '产品文档' }];
export const DEFAULT_CONTEXT_CONFIG = { categories: ['BUSINESS_RULE', 'HISTORICAL_REQUIREMENT', 'PRODUCT_DOCUMENT'] as const, requireReason: true, allowExclude: true, requireVerifiedForCitation: true };
export const DEFAULT_REVIEW_CONFIG = { sources: ['GENERATED', 'CONTEXT'] as const, finalSelection: 'USER_SELECT' as const, allowEmptyFinalSelection: true };
const STEPS: Array<{ code: WorkflowScenarioStep; name: string; action: WorkflowBusinessAction; label: string; instruction: string; outputs: WorkflowOutputDeclaration[]; profile?: keyof typeof SCENARIO_PROFILES }> = [
    { code: 'BASIC_INFO', name: '核对需求基本信息', action: 'SAVE_BASIC_INFO', label: '检索上下文', profile: 'ABEE_BASIC_INFO',
        instruction: '核对 12 项基本信息，仅为允许 AI 审查的字段提供建议和理由。采纳仅修改草稿。用户点击检索上下文时校验必填字段并提交基本信息；修改已确认信息后旧建议失效。',
        outputs: [{ id: 'basic_info', type: 'FORM', name: '基本信息草稿', required: true, presentation: 'FORM' }] },
    { code: 'CONTEXT', name: '检索上下文', action: 'CONFIRM_CONTEXT', label: '上下文已确认，开始 PRD 设计',
        instruction: '按业务规则、历史需求、产品文档检索，展示标题、检索理由、读取状态，支持排除、补充和重新检索。待读取内容不能作为已验证依据。明确确认后进入方案设计。',
        outputs: [{ id: 'context', type: 'JSON', name: '上下文列表', required: true, presentation: 'CONTEXT_LIST', delivery: 'MATERIALS', contextConfig: { ...DEFAULT_CONTEXT_CONFIG, categories: [...DEFAULT_CONTEXT_CONFIG.categories] } }] },
    { code: 'PLAN', name: '编写需求方案', action: 'CONFIRM_PLAN', label: 'PRD 已确认，开始识别协作方',
        instruction: '根据已确认基本信息和保留上下文，多轮澄清并生成 PRD 与交互原型。文件和版本独立记录，来源独立展示。“好的”“可以”不作为推进依据，须明确确认 PRD。',
        outputs: [{ id: 'prd', type: 'MARKDOWN', name: '需求方案 PRD', required: true, presentation: 'DOCUMENT', delivery: 'MATERIALS' }, { id: 'prototype', type: 'HTML', name: '交互原型', required: false, presentation: 'DOCUMENT', delivery: 'MATERIALS' }] },
    { code: 'COLLABORATION', name: '识别协作方', action: 'SUBMIT_REVIEW_MATERIALS', label: '提交最终评审材料', profile: 'ABEE_COLLABORATION',
        instruction: '确认六项协作决策。TS 通知支持多选，无需通知与其他形式互斥。风控和安全分别给出理由。不派发其他角色任务。提交时对未采纳建议作一次不阻断提醒，并生成评审包。',
        outputs: [{ id: 'collaboration', type: 'FORM', name: '协作决策草稿', required: true, presentation: 'FORM' }, { id: 'collaboration_notes', type: 'MARKDOWN', name: '协作确认说明', required: false, presentation: 'DOCUMENT', delivery: 'MATERIALS' }, { id: 'review_pack', type: 'MARKDOWN', name: '最终评审包', required: true, presentation: 'DOCUMENT', delivery: 'MATERIALS' }] },
    { code: 'REVIEW', name: '提交评审', action: 'COMPLETE_TASK', label: '确认材料并完成',
        instruction: '汇总生成文件与保留上下文，用户多选终态材料，仅终态材料同步需求文档。允许零终态完成。任务完成不等于评审通过。新增方案轮次从第三步开始并保留只读历史。',
        outputs: [{ id: 'review_materials', type: 'JSON', name: '评审材料列表', required: false, presentation: 'REVIEW_MATERIALS', delivery: 'MATERIALS', reviewConfig: { ...DEFAULT_REVIEW_CONFIG, sources: [...DEFAULT_REVIEW_CONFIG.sources] } }] },
];
// 模板只提供初始配置；scenarioStep 保留来源元数据，不约束后续流程编辑和发布。
export function createAbeeWorkflow(): WorkflowGraph {
    const nodes: WorkflowNode[] = STEPS.map((step, index) => ({
        id: `abee_${step.code.toLowerCase()}`, type: 'agent', scenarioStep: step.code, name: step.name, description: step.instruction,
        position: { x: 100 + index * 380, y: 160 }, instruction: step.instruction, inputMapping: index === 0 ? '当前需求与当前任务上下文' : '上一步已明确确认的产物与保留材料',
        outputName: step.outputs[0].name, outputType: step.outputs[0].type, outputTypes: [...new Set(step.outputs.map(output => output.type))], outputs: step.outputs,
        stepGate: { mode: 'USER_CONFIRM', action: step.action, actionLabel: step.label }, ...(step.profile ? { outputSchema: createScenarioForm(step.profile) } : {}),
    }));
    return JSON.parse(JSON.stringify({ nodes, edges: nodes.slice(1).map((node, index) => ({ id: `abee_edge_${index + 1}`, source: nodes[index].id, target: node.id })) }));
}
export function validateScenarioForm(schema: WorkflowOutputSchema): string | null {
    if (schema.aiSuggestions !== undefined && typeof schema.aiSuggestions !== 'boolean') return '表单 AI 建议开关须为布尔值';
    if (schema.fields.some(field => field.aiSuggestions !== undefined && typeof field.aiSuggestions !== 'boolean')) return '字段 AI 建议开关须为布尔值';
    if (schema.fields.some(field => field.aiReview === false && field.aiSuggestions === true)) return '手动填写字段不能开启 AI 建议';
    if (schema.mode !== 'SCENARIO_FIELDS') return schema.profileVersion !== undefined ? '仅场景表单可以配置场景版本' : null;
    const profile = schema.profile && getScenarioVersion(schema.profile, schema.profileVersion);
    if (!profile) return '场景字段目录版本不可用';
    if (schema.targetType !== 'REQUIREMENT' || schema.submitMode !== 'USER_CONFIRM') return '场景表单须使用有效字段配置和人工确认';
    if (profile.requiredFieldKeys.some(key => !schema.fields.some(selected => selected.key === key))) return '场景表单须保留全部约定字段';
    if (new Set(schema.fields.map(field => field.key)).size !== schema.fields.length) return '场景表单字段不能重复';
    if (schema.fields.some(field => {
        const definition = profile.schema.fields.find(def => def.key === field.key);
        if (!definition) return true;
        const normalize = (value: unknown): string => JSON.stringify(value, (_key, child) => child && typeof child === 'object' && !Array.isArray(child) ? Object.fromEntries(Object.entries(child).sort(([a], [b]) => a.localeCompare(b))) : child);
        const { aiSuggestions: _selectedSuggestions, ...selectedDefinition } = field;
        const { aiSuggestions: _defaultSuggestions, ...sharedDefinition } = definition;
        return normalize(selectedDefinition) !== normalize(sharedDefinition);
    })) return '场景字段定义须与共享目录一致';
    return null;
}
