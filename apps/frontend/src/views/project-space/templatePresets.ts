import type { CreateTemplatePhasePayload, DefaultTaskRule, TemplateDetail } from '@/api/requirementTemplateApi';

export type TemplatePreset = 'product' | 'quick';
export const TEMPLATE_PRESET_OPTIONS = [
    { value: '__preset_product__', label: '内置预设：产品需求' },
    { value: '__preset_quick__', label: '内置预设：快速优化' },
];
export function templatePresetForSource(source: string): TemplatePreset | undefined {
    if (source === '__preset_product__') return 'product';
    if (source === '__preset_quick__') return 'quick';
}

type Role = { roleKey: string; roleId: string };
type Task = [title: string, role: string, kind: DefaultTaskRule['taskKind'], subType?: DefaultTaskRule['taskSubType']];

export function buildTemplatePreset(preset: TemplatePreset, roles: readonly Role[]): CreateTemplatePhasePayload[] {
    const roleId = (key: string) => {
        const role = roles.find(r => r.roleKey === key);
        if (!role?.roleId) throw new Error(`当前环境缺少 ${key} 角色，无法创建预设模板`);
        return role.roleId;
    };
    const phase = (code: string, title: string, status: string, series: string, owner: string, tasks: Task[]): CreateTemplatePhasePayload => ({
        phaseCode: code,
        phaseName: code === 'START' ? '启动' : title,
        phaseOrder: 0,
        nodes: [{
            nodeCode: `${code.toLowerCase()}_1`, title, statusText: status,
            description: '', series, category: owner, roleKey: owner, roleId: roleId(owner),
            nodeType: 'WORKFLOW_CARD', sortOrder: 1, canSkip: false,
            skipTaskGeneration: code === 'START', promptTemplate: '', skills: [],
            defaultTaskRules: tasks.map(([taskTitle, role, taskKind, taskSubType], index) => ({
                ruleKey: `${code.toLowerCase()}_${index + 1}`, title: taskTitle, roleId: roleId(role), taskKind, taskSubType: taskKind === 'operation' ? (taskSubType ?? 'default') : null,
            })),
        }],
    });
    const phases = [phase('START', '新建', '新建', 'P', 'PD', [])];
    if (preset === 'product') phases.push(
        phase('RESEARCH', '需求设计', '设计中', 'P', 'PD', [['产品方案设计', 'PD', 'delivery'], ['UI设计', 'UI', 'delivery']]),
        phase('REVIEW', '需求外审', '待评审', 'P', 'PD', [['需求外审', 'PD', 'operation', 'review']]),
        phase('SCHEDULING', '评估排期', '排期中', 'M', 'PMO', [['评估排期', 'PMO', 'operation']]),
    );
    phases.push(
        phase('IMPLEMENT', '开发联调', '开发中', 'V', 'DEV', [['开发联调', 'DEV', 'delivery']]),
        phase('TEST', '测试验证', '测试中', 'T', 'QC', [
            ['测试验证', 'QC', 'delivery'],
            ...(preset === 'product' ? [['PD验收', 'PD', 'operation'], ['UI验收', 'UI', 'operation']] as Task[] : []),
        ]),
        ...(preset === 'product' ? [phase('PRE_RELEASE', '预发验证', '预发测试中', 'T', 'QC', [
            ['预发测试', 'QC', 'delivery'],
            ['PD预发验收', 'PD', 'operation'],
            ['UI预发验收', 'UI', 'operation'],
        ])] : []),
        phase('RELEASE', '生产发布', '发布中', 'V', 'DEV', [
            ['发布', 'DEV', 'operation', 'release'],
            ['线上验收', 'QC', 'operation'],
            ...(preset === 'product' ? [['PD线上验收', 'PD', 'operation']] as Task[] : []),
        ]),
    );
    return phases.map((p, i) => ({ ...p, phaseOrder: i + 1 }));
}

export function cloneTemplatePhases(template: TemplateDetail): CreateTemplatePhasePayload[] {
    return [...template.phases].sort((a, b) => a.phaseOrder - b.phaseOrder).map((phase, pi) => ({
        phaseCode: phase.phaseCode, phaseName: phase.phaseName, phaseOrder: pi + 1,
        ownerRoleId: phase.ownerRoleId || undefined,
        nodes: [...phase.nodes].sort((a, b) => a.sortOrder - b.sortOrder).map((node, ni) => ({
            nodeCode: node.nodeCode, title: node.title, statusText: node.statusText,
            description: node.description, series: node.series, category: node.category,
            roleId: node.roleId ?? '', roleKey: node.roleKey, nodeType: node.nodeType,
            sortOrder: ni + 1, canSkip: node.canSkip, skipTaskGeneration: node.skipTaskGeneration,
            defaultTaskRules: node.defaultTaskRules?.map(rule => ({ ...rule, taskSubType: rule.taskKind === 'operation' ? (rule.taskSubType ?? 'default') : null })) ?? node.defaultTaskRules,
            promptTemplate: node.promptTemplate,
            skills: node.skills?.map(skill => ({ skillId: skill.skillId, sortOrder: skill.sortOrder, isDefault: skill.isDefault })),
        })),
    }));
}
